package picture

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"
	"time"
)

// drawn is a white PNG of a size with box filled in colour.
func drawn(t *testing.T, width, height int, box image.Rectangle, colour color.Color) []byte {
	t.Helper()

	picture := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(picture, picture.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(picture, box, image.NewUniform(colour), image.Point{}, draw.Src)

	var out bytes.Buffer
	if err := png.Encode(&out, picture); err != nil {
		t.Fatal(err)
	}

	return out.Bytes()
}

// A GIF holds the first frame whole and then only what changed; a frame that shows nothing new lengthens
// the one before, and none stays longer than Still. One of another size is shrunk to fit and centred, on white.
func TestGIF(t *testing.T) {
	t.Parallel()

	red, start := color.RGBA{R: 200, A: 255}, time.Now()
	box := image.Rect(10, 5, 30, 15)

	var out bytes.Buffer

	err := GIF(&out, []Frame{
		{drawn(t, 60, 40, image.Rectangle{}, red), start},
		{drawn(t, 60, 40, box, red), start.Add(300 * time.Millisecond)},
		{drawn(t, 60, 40, box, red), start.Add(700 * time.Millisecond)},
		{drawn(t, 120, 40, image.Rect(0, 0, 120, 40), red), start.Add(900 * time.Millisecond)},
		{drawn(t, 60, 40, box, red), start.Add(time.Minute)},
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := gif.DecodeAll(&out)
	if err != nil {
		t.Fatal(err)
	}

	wide := image.Rect(0, 10, 60, 30)
	bounds := []image.Rectangle{image.Rect(0, 0, 60, 40), box, wide.Union(box), wide.Union(box)}
	delays := []int{30, 60, 200, 200}

	if len(got.Image) != len(bounds) || got.LoopCount != 0 || got.Config.Width != 60 || got.Config.Height != 40 {
		t.Fatalf("%d pictures, loop %d, %dx%d", len(got.Image), got.LoopCount, got.Config.Width, got.Config.Height)
	}

	for i, picture := range got.Image {
		if picture.Bounds() != bounds[i] || got.Delay[i] != delays[i] {
			t.Errorf("picture %d: %v for %d, want %v for %d", i, picture.Bounds(), got.Delay[i], bounds[i], delays[i])
		}
	}

	if r, g, b, _ := got.Image[1].At(12, 7).RGBA(); r>>8 != 200 || g != 0 || b != 0 {
		t.Errorf("the box is %d %d %d", r>>8, g>>8, b>>8)
	}

	if r, g, b, _ := got.Image[0].At(0, 0).RGBA(); r>>8 != 255 || g>>8 != 255 || b>>8 != 255 {
		t.Errorf("white is %d %d %d", r>>8, g>>8, b>>8)
	}
}

// A picture of far more than 256 colours keeps each pixel close to its own.
func TestPalettedManyColours(t *testing.T) {
	t.Parallel()

	picture := image.NewRGBA(image.Rect(0, 0, 256, 256))

	for y := range 256 {
		for x := range 256 {
			picture.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: uint8((x + y) / 2), A: 255})
		}
	}

	out := paletted(picture, picture.Bounds())
	if len(out.Palette) != 256 {
		t.Errorf("%d colours, want 256", len(out.Palette))
	}

	var total int

	for y := range 256 {
		for x := range 256 {
			want, got := picture.RGBAAt(x, y), out.At(x, y).(color.RGBA)
			for _, pair := range [][2]uint8{{want.R, got.R}, {want.G, got.G}, {want.B, got.B}} {
				total += max(int(pair[0]), int(pair[1])) - min(int(pair[0]), int(pair[1]))
			}
		}
	}

	if average := float64(total) / (3 * 256 * 256); average > 6 {
		t.Errorf("a channel is off by %.1f on average", average)
	}
}

func TestFit(t *testing.T) {
	t.Parallel()

	for _, test := range []struct{ width, height, wantWidth, wantHeight int }{
		{400, 200, 100, 50}, {200, 400, 50, 100}, {80, 40, 80, 40}, {1000, 2, 100, 1},
	} {
		out, err := Fit(drawn(t, test.width, test.height, image.Rectangle{}, color.Black), 100)
		if err != nil {
			t.Fatal(err)
		}

		picture, err := jpeg.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatal(err)
		}

		if size := picture.Bounds().Size(); size != image.Pt(test.wantWidth, test.wantHeight) {
			t.Errorf("%dx%d became %v", test.width, test.height, size)
		}

		if r, _, _, _ := picture.At(0, 0).RGBA(); r>>8 < 250 {
			t.Errorf("%dx%d: white became %d", test.width, test.height, r>>8)
		}
	}
}
