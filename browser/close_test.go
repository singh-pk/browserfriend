package browser

import (
	"slices"
	"testing"
)

func (f *fakeBrowser) called(method string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Contains(f.methods, method)
}

// Close refuses a browser the session did not open (it is never sent Browser.close), closes its own
// one and returns once the port stops answering, and treats a closed browser as done.
func TestClose(t *testing.T) {
	t.Parallel()
	f := newFakeBrowser(t)
	c := f.config(tempConfig(t))

	if err := Close(c); err == nil || f.called("Browser.close") {
		t.Fatalf("closed a browser it did not open: %v", err)
	}
	if !IsRunning(c).Running {
		t.Fatal("the other browser stopped")
	}

	recordSession(c, f.ws)
	if err := Close(c); err != nil {
		t.Fatal(err)
	}
	if !f.called("Browser.close") || IsRunning(c).Running {
		t.Fatal("own browser not closed")
	}
	if err := Close(c); err != nil {
		t.Errorf("an already closed browser: %v", err)
	}
}
