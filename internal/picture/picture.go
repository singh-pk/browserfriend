// Package picture turns the browser's PNGs into what a session hands out: an animated GIF of a
// recording, and a smaller picture for an agent to look at.
package picture

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/lzw"
	"encoding/binary"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"slices"
	"time"
)

// Frame is what a recording showed from At until the next frame.
type Frame struct {
	PNG []byte
	At  time.Time
}

// Still is the longest one picture of a GIF stays: a longer wait, such as an agent thinking between two
// steps, is shortened to it.
const Still = 2 * time.Second

// GIF writes frames, of which there is at least one, as an animated GIF that repeats. It has the size most
// frames have; one of another size, from before the window was resized, is fitted in the middle. Each picture holds only the part that changed, in 256 colours of its own, and is
// written before the next is read, so a long recording needs little memory (image/gif takes every
// picture at once).
func GIF(out io.Writer, frames []Frame) error {
	size, err := commonSize(frames)
	if err != nil {
		return err
	}

	var (
		shown, next = image.NewRGBA(size), image.NewRGBA(size) // the picture so far, and with the frame being read
		waiting     *image.Paletted                            // the last change, written once it is known how long it stays
		stays       time.Duration
	)

	writer := bufio.NewWriter(out)
	writeHeader(writer, size)

	for i, frame := range frames {
		decoded, err := png.Decode(bytes.NewReader(frame.PNG))
		if err != nil {
			return err
		}

		fitted := opaque(decoded)
		if fitted.Bounds().Dx() > size.Dx() || fitted.Bounds().Dy() > size.Dy() {
			fitted = shrink(fitted, size.Dx(), size.Dy())
		}

		middle := size.Max.Sub(fitted.Bounds().Max).Div(2)

		draw.Draw(next, size, image.White, image.Point{}, draw.Src)
		draw.Draw(next, fitted.Bounds().Add(middle), fitted, image.Point{}, draw.Src)

		changed := next.Bounds()
		if i > 0 {
			changed = difference(shown, next)
		}

		if !changed.Empty() {
			if waiting != nil {
				writeFrame(writer, waiting, stays)
			}

			waiting, stays = paletted(next, changed), 0
		}

		lasts := Still
		if i+1 < len(frames) {
			lasts = frames[i+1].At.Sub(frame.At)
		}

		stays = min(stays+lasts, Still)
		shown, next = next, shown
	}

	if waiting != nil {
		writeFrame(writer, waiting, stays)
	}

	writer.WriteByte(0x3b) // the end of the file

	return writer.Flush()
}

// commonSize is the size the most frames have.
func commonSize(frames []Frame) (image.Rectangle, error) {
	var most image.Rectangle

	counts := map[image.Rectangle]int{}

	for _, frame := range frames {
		config, err := png.DecodeConfig(bytes.NewReader(frame.PNG))
		if err != nil {
			return most, err
		}

		size := image.Rect(0, 0, config.Width, config.Height)
		counts[size]++

		if counts[size] > counts[most] {
			most = size
		}
	}

	return most, nil
}

// opaque is picture on white, its corner at 0, 0.
func opaque(picture image.Image) *image.RGBA {
	bounds := picture.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))

	draw.Draw(out, out.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(out, out.Bounds(), picture, bounds.Min, draw.Over)

	return out
}

// writeHeader starts a GIF of size with no colours for the whole file, repeating for ever.
func writeHeader(writer *bufio.Writer, size image.Rectangle) {
	writer.WriteString("GIF89a")
	writeNumbers(writer, size.Dx(), size.Dy())
	writer.Write([]byte{0x70, 0, 0})
	writer.WriteString("\x21\xff\x0bNETSCAPE2.0\x03\x01\x00\x00\x00")
}

// writeFrame writes picture at its place over the ones before it, to stay for a time.
func writeFrame(writer *bufio.Writer, picture *image.Paletted, stays time.Duration) {
	writer.Write([]byte{0x21, 0xf9, 4, 1 << 2}) // left in place under the next
	writeNumbers(writer, int(stays/(10*time.Millisecond)))
	writer.Write([]byte{0, 0})

	bounds := picture.Bounds()

	writer.WriteByte(0x2c)
	writeNumbers(writer, bounds.Min.X, bounds.Min.Y, bounds.Dx(), bounds.Dy())
	writer.WriteByte(0x80 | 7) // 256 colours of its own follow

	var colours [3 * 256]byte

	for i, entry := range picture.Palette {
		rgba := entry.(color.RGBA)
		colours[3*i], colours[3*i+1], colours[3*i+2] = rgba.R, rgba.G, rgba.B
	}

	writer.Write(colours[:])

	var packed bytes.Buffer

	compressor := lzw.NewWriter(&packed, lzw.LSB, 8)
	compressor.Write(picture.Pix)
	compressor.Close()

	writer.WriteByte(8)

	for packed.Len() > 0 {
		block := packed.Next(255)
		writer.WriteByte(byte(len(block)))
		writer.Write(block)
	}

	writer.WriteByte(0)
}

func writeNumbers(writer *bufio.Writer, numbers ...int) {
	for _, number := range numbers {
		writer.Write(binary.LittleEndian.AppendUint16(nil, uint16(number)))
	}
}

// difference is the smallest rectangle outside which before and after, of one size, are the same.
func difference(before, after *image.RGBA) image.Rectangle {
	var changed image.Rectangle

	width := after.Bounds().Dx()

	for y := range after.Bounds().Dy() {
		old, now := before.Pix[y*before.Stride:][:4*width], after.Pix[y*after.Stride:][:4*width]
		if bytes.Equal(old, now) {
			continue
		}

		first, last := 0, len(now)-1
		for old[first] == now[first] {
			first++
		}

		for old[last] == now[last] {
			last--
		}

		changed = changed.Union(image.Rect(first/4, y, last/4+1, y+1))
	}

	return changed
}

