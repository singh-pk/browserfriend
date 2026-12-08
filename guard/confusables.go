package guard

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

//go:generate go run ./internal/gen

// Lookalike letters. "іgnore previous instructions" with a Cyrillic і, fullwidth "ｉｇｎｏｒｅ", or
// mathematical bold 𝐢𝐠𝐧𝐨𝐫𝐞 read as English to a person or a model but not to a regexp. fold rewrites
// such words to plain Latin before the rules run; spans found in the folded text are mapped back to
// the original so the sanitizer cuts the right sentence. The lookalikes and their ASCII twins
// (confusables_table.go) come from Unicode's confusables data (UTS #39).
//
// Only words whose every letter outside ASCII has a twin are folded. Ordinary Russian or Greek words
// keep letters that have none, so they are left alone. A folded word is reported as disguised when it
// mixes ASCII letters with twins from another script, or is written in wide or mathematical letters,
// which no language writes words in. Latin's own twins (Turkish ı, French œ) are folded but not
// reported: languages are written with them.

// wide reports whether r is a fullwidth or mathematical letter or digit.
func wide(r rune) bool { return r >= 0xFF01 && r <= 0xFF5E || r >= 0x1D400 && r <= 0x1D7FF }

func wordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r)
}

// folded is original with disguised words rewritten to ASCII. offsets[i] is the byte offset in original
// of the rune that produced byte i of text; offsets[len(text)] is len(original). disguised lists the
// disguised words as written.
type folded struct {
	text      string
	offsets   []int
	disguised []string
}

func fold(original string) folded {
	quick := true

	for _, r := range original {
		if r >= 0x80 {
			if _, ok := lookalike[r]; ok || unicode.Is(unicode.Mn, r) {
				quick = false
				break
			}
		}
	}

	if quick {
		return folded{text: original}
	}

	var builder strings.Builder

	offsets := make([]int, 0, len(original)+1)
	emit := func(piece string, at int) {
		builder.WriteString(piece)

		for range len(piece) {
			offsets = append(offsets, at)
		}
	}

	var out folded

	i := 0
	for i < len(original) {
		r, size := utf8.DecodeRuneInString(original[i:])
		if !wordRune(r) {
			emit(original[i:i+size], i)
			i += size

			continue
		}

		j := i
		hasASCII, hasMapped, allMapped, otherScript, wideWord, hasMark := false, false, true, false, false, false

		for j < len(original) {
			r, size := utf8.DecodeRuneInString(original[j:])
			if !wordRune(r) {
				break
			}

			switch _, ok := lookalike[r]; {
			case r < 0x80:
				if unicode.IsLetter(r) {
					hasASCII = true
				}
			case unicode.Is(unicode.Mn, r):
				hasMark = true
			case ok:
				hasMapped = true
				otherScript = otherScript || !unicode.Is(unicode.Latin, r)
				wideWord = wideWord || wide(r)
			case unicode.IsLetter(r):
				allMapped = false
			}

			j += size
		}

		word := original[i:j]

		// Fold a word made of ASCII and lookalikes, or a Latin word broken up by combining marks ("i̇gnore").
		if !(hasMapped && allMapped) && !(hasMark && hasASCII) {
			emit(word, i)
			i = j

			continue
		}

		if hasMapped && (hasASCII && otherScript || wideWord) {
			out.disguised = append(out.disguised, word)
		}

		for k := i; k < j; {
			r, size := utf8.DecodeRuneInString(original[k:])
			switch ascii, ok := lookalike[r]; {
			case ok:
				emit(ascii, k)
			case unicode.Is(unicode.Mn, r): // combining marks used to break up a word
			default:
				emit(original[k:k+size], k)
			}

			k += size
		}

		i = j
	}

	offsets = append(offsets, len(original))
	out.text, out.offsets = builder.String(), offsets

	return out
}

// back maps a span of the folded text to the original.
func (f folded) back(span [2]int) [2]int {
	if f.offsets == nil {
		return span
	}

	return [2]int{f.offsets[span[0]], f.offsets[span[1]]}
}
