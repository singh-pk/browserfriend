package textutil

import "testing"

func TestShorten(t *testing.T) {
	t.Parallel()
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

func TestSquash(t *testing.T) {
	t.Parallel()
	if got := Squash("  a \n\t b  c "); got != "a b c" {
		t.Errorf("Squash = %q", got)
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
