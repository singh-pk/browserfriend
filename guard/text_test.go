package guard

import "testing"

func TestShorten(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		input string
		limit int
		want  string
	}{
		{"the quick brown fox jumps", 12, "the quick…"},
		{"abcdefghij", 5, "abcd…"},
		{"short", 9, "short"},
		{"long text", 1, ""},
	} {
		if got := shorten(test.input, test.limit); got != test.want {
			t.Errorf("shorten(%q, %d) = %q, want %q", test.input, test.limit, got, test.want)
		}
	}

	if runes := []rune(shorten("ä ö ü ß é è ê ë î ï", 7)); len(runes) > 7 {
		t.Errorf("over the limit: %q", string(runes))
	}
}

func TestSquash(t *testing.T) {
	t.Parallel()

	if got := squash("  a \n\t b  c "); got != "a b c" {
		t.Errorf("squash = %q", got)
	}
}