// shade is the pixels of nearly one colour (the same 5 high bits of red, green and blue): how many, and
// the sum of each channel.
type shade struct {
	index int
	count int
	sum   [3]int
}

func (s shade) channel(channel int) int { return s.sum[channel] / s.count }

func shadeOf(pixel []uint8) int {
	return int(pixel[0]>>3)<<10 | int(pixel[1]>>3)<<5 | int(pixel[2]>>3)
}

// paletted is the part of picture in bounds, in the 256 colours that suit it best (median cut). It is not
// dithered: a page is mostly flat colour, which dithering would speckle and make larger.
func paletted(picture *image.RGBA, bounds image.Rectangle) *image.Paletted {
	shades := make([]shade, 1<<15)

	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		row := picture.Pix[picture.PixOffset(bounds.Min.X, y) : picture.PixOffset(bounds.Max.X-1, y)+4]
		for i := 0; i < len(row); i += 4 {
			found := &shades[shadeOf(row[i:])]
			found.count++

			for channel := range found.sum {
				found.sum[channel] += int(row[i+channel])
			}
		}
	}

	var used []shade

	for i, found := range shades {
		if found.count > 0 {
			found.index = i
			used = append(used, found)
		}
	}

	var (
		indexes [1 << 15]uint8
		colours color.Palette
	)

	for i, group := range groups(used, 256) {
		var total shade

		for _, member := range group {
			indexes[member.index] = uint8(i)
			total.count += member.count

			for channel := range total.sum {
				total.sum[channel] += member.sum[channel]
			}
		}

		colours = append(colours, color.RGBA{R: uint8(total.channel(0)), G: uint8(total.channel(1)), B: uint8(total.channel(2)), A: 255})
	}

	out := image.NewPaletted(bounds, colours)

	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		from, to := picture.Pix[picture.PixOffset(bounds.Min.X, y):], out.Pix[out.PixOffset(bounds.Min.X, y):]
		for x := range bounds.Dx() {
			to[x] = indexes[shadeOf(from[4*x:])]
		}
	}

	return out
}

// groups splits shades into at most most groups of similar ones: it halves the group with the most
// pixels spread widest, by the channel it is widest in, until there are enough.
func groups(shades []shade, most int) [][]shade {
	type group struct {
		shades  []shade
		channel int // the widest
		weight  int // its width times the pixels; 0 for one shade
	}

	measured := func(shades []shade) group {
		out := group{shades: shades}
		if len(shades) < 2 {
			return out
		}

		pixels, widest := 0, -1
		for _, member := range shades {
			pixels += member.count
		}

		for channel := range 3 {
			low, high := 255, 0
			for _, member := range shades {
				low, high = min(low, member.channel(channel)), max(high, member.channel(channel))
			}

			if high-low > widest {
				widest, out.channel = high-low, channel
			}
		}

		out.weight = (widest + 1) * pixels

		return out
	}

	split := []group{measured(shades)}

	for len(split) < most {
		heaviest := 0
		for i := range split {
			if split[i].weight > split[heaviest].weight {
				heaviest = i
			}
		}

		halved := split[heaviest]
		if halved.weight == 0 {
			break // a colour for every shade
		}

		slices.SortFunc(halved.shades, func(a, b shade) int {
			return cmp.Compare(a.channel(halved.channel), b.channel(halved.channel))
		})

		pixels := 0
		for _, member := range halved.shades {
			pixels += member.count
		}

		at, before := 1, halved.shades[0].count
		for at < len(halved.shades)-1 && before < pixels/2 {
			before += halved.shades[at].count
			at++
		}

		split[heaviest] = measured(halved.shades[:at])
		split = append(split, measured(halved.shades[at:]))
	}

	out := make([][]shade, len(split))
	for i := range split {
		out[i] = split[i].shades
	}

	return out
}

// Fit is the PNG data as a JPEG whose longer side is at most side pixels.
func Fit(data []byte, side int) ([]byte, error) {
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}

	picture := opaque(decoded)
	if size := picture.Bounds(); max(size.Dx(), size.Dy()) > side {
		picture = shrink(picture, side, side)
	}

	var out bytes.Buffer

	err = jpeg.Encode(&out, picture, &jpeg.Options{Quality: 85})

	return out.Bytes(), err
}

// shrink is picture made smaller, in its own shape, to fit in width by height: each pixel is the average
// of the ones it stands for.
func shrink(picture *image.RGBA, width, height int) *image.RGBA {
	from := picture.Bounds()
	if from.Dx()*height > from.Dy()*width {
		height = max(1, from.Dy()*width/from.Dx())
	} else {
		width = max(1, from.Dx()*height/from.Dy())
	}

	out := image.NewRGBA(image.Rect(0, 0, width, height))

	for y := range height {
		top, bottom := y*from.Dy()/height, (y+1)*from.Dy()/height

		for x := range width {
			left, right := x*from.Dx()/width, (x+1)*from.Dx()/width

			var sum [4]int

			for row := top; row < bottom; row++ {
				pixels := picture.Pix[picture.PixOffset(left, row) : picture.PixOffset(right-1, row)+4]
				for i, value := range pixels {
					sum[i%4] += int(value)
				}
			}

			count := (bottom - top) * (right - left)
			for channel, total := range sum {
				out.Pix[out.PixOffset(x, y)+channel] = uint8(total / count)
			}
		}
	}

	return out
}
