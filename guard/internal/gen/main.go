// Command gen writes guard's lookalike table from Unicode's confusables.txt (UTS #39): every letter or
// digit outside ASCII that the data says looks like an ASCII letter or digit, with the one it looks
// like. guard runs it with go generate.
//
// Like github.com/mtibben/confusables, it reads confusables.txt into a map from each character to its
// prototype (the skeleton TR39 folds it to). The guard then needs one more step: TR39 folds I, l, 1 and
// Cyrillic І alike to "l", and O and 0 to "O", and the rules must read "Іgnore" as "Ignore", not
// "lgnore". So each character gets the ASCII character of its class that is the same kind: a digit for
// a digit, a capital for a capital, a small letter for a small one.
package main

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"go/format"
	"io"
	"log"
	"maps"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const source = "https://www.unicode.org/Public/security/latest/confusables.txt"

func main() {
	in := flag.String("in", "", "confusables.txt to read (default: download "+source+")")
	out := flag.String("out", "confusables_table.go", "file to write")
	flag.Parse()

	data, err := read(*in)
	if err != nil {
		log.Fatal(err)
	}
	c, err := parse(data)
	if err != nil {
		log.Fatal(err)
	}
	src, err := c.table()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, src, 0o644); err != nil {
		log.Fatal(err)
	}
}

// read returns the file at path, or Unicode's latest when path is empty.
func read(path string) ([]byte, error) {
	if path != "" {
		return os.ReadFile(path)
	}
	resp, err := http.Get(source)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", source, resp.Status)
	}
	return io.ReadAll(resp.Body)
}

// confusables is what confusables.txt says.
type confusables struct {
	version, date string
	prototype     map[string]string // each character's prototype
	name          map[rune]string   // each single-character source's name
}

// parse reads lines like "0430 ;	0061 ;	MA	# ( а → a ) CYRILLIC SMALL LETTER A → LATIN SMALL LETTER A".
func parse(data []byte) (confusables, error) {
	c := confusables{prototype: map[string]string{}, name: map[rune]string{}}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimPrefix(sc.Text(), "\uFEFF") // a byte order mark may start the file
		if v, ok := strings.CutPrefix(line, "# Version: "); ok {
			c.version = strings.TrimSpace(v)
		}
		if v, ok := strings.CutPrefix(line, "# Date: "); ok {
			c.date, _, _ = strings.Cut(strings.TrimSpace(v), ",")
		}
		fields, comment, _ := strings.Cut(line, "#")
		f := strings.Split(fields, ";")
		if len(f) < 3 {
			continue
		}
		from, err := codePoints(f[0])
		if err != nil {
			return c, fmt.Errorf("%q: %w", line, err)
		}
		to, err := codePoints(f[1])
		if err != nil {
			return c, fmt.Errorf("%q: %w", line, err)
		}
		c.prototype[from] = to
		// The comment names the source: "( а → a ) CYRILLIC SMALL LETTER A → LATIN SMALL LETTER A".
		if r := []rune(from); len(r) == 1 {
			_, names, _ := strings.Cut(comment, ") ")
			c.name[r[0]], _, _ = strings.Cut(names, " → ")
		}
	}
	if c.version == "" || c.date == "" || len(c.prototype) == 0 {
		return c, fmt.Errorf("not a confusables.txt: version %q, date %q, %d mappings", c.version, c.date, len(c.prototype))
	}
	return c, sc.Err()
}

// codePoints reads space-separated hex code points ("0072 006E") as a string.
func codePoints(s string) (string, error) {
	var b strings.Builder
	for _, h := range strings.Fields(s) {
		n, err := strconv.ParseUint(h, 16, 32)
		if err != nil {
			return "", err
		}
		b.WriteRune(rune(n))
	}
	return b.String(), nil
}

// lookalikes maps each letter or digit outside ASCII that looks like ASCII letters or digits to them.
func (c confusables) lookalikes() map[rune]string {
	// The ASCII characters of each prototype: "l" has 1, I, l and |.
	ascii := map[string][]rune{}
	for r := rune('!'); r <= '~'; r++ {
		p, ok := c.prototype[string(r)]
		if !ok {
			p = string(r)
		}
		ascii[p] = append(ascii[p], r)
	}
	out := map[rune]string{}
	for from, p := range c.prototype {
		r := []rune(from)
		if len(r) != 1 || r[0] < 0x80 || !unicode.IsLetter(r[0]) && !unicode.IsDigit(r[0]) {
			continue
		}
		if to := pick(r[0], p, ascii[p]); to != "" {
			out[r[0]] = to
		}
	}
	return out
}

// pick is the ASCII r looks like: the character of its prototype's class that is the same kind as r,
// else the prototype itself when it is ASCII letters and digits ("fi" for ﬁ), else nothing.
func pick(r rune, prototype string, class []rune) string {
	for _, a := range class {
		if alnum(string(a)) && sameKind(r, a) {
			return string(a)
		}
	}
	if alnum(prototype) {
		return prototype
	}
	return ""
}

func sameKind(r, a rune) bool {
	return unicode.IsDigit(r) && unicode.IsDigit(a) || unicode.IsUpper(r) && unicode.IsUpper(a) || unicode.IsLower(r) && unicode.IsLower(a)
}

// alnum reports whether s is made of ASCII letters and digits only.
func alnum(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool {
		return r >= 0x80 || !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// table is the generated Go file.
func (c confusables) table() ([]byte, error) {
	m := c.lookalikes()
	var b bytes.Buffer
	fmt.Fprintf(&b, "// Code generated by go run ./internal/gen; DO NOT EDIT.\n\n")
	fmt.Fprintf(&b, "package guard\n\n")
	fmt.Fprintf(&b, "// lookalike maps each letter or digit outside ASCII that looks like ASCII letters or digits to them\n")
	fmt.Fprintf(&b, "// (%d characters), from Unicode's confusables.txt version %s of %s.\n", len(m), c.version, c.date)
	fmt.Fprintf(&b, "var lookalike = map[rune]string{\n")
	for _, r := range slices.Sorted(maps.Keys(m)) {
		fmt.Fprintf(&b, "0x%04X: %q, // %s\n", r, m[r], c.name[r])
	}
	fmt.Fprintf(&b, "}\n")
	return format.Source(b.Bytes())
}
