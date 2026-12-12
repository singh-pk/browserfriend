package browserfriend

import (
	"sync/atomic"
	"testing"
	"time"
)

// watchFocus gives the focus back each time the browser takes it while the watch runs, and once more as
// it ends; never after.
func TestWatchFocus(t *testing.T) { //nolint:paralleltest // it stands in for the system's front app
	const person, browserPID = 10, 20

	var front, given atomic.Int64

	front.Store(person)

	savedFront, savedForward := frontApp, bringForward

	t.Cleanup(func() { frontApp, bringForward = savedFront, savedForward })

	frontApp = func() int { return int(front.Load()) }
	bringForward = func(pid int) {
		given.Add(1)
		front.Store(int64(pid))
	}

	end := watchFocus(person, browserPID)

	front.Store(browserPID) // a pop-up brought the browser forward
	time.Sleep(5 * focusCheck)

	if front.Load() != person || given.Load() != 1 {
		t.Fatalf("front %d after %d give-backs, want %d after 1", front.Load(), given.Load(), person)
	}

	front.Store(browserPID) // again, just as the action ends
	end()
	end()

	if front.Load() != person || given.Load() != 2 {
		t.Fatalf("at the end: front %d after %d give-backs", front.Load(), given.Load())
	}

	front.Store(browserPID) // the person chose the browser after the action
	time.Sleep(3 * focusCheck)

	if given.Load() != 2 {
		t.Error("the focus was taken back after the watch ended")
	}
}
