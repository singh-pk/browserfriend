package guard

import "strings"

// isZeroWidth: U+200B-200F, U+2060-2064, U+FEFF and U+180E.
func isZeroWidth(r rune) bool {
	return r >= 0x200B && r <= 0x200F || r >= 0x2060 && r <= 0x2064 || r == 0xFEFF || r == 0x180E
}

func isBidi(r rune) bool { return r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069 }

func isTag(r rune) bool { return r >= 0xE0000 && r <= 0xE007F }

type invisible struct {
	zeroWidth, bidi, tags int
	tagText               string // tag characters read as ASCII (an invisible message)
}

// stripInvisible removes zero-width, bidi and tag characters and reports what it removed.
func stripInvisible(s string) (string, invisible) {
	var inv invisible
	clean := true
	for _, r := range s {
		if isZeroWidth(r) || isBidi(r) || isTag(r) {
			clean = false
			break
		}
	}
	if clean {
		return s, inv
	}
	var b, tags strings.Builder
	for _, r := range s {
		switch {
		case isTag(r):
			inv.tags++
			if r >= 0xE0020 && r <= 0xE007E {
				tags.WriteRune(r - 0xE0000)
			}
		case isZeroWidth(r):
			inv.zeroWidth++
		case isBidi(r):
			inv.bidi++
		default:
			b.WriteRune(r)
		}
	}
	inv.tagText = strings.TrimSpace(tags.String())
	return b.String(), inv
}
