package browserfriend

import (
	"maps"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/cdproto/target"
)

const personApp, browserApp = 10, 20

// fakeSystem stands in for the front app, the person's last input and the browser's pages.
type fakeSystem struct {
	front, given atomic.Int64
	input        atomic.Int64 // when the person last used the mouse or keyboard, in UnixNano; 0 for never

	mutex  sync.Mutex
	open   map[target.ID]bool // nil: the pages cannot be listed
	listed int
}

func newFakeSystem(t *testing.T) *fakeSystem {
	t.Helper()

	system := &fakeSystem{open: map[target.ID]bool{"t1": true}}
	system.front.Store(personApp)

	savedFront, savedForward, savedInput := frontApp, bringForward, sinceInput

	t.Cleanup(func() { frontApp, bringForward, sinceInput = savedFront, savedForward, savedInput })

	frontApp = func() int { return int(system.front.Load()) }
	bringForward = func(pid int) {
		system.given.Add(1)
		system.front.Store(int64(pid))
	}
	sinceInput = func() time.Duration {
		if last := system.input.Load(); last != 0 {
			return time.Since(time.Unix(0, last))
		}

		return longAgo
	}

	return system
}

func (f *fakeSystem) pages() map[target.ID]bool {
	f.mutex.Lock()
	defer f.mutex.Unlock()

	f.listed++

	return maps.Clone(f.open)
}

// popUp opens a page and brings the browser forward, as Chrome does for a page's pop-up.
func (f *fakeSystem) popUp(id target.ID) {
	f.mutex.Lock()
	f.open[id] = true
	f.mutex.Unlock()
	f.front.Store(browserApp)
}

// openBehind opens a page without bringing the browser forward, as a tab opened in the background.
func (f *fakeSystem) openBehind(id target.ID) {
	f.mutex.Lock()
	f.open[id] = true
	f.mutex.Unlock()
}

// switchToBrowser is the person clicking the browser or pressing ⌘-Tab.
func (f *fakeSystem) switchToBrowser() {
	f.input.Store(time.Now().UnixNano())
	f.front.Store(browserApp)
}

// typing is the person using their own app.
func (f *fakeSystem) typing() { f.input.Store(time.Now().UnixNano()) }

func (f *fakeSystem) expect(t *testing.T, when string, front, given int) {
	t.Helper()

	if f.front.Load() != int64(front) || f.given.Load() != int64(given) {
		t.Fatalf("%s: front %d after %d give-backs, want %d after %d", when, f.front.Load(), f.given.Load(), front, given)
	}
}

// A pop-up gives the focus back each time while the watch runs, and once more as it ends; never after.
func TestWatchFocusPopUps(t *testing.T) { //nolint:paralleltest // it stands in for the system
	system := newFakeSystem(t)
	end := watchFocus(personApp, browserApp, system.pages)

	system.popUp("t2")
	time.Sleep(5 * focusCheck)
	system.expect(t, "a pop-up", personApp, 1)

	system.popUp("t3") // just as the action ends
	end()
	end()
	system.expect(t, "a pop-up at the end", personApp, 2)

	system.switchToBrowser() // after the action
	time.Sleep(3 * focusCheck)
	system.expect(t, "after the watch", browserApp, 2)
}

// The person's own switch to the browser is left alone, and the watch ends for the rest of the action:
// not even its end takes the focus back.
func TestWatchFocusPersonSwitches(t *testing.T) { //nolint:paralleltest // it stands in for the system
	system := newFakeSystem(t)
	end := watchFocus(personApp, browserApp, system.pages)

	time.Sleep(2 * focusCheck)
	system.switchToBrowser()
	time.Sleep(5 * focusCheck)
	system.expect(t, "the person switched", browserApp, 0)

	system.popUp("t2") // while the person is in the browser
	time.Sleep(3 * focusCheck)
	end()
	system.expect(t, "a pop-up after the person switched", browserApp, 0)
}

// A pop-up while the person types in their own app is still a pop-up: recent input with a new page.
func TestWatchFocusPopUpWhileTyping(t *testing.T) { //nolint:paralleltest // it stands in for the system
	system := newFakeSystem(t)
	end := watchFocus(personApp, browserApp, system.pages)

	defer end()

	system.typing()
	system.popUp("t2")
	time.Sleep(3 * focusCheck)
	system.expect(t, "a pop-up while typing", personApp, 1)
}

// The browser coming forward with no new page and no input from the person (a page focusing its window)
// is given back.
func TestWatchFocusNoInput(t *testing.T) { //nolint:paralleltest // it stands in for the system
	system := newFakeSystem(t)
	end := watchFocus(personApp, browserApp, system.pages)

	defer end()

	system.typing()
	time.Sleep(personSwitch + focusCheck) // the input is no longer recent
	system.front.Store(browserApp)
	time.Sleep(3 * focusCheck)
	system.expect(t, "forward with no input", personApp, 1)
}

// A tab the action opened in the background is noted while the browser is behind, so the person's
// later switch is not taken for a pop-up.
func TestWatchFocusBackgroundTab(t *testing.T) { //nolint:paralleltest // it stands in for the system
	system := newFakeSystem(t)
	end := watchFocus(personApp, browserApp, system.pages)

	defer end()

	system.openBehind("t2")
	time.Sleep(pagesCheck*focusCheck + 3*focusCheck)
	system.switchToBrowser()
	time.Sleep(3 * focusCheck)
	system.expect(t, "the person switched after a background tab", browserApp, 0)
}

// A pop-up is given back, and the person's switch after it is still theirs.
func TestWatchFocusPopUpThenPerson(t *testing.T) { //nolint:paralleltest // it stands in for the system
	system := newFakeSystem(t)
	end := watchFocus(personApp, browserApp, system.pages)

	defer end()

	system.popUp("t2")
	time.Sleep(3 * focusCheck)
	system.expect(t, "a pop-up", personApp, 1)

	system.switchToBrowser()
	time.Sleep(3 * focusCheck)
	system.expect(t, "the person switched after a pop-up", browserApp, 1)
}

// When the pages cannot be listed, the person's input alone tells: recent input leaves the browser in
// front, none gives the focus back.
func TestWatchFocusPagesUnknown(t *testing.T) { //nolint:paralleltest // it stands in for the system
	system := newFakeSystem(t)
	system.open = nil
	end := watchFocus(personApp, browserApp, system.pages)

	system.front.Store(browserApp)
	time.Sleep(3 * focusCheck)
	system.expect(t, "unknown pages, no input", personApp, 1)

	system.switchToBrowser()
	time.Sleep(3 * focusCheck)
	end()
	system.expect(t, "unknown pages, the person switched", browserApp, 1)
}

// The pages are listed only now and then while the browser is behind, not at every check.
func TestWatchFocusListsPagesSparingly(t *testing.T) { //nolint:paralleltest // it stands in for the system
	system := newFakeSystem(t)
	end := watchFocus(personApp, browserApp, system.pages)

	time.Sleep(2*pagesCheck*focusCheck + focusCheck/2)
	end()

	system.mutex.Lock()
	listed := system.listed
	system.mutex.Unlock()

	if listed < 2 || listed > 4 { // once at the start, about twice since
		t.Errorf("the pages were listed %d times in %d checks", listed, 2*pagesCheck)
	}
}
