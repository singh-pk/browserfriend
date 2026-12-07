package guard

import "testing"

func TestShorten(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		in   string
		n    int
		want string
	}{
		{"the quick brown fox jumps", 12, "the quick…"},
		{"abcdefghij", 5, "abcd…"},
		{"short", 9, "short"},
		{"long text", 1, ""},
	} {
		if got := shorten(c.in, c.n); got != c.want {
			t.Errorf("shorten(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
	if s := []rune(shorten("ä ö ü ß é è ê ë î ï", 7)); len(s) > 7 {
		t.Errorf("over the limit: %q", string(s))
	}
}

func TestSquash(t *testing.T) {
	t.Parallel()
	if got := squash("  a \n\t b  c "); got != "a b c" {
		t.Errorf("squash = %q", got)
	}
}
