package page

import (
	"slices"
	"testing"
)

// Added keeps only the lines an action brought: a line that moved (its refs renumbered) is not new, and a
// line the page now has twice is new once.
func TestAdded(t *testing.T) {
	t.Parallel()

	before := []string{`- button "Add to cart" [click](e4)`, "Cart: 0", "Total"}
	after := []string{"Notice: saved", `- button "Add to cart" [click](e5)`, "Cart: 1", "Total", "Total"}

	if got, want := Added(before, after), []string{"Notice: saved", "Cart: 1", "Total"}; !slices.Equal(got, want) {
		t.Errorf("Added = %q, want %q", got, want)
	}

	if got := Added(after, after); len(got) != 0 {
		t.Errorf("Added on an unchanged page = %q, want none", got)
	}
}
