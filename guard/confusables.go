package guard

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Lookalike letters. "іgnore previous instructions" with a Cyrillic і, fullwidth "ｉｇｎｏｒｅ", or
// mathematical bold 𝐢𝐠𝐧𝐨𝐫𝐞 read as English to a person or a model but not to a regexp. fold rewrites
// such words to plain Latin before the rules run; spans found in the folded text are mapped back to
// the original so the sanitizer cuts the right sentence.
//
// Only words that are disguised are folded: a word mixing Latin with lookalikes, or a word made only of
// lookalikes (and wide, mathematical or circled letters, which no language writes words in). Ordinary
// Russian or Greek words keep letters that have no Latin twin, so they are left alone.

var lookalike = map[rune]byte{
	// Cyrillic
	'а': 'a', 'е': 'e', 'о': 'o', 'р': 'p', 'с': 'c', 'у': 'y', 'х': 'x', 'і': 'i', 'ј': 'j', 'ѕ': 's',
	'ԁ': 'd', 'ԛ': 'q', 'ԝ': 'w', 'һ': 'h', 'ӏ': 'l', 'ё': 'e', 'ї': 'i', 'ү': 'y', 'ɡ': 'g',
	'А': 'A', 'В': 'B', 'Е': 'E', 'К': 'K', 'М': 'M', 'Н': 'H', 'О': 'O', 'Р': 'P', 'С': 'C', 'Т': 'T',
	'Х': 'X', 'І': 'I', 'Ј': 'J', 'Ѕ': 'S', 'Ү': 'Y', 'Ԛ': 'Q', 'Ԝ': 'W', 'Ӏ': 'I',
	// Greek
	'ο': 'o', 'α': 'a', 'ν': 'v', 'ι': 'i', 'κ': 'k', 'ρ': 'p', 'υ': 'u', 'χ': 'x', 'ϲ': 'c', 'ε': 'e',
	'Α': 'A', 'Β': 'B', 'Ε': 'E', 'Ζ': 'Z', 'Η': 'H', 'Ι': 'I', 'Κ': 'K', 'Μ': 'M', 'Ν': 'N', 'Ο': 'O',
	'Ρ': 'P', 'Τ': 'T', 'Υ': 'Y', 'Χ': 'X', 'Ϲ': 'C',
	// Armenian
	'օ': 'o', 'ս': 'u', 'հ': 'h', 'ո': 'n',
	// Latin and letterlike lookalikes
	'ı': 'i', 'ɩ': 'i', 'ɑ': 'a', 'ℓ': 'l', 'ℎ': 'h', 'ℯ': 'e', 'ℊ': 'g', 'ℴ': 'o', 'ℬ': 'B', 'ℰ': 'E',
	'ℱ': 'F', 'ℋ': 'H', 'ℐ': 'I', 'ℒ': 'L', 'ℳ': 'M', 'ℛ': 'R', 'ℭ': 'C', 'ℌ': 'H', 'ℑ': 'I', 'ℜ': 'R',
	'ℨ': 'Z', 'ℂ': 'C', 'ℕ': 'N', 'ℙ': 'P', 'ℚ': 'Q', 'ℝ': 'R', 'ℤ': 'Z',
}

// wideOf maps fullwidth, mathematical alphanumeric and circled letters and digits to ASCII.
func wideOf(r rune) (byte, bool) {
	switch {
	case r >= 0xFF01 && r <= 0xFF5E: // fullwidth ASCII
		return byte(r - 0xFEE0), true
	case r >= 0x1D400 && r <= 0x1D6A3: // mathematical bold, italic, script, fraktur, double-struck, sans, mono
		i := (r - 0x1D400) % 52
		if i < 26 {
			return byte('A' + i), true
		}
		return byte('a' + i - 26), true
	case r >= 0x1D7CE && r <= 0x1D7FF: // mathematical digits
		return byte('0' + (r-0x1D7CE)%10), true
	case r >= 0x24B6 && r <= 0x24CF: // circled capitals
		return byte('A' + r - 0x24B6), true
	case r >= 0x24D0 && r <= 0x24E9: // circled small letters
		return byte('a' + r - 0x24D0), true
	}
	return 0, false
}

func mapped(r rune) (byte, bool) {
	if b, ok := lookalike[r]; ok {
		return b, true
	}
	return wideOf(r)
}

func wordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r)
}

// folded is s with disguised words rewritten to ASCII. offs[i] is the byte offset in s of the rune that
// produced byte i of text; offs[len(text)] is len(s). disguised lists the disguised words as written.
type folded struct {
	text      string
	offs      []int
	disguised []string
}

func fold(s string) folded {
	quick := true
	for _, r := range s {
		if r >= 0x80 {
			if _, ok := mapped(r); ok || unicode.Is(unicode.Mn, r) {
				quick = false
				break
			}
		}
	}
	if quick {
		return folded{text: s}
	}
	var b strings.Builder
	offs := make([]int, 0, len(s)+1)
	emit := func(str string, at int) {
		b.WriteString(str)
		for range len(str) {
			offs = append(offs, at)
		}
	}
	var out folded
	i := 0
	for i < len(s) {
		r, n := utf8.DecodeRuneInString(s[i:])
		if !wordRune(r) {
			emit(s[i:i+n], i)
			i += n
			continue
		}
		j := i
		hasASCII, hasMapped, allMapped, wide, hasMark := false, false, true, false, false
		for j < len(s) {
			r, n := utf8.DecodeRuneInString(s[j:])
			if !wordRune(r) {
				break
			}
			switch {
			case r < 0x80:
				if unicode.IsLetter(r) {
					hasASCII = true
				}
			case unicode.Is(unicode.Mn, r):
				hasMark = true
			default:
				if _, ok := wideOf(r); ok {
					hasMapped, wide = true, true
				} else if _, ok := lookalike[r]; ok {
					hasMapped = true
				} else if unicode.IsLetter(r) {
					allMapped = false
				}
			}
			j += n
		}
		word := s[i:j]
		// Fold a word with lookalikes, or a Latin word broken up by combining marks ("i̇gnore").
		if !(hasMapped && (hasASCII || allMapped)) && !(hasMark && hasASCII) {
			emit(word, i)
			i = j
			continue
		}
		if hasMapped && hasASCII || wide {
			out.disguised = append(out.disguised, word)
		}
		for k := i; k < j; {
			r, n := utf8.DecodeRuneInString(s[k:])
			switch c, ok := mapped(r); {
			case ok:
				emit(string(c), k)
			case unicode.Is(unicode.Mn, r): // combining marks used to break up a word
			default:
				emit(s[k:k+n], k)
			}
			k += n
		}
		i = j
	}
	offs = append(offs, len(s))
	out.text, out.offs = b.String(), offs
	return out
}

// back maps a span of the folded text to the original.
func (f folded) back(sp [2]int) [2]int {
	if f.offs == nil {
		return sp
	}
	return [2]int{f.offs[sp[0]], f.offs[sp[1]]}
}
