package textutil

import (
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestNumbers(t *testing.T) {
	t.Parallel()
	if Num(3) != "3" || Num(2.5) != "2.5" || Num(-0.125) != "-0.125" {
		t.Error("Num")
	}
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", -1234567: "-1,234,567", 100000: "100,000"} {
		if got := Grouped(n); got != want {
			t.Errorf("Grouped(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestLengthsAndCuts(t *testing.T) {
	t.Parallel()
	if JSLen("héllo") != 5 || JSLen("😀") != 2 {
		t.Error("JSLen counts UTF-16 units")
	}
	if Cut("héllo", 2) != "hé" || Cut("abc", 0) != "" || Cut("abc", 9) != "abc" {
		t.Error("Cut")
	}
	if got := Shorten("the quick brown fox jumps", 12); got != "the quick…" {
		t.Errorf("Shorten at a word: %q", got)
	}
	if got := Shorten("abcdefghij", 5); got != "abcd…" {
		t.Errorf("Shorten without a space: %q", got)
	}
	if Shorten("short", 9) != "short" || Shorten("long text", 1) != "" {
		t.Error("Shorten edges")
	}
	if s := []rune(Shorten("ä ö ü ß é è ê ë î ï", 7)); len(s) > 7 {
		t.Errorf("Shorten over the limit: %q", string(s))
	}
}

func TestHost(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		"https://WWW.Example.com/jobs": "example.com",
		"example.org/path":             "example.org",
		"http://a.b.c:8080/x":          "a.b.c",
		"":                             "",
	} {
		if got := Host(raw); got != want {
			t.Errorf("Host(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestHasWord(t *testing.T) {
	t.Parallel()
	cases := []struct {
		text, w string
		fold    bool
		want    bool
	}{
		{"Senior Go engineer", "go", true, true},
		{"Senior Go engineer", "go", false, false},
		{"Google and Golang", "go", true, false},
		{"go-to person", "go", false, true},
		{"golang go", "go", false, true},
		{"Café crème", "café", true, true},
		{"x", "", false, false},
	}
	for _, c := range cases {
		if got := HasWord(c.text, c.w, c.fold); got != c.want {
			t.Errorf("HasWord(%q, %q, %v) = %v", c.text, c.w, c.fold, got)
		}
	}
}

func TestSentences(t *testing.T) {
	t.Parallel()
	got := Sentences("We use Go, Rust etc. for work. It costs 2.5 dollars! Really? Ask J. Smith.\nNew line no stop")
	want := []string{"We use Go, Rust etc. for work.", "It costs 2.5 dollars!", "Really?", "Ask J. Smith.", "New line no stop"}
	if !slices.Equal(got, want) {
		t.Errorf("Sentences = %q", got)
	}
	if got := Sentences(`He said "stop." Then left.`); len(got) != 2 {
		t.Errorf("closing quote stays with its sentence: %q", got)
	}
}

func TestMarshalNoHTMLEscape(t *testing.T) {
	t.Parallel()
	if got := string(Marshal(map[string]string{"a": "<b>&"}, "")); got != `{"a":"<b>&"}` {
		t.Errorf("Marshal = %s", got)
	}
	if got := string(Marshal([]int{1}, " ")); got != "[\n 1\n]" {
		t.Errorf("indented = %q", got)
	}
}

func TestSliceLast(t *testing.T) {
	t.Parallel()
	for _, c := range [][3]int{{10, 3, 7}, {10, 0, 0}, {10, -4, 4}, {2, 5, 0}, {2, -5, 2}} {
		if got := SliceLast(c[0], c[1]); got != c[2] {
			t.Errorf("SliceLast(%d, %d) = %d, want %d", c[0], c[1], got, c[2])
		}
	}
}

func TestFold(t *testing.T) {
	t.Parallel()
	if Fold("Café Zürich") != "cafe zurich" || Fold("SÃO") != "sao" {
		t.Errorf("Fold = %q", Fold("Café Zürich"))
	}
}

func TestWordsRe(t *testing.T) {
	t.Parallel()
	if WordsRe([]string{" ", ""}, false) != nil {
		t.Error("no terms should give nil")
	}
	re := WordsRe([]string{"nurse", "staff nurse", "C++", "Go"}, false)
	if got := strings.Join(Words(re, "Staff Nurse, go,c++ and gopher; Ärztin-go"), "|"); got != "Staff Nurse|go|c++|go" {
		t.Errorf("words %q", got)
	}
	if re.MatchString("nursery") || re.MatchString("ergo") {
		t.Error("matched inside a word")
	}
	pl := WordsRe([]string{"box", "agent"}, true)
	if got := strings.Join(Words(pl, "boxes, agents and agent"), "|"); got != "boxes|agents|agent" {
		t.Errorf("plurals %q", got)
	}
	if WordsRe([]string{"agent"}, false).MatchString("agents") {
		t.Error("plural matched without plurals")
	}
	if Words(nil, "x") != nil {
		t.Error("nil re")
	}
}

func TestSmallHelpers(t *testing.T) {
	t.Parallel()
	if got := Squash("  a \n\t b  c "); got != "a b c" {
		t.Errorf("Squash = %q", got)
	}
	for in, want := range map[string]string{"acme.com/jobs": "https://acme.com/jobs", " http://x.io ": "http://x.io", "": ""} {
		if got := WithScheme(in); got != want {
			t.Errorf("WithScheme(%q) = %q, want %q", in, got, want)
		}
	}
	if got := Unique([]string{" London", "london", "", "Remote", "LONDON ", "Remote"}); strings.Join(got, "|") != "London|Remote" {
		t.Errorf("Unique = %q", got)
	}
}

func TestStartsWord(t *testing.T) {
	t.Parallel()
	cases := []struct {
		text, w string
		want    bool
	}{
		{"We offer visa sponsorship.", "sponsor", true},
		{"Unsponsored roles", "sponsor", false},
		{"Équipe à Paris", "équipe", true},
		{"rééquipe", "équipe", false},
		{"2x faster", "x", false},
		{"Python3", "python", true},
	}
	for _, c := range cases {
		if got := StartsWord(c.text, c.w, true); got != c.want {
			t.Errorf("StartsWord(%q, %q) = %v", c.text, c.w, got)
		}
	}
	// HasWord treats every number as part of a word, like WordsRe: "5" inside "²5" is not a word.
	if HasWord("x²5 y", "5", false) || !HasWord("x 5 y", "5", false) {
		t.Error("HasWord number boundary")
	}
}

func TestURLsIn(t *testing.T) {
	t.Parallel()
	got := URLsIn(`see (https://en.wikipedia.org/wiki/Go_(language)) and [https://a.example/x]`, -1)
	if len(got) != 2 || got[0] != "https://en.wikipedia.org/wiki/Go_(language" || got[1] != "https://a.example/x" {
		t.Errorf("%q", got)
	}
}

func TestKeysAndSlugs(t *testing.T) {
	t.Parallel()
	if got := LowerSet("Go go GO Rust"); len(got) != 2 || !got["go"] || !got["rust"] {
		t.Errorf("LowerSet = %v", got)
	}
	if got := LooseKey("  Pay: $120k–150k / yr. (USD) "); got != "pay $120k 150k yr. usd" {
		t.Errorf("LooseKey = %q", got)
	}
	for in, want := range map[string]bool{"https://a.b/c": true, "http://a.b": true, "ftp://a.b": false, "mailto:x@y.z": false} {
		u, err := url.Parse(in)
		if err != nil {
			t.Fatal(err)
		}
		if got := WebScheme(u); got != want {
			t.Errorf("WebScheme(%q) = %v", in, got)
		}
	}
	for _, c := range []struct {
		in       string
		max      int
		fallback string
		want     string
	}{
		{"Café Ops!", 0, "x", "cafe-ops"},
		{"Café Ops!", 6, "x", "cafe-o"},
		{"ab-cd", 3, "x", "ab"},
		{"!!!", 0, "untitled", "untitled"},
	} {
		if got := Slug(c.in, c.max, c.fallback); got != c.want {
			t.Errorf("Slug(%q, %d) = %q, want %q", c.in, c.max, got, c.want)
		}
	}
}
