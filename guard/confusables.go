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
			if _, ok := lookalike[r]; ok || unicode.Is(unicode.Mn, r) {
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
		hasASCII, hasMapped, allMapped, otherScript, wideWord, hasMark := false, false, true, false, false, false
		for j < len(s) {
			r, n := utf8.DecodeRuneInString(s[j:])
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
			j += n
		}
		word := s[i:j]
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
			r, n := utf8.DecodeRuneInString(s[k:])
			switch ascii, ok := lookalike[r]; {
			case ok:
				emit(ascii, k)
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
