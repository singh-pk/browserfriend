package guard

import "strings"

// Invisible counts the characters StripInvisible removed, by kind.
type Invisible struct {
	ZeroWidth, Bidi, Tags int
	TagText               string // tag characters read as ASCII (an invisible message)
}

// StripInvisible removes zero-width, bidi and Unicode tag characters and counts what it removed.
func StripInvisible(text string) (string, Invisible) {
	var (
		hidden        Invisible
		visible, tags strings.Builder
	)

	for _, r := range text {
		switch {
		case r >= 0xE0000 && r <= 0xE007F: // tag
			hidden.Tags++

			if r >= 0xE0020 && r <= 0xE007E {
				tags.WriteRune(r - 0xE0000)
			}
		case r >= 0x200B && r <= 0x200F || r >= 0x2060 && r <= 0x2064 || r == 0xFEFF || r == 0x180E: // zero-width
			hidden.ZeroWidth++
		case r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069: // bidi
			hidden.Bidi++
		default:
			visible.WriteRune(r)
		}
	}

	hidden.TagText = strings.TrimSpace(tags.String())

	return visible.String(), hidden
}
