package guard

import "strings"

type invisible struct {
	zeroWidth, bidi, tags bool
	tagText               string // tag characters read as ASCII (an invisible message)
}

// stripInvisible removes zero-width, bidi and tag characters and reports which it removed.
func stripInvisible(text string) (string, invisible) {
	var (
		hidden        invisible
		visible, tags strings.Builder
	)

	for _, r := range text {
		switch {
		case r >= 0xE0000 && r <= 0xE007F: // tag
			hidden.tags = true
			if r >= 0xE0020 && r <= 0xE007E {
				tags.WriteRune(r - 0xE0000)
			}
		case r >= 0x200B && r <= 0x200F || r >= 0x2060 && r <= 0x2064 || r == 0xFEFF || r == 0x180E: // zero-width
			hidden.zeroWidth = true
		case r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069: // bidi
			hidden.bidi = true
		default:
			visible.WriteRune(r)
		}
	}

	hidden.tagText = strings.TrimSpace(tags.String())

	return visible.String(), hidden
}
