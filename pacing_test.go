package browserfriend

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Loads reserved at once on one site, from two records on one home as two processes would have, each
// get their own turn a gap apart; another site is not held up.
func TestSiteLoadsShared(t *testing.T) {
	for _, home := range []string{t.TempDir(), ""} {
		first, second := newSiteLoads(home), newSiteLoads(home)
		if home == "" {
			second = first // with no home, only one process's sessions share
		}

		const gap = 80 * time.Millisecond

		fixed := func(bool) time.Duration { return gap }

		var (
			mutex sync.Mutex
			turns []time.Time
			group sync.WaitGroup
		)

		for i := range 6 {
			group.Go(func() {
				turn := []*siteLoads{first, second}[i%2].reserve("example.com", fixed)

				mutex.Lock()
				defer mutex.Unlock()

				turns = append(turns, turn)
			})
		}

		group.Wait()
		slices.SortFunc(turns, func(a, b time.Time) int { return a.Compare(b) })

		for i := 1; i < len(turns); i++ {
			if apart := turns[i].Sub(turns[i-1]); apart < gap {
				t.Errorf("home %q: turns %d and %d are %v apart, under the %v gap", home, i-1, i, apart, gap)
			}
		}

		if wait := time.Until(first.reserve("other.example", fixed)); wait > 0 {
			t.Errorf("home %q: another site waited %v", home, wait)
		}
	}
}

// A captcha one session saw gives the other its captcha gap, for captchaMemory.
func TestSiteLoadsCaptcha(t *testing.T) {
	home := t.TempDir()
	first, second := newSiteLoads(home), newSiteLoads(home)

	asked := func(captcha *bool) func(bool) time.Duration {
		return func(c bool) time.Duration { *captcha = c; return 0 }
	}

	var captcha bool

	second.reserve("example.com", asked(&captcha))

	if captcha {
		t.Error("the captcha gap before any captcha")
	}

	first.sawCaptcha("example.com")
	second.reserve("example.com", asked(&captcha))

	if !captcha {
		t.Error("no captcha gap after the other session saw a captcha")
	}

	second.loaded("example.com", asked(&captcha))

	if !captcha {
		t.Error("no captcha gap for a load a click started")
	}

	if old := (siteRecord{Captcha: time.Now().Add(-captchaMemory)}); old.captcha(time.Now()) {
		t.Error("a captcha older than captchaMemory still keeps the gap")
	}
}

// Sites with nothing left to wait for are dropped from the record.
func TestSiteLoadsPrune(t *testing.T) {
	home := t.TempDir()
	loads := newSiteLoads(home)

	loads.reserve("waits.example", func(bool) time.Duration { return time.Hour })
	loads.reserve("done.example", func(bool) time.Duration { return 0 })

	data, err := os.ReadFile(filepath.Join(home, "sites.json"))
	if err != nil {
		t.Fatal(err)
	}

	if text := string(data); !strings.Contains(text, "waits.example") || strings.Contains(text, "done.example") {
		t.Errorf("sites.json: %s", text)
	}

	if _, err := os.Stat(filepath.Join(home, "sites.json.lock")); !os.IsNotExist(err) {
		t.Errorf("the lock is left behind: %v", err)
	}
}

// A lock left by a process that died is taken over, and one that can't be made isn't waited for.
func TestLockFile(t *testing.T) {
	lock := filepath.Join(t.TempDir(), "sites.json.lock")
	os.WriteFile(lock, nil, 0o600)

	old := time.Now().Add(-2 * staleLock)
	os.Chtimes(lock, old, old)

	start := time.Now()

	lockFile(lock)()

	if took := time.Since(start); took > time.Second {
		t.Errorf("a stale lock took %v to take over", took)
	}

	start = time.Now()

	lockFile(filepath.Join(t.TempDir(), "missing", "sites.json.lock"))()

	if took := time.Since(start); took > 100*time.Millisecond {
		t.Errorf("a lock in a missing folder took %v", took)
	}
}

// Two sessions on one home wait site_gap_ms between their loads on one site, as one session would.
func TestSessionsShareSiteGap(t *testing.T) {
	home := t.TempDir()
	os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{ "site_gap_ms": [300, 300] }`), 0o600)

	var sessions []*Session

	for range 2 {
		session, err := New(Options{Home: home})
		if err != nil {
			t.Fatal(err)
		}

		t.Cleanup(func() { session.Close() })

		sessions = append(sessions, session)
	}

	// The gap runs from the first load's turn, not from when its record is saved, which a slow disk delays.
	start := time.Now()

	ctx := context.Background()
	if err := sessions[0].pace(ctx, "https://example.com/a"); err != nil {
		t.Fatal(err)
	}

	if err := sessions[1].pace(ctx, "https://www.example.com/b"); err != nil {
		t.Fatal(err)
	}

	if waited := time.Since(start); waited < 300*time.Millisecond {
		t.Errorf("the second session's load on the site came %v after the first, under the 300 ms gap", waited)
	}
}
