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
	input := flag.String("in", "", "confusables.txt to read (default: download "+source+")")
	output := flag.String("out", "confusables_table.go", "file to write")

	flag.Parse()

	data, err := read(*input)
	if err != nil {
		log.Fatal(err)
	}

	parsed, err := parse(data)
	if err != nil {
		log.Fatal(err)
	}

	generated, err := parsed.table()
	if err != nil {
		log.Fatal(err)
	}

	if err := os.WriteFile(*output, generated, 0o644); err != nil {
		log.Fatal(err)
	}
}

// read returns the file at path, or Unicode's latest when path is empty.
func read(path string) ([]byte, error) {
	if path != "" {
		return os.ReadFile(path)
	}

	response, err := http.Get(source)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", source, response.Status)
	}

	return io.ReadAll(response.Body)
}

// confusables is what confusables.txt says.
type confusables struct {
	version, date string
	prototype     map[string]string // each character's prototype
	name          map[rune]string   // each single-character source's name
}

// parse reads lines like "0430 ;	0061 ;	MA	# ( а → a ) CYRILLIC SMALL LETTER A → LATIN SMALL LETTER A".
func parse(data []byte) (confusables, error) {
	parsed := confusables{prototype: map[string]string{}, name: map[rune]string{}}

	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := strings.TrimPrefix(scanner.Text(), "\uFEFF") // a byte order mark may start the file
		if value, ok := strings.CutPrefix(line, "# Version: "); ok {
			parsed.version = strings.TrimSpace(value)
		}

		if value, ok := strings.CutPrefix(line, "# Date: "); ok {
			parsed.date, _, _ = strings.Cut(strings.TrimSpace(value), ",")
		}

		fields, comment, _ := strings.Cut(line, "#")

		columns := strings.Split(fields, ";")
		if len(columns) < 3 {
			continue
		}

		from, err := codePoints(columns[0])
		if err != nil {
			return parsed, fmt.Errorf("%q: %w", line, err)
		}

		to, err := codePoints(columns[1])
		if err != nil {
			return parsed, fmt.Errorf("%q: %w", line, err)
		}

		parsed.prototype[from] = to

		// The comment names the source: "( а → a ) CYRILLIC SMALL LETTER A → LATIN SMALL LETTER A".
		if runes := []rune(from); len(runes) == 1 {
			_, names, _ := strings.Cut(comment, ") ")
			parsed.name[runes[0]], _, _ = strings.Cut(names, " → ")
		}
	}

	if parsed.version == "" || parsed.date == "" || len(parsed.prototype) == 0 {
		return parsed, fmt.Errorf("not a confusables.txt: version %q, date %q, %d mappings", parsed.version, parsed.date, len(parsed.prototype))
	}

	return parsed, scanner.Err()
}

// codePoints reads space-separated hex code points ("0072 006E") as a string.
func codePoints(text string) (string, error) {
	var builder strings.Builder

	for _, hex := range strings.Fields(text) {
		codePoint, err := strconv.ParseUint(hex, 16, 32)
		if err != nil {
			return "", err
		}

		builder.WriteRune(rune(codePoint))
	}

	return builder.String(), nil
}

// lookalikes maps each letter or digit outside ASCII that looks like ASCII letters or digits to them.
func (c confusables) lookalikes() map[rune]string {
	// The ASCII characters of each prototype: "l" has 1, I, l and |.
	ascii := map[string][]rune{}

	for r := rune('!'); r <= '~'; r++ {
		prototype, ok := c.prototype[string(r)]
		if !ok {
			prototype = string(r)
		}

		ascii[prototype] = append(ascii[prototype], r)
	}

	out := map[rune]string{}

	for from, prototype := range c.prototype {
		runes := []rune(from)
		if len(runes) != 1 || runes[0] < 0x80 || !unicode.IsLetter(runes[0]) && !unicode.IsDigit(runes[0]) {
			continue
		}

		if to := pick(runes[0], prototype, ascii[prototype]); to != "" {
			out[runes[0]] = to
		}
	}

	return out
}

// pick is the ASCII r looks like: the character of its prototype's class that is the same kind as r,
// else the prototype itself when it is ASCII letters and digits ("fi" for ﬁ), else nothing.
func pick(r rune, prototype string, class []rune) string {
	for _, candidate := range class {
		if alphanumeric(string(candidate)) && sameKind(r, candidate) {
			return string(candidate)
		}
	}

	if alphanumeric(prototype) {
		return prototype
	}

	return ""
}

func sameKind(r, other rune) bool {
	return unicode.IsDigit(r) && unicode.IsDigit(other) || unicode.IsUpper(r) && unicode.IsUpper(other) || unicode.IsLower(r) && unicode.IsLower(other)
}

// alphanumeric reports whether text is made of ASCII letters and digits only.
func alphanumeric(text string) bool {
	return text != "" && !strings.ContainsFunc(text, func(r rune) bool {
		return r >= 0x80 || !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// table is the generated Go file.
func (c confusables) table() ([]byte, error) {
	lookalikes := c.lookalikes()

	var buffer bytes.Buffer
	fmt.Fprintf(&buffer, "// Code generated by go run ./internal/gen; DO NOT EDIT.\n\n")
	fmt.Fprintf(&buffer, "package guard\n\n")
	fmt.Fprintf(&buffer, "// lookalike maps each letter or digit outside ASCII that looks like ASCII letters or digits to them\n")
	fmt.Fprintf(&buffer, "// (%d characters), from Unicode's confusables.txt version %s of %s.\n", len(lookalikes), c.version, c.date)
	fmt.Fprintf(&buffer, "var lookalike = map[rune]string{\n")

	for _, r := range slices.Sorted(maps.Keys(lookalikes)) {
		fmt.Fprintf(&buffer, "0x%04X: %q, // %s\n", r, lookalikes[r], c.name[r])
	}

	fmt.Fprintf(&buffer, "}\n")

	return format.Source(buffer.Bytes())
}
