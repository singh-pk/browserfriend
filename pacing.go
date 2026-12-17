package browserfriend

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/singh-pk/browserfriend/internal/safefile"
)

// captchaMemory is how long a site that showed a captcha keeps the captcha gap after it last showed one.
const captchaMemory = time.Hour

// siteLoads paces page loads per site for every session on one home, so two agents on one site load
// its pages no faster than one would, and all of them slow down once it has shown any of them a
// captcha. The record is sites.json in the home, read and written under sites.lock, a file created
// only while one process changes it. With no home it is kept in this process only.
type siteLoads struct {
	file   string // sites.json, or "" to keep the record in memory
	mutex  sync.Mutex
	memory map[string]siteRecord // the record when file is ""
}

// siteRecord is what sessions know about one site.
type siteRecord struct {
	Next    time.Time `json:"next"`             // the earliest next page load
	Captcha time.Time `json:"captcha,omitzero"` // when it last showed a captcha
}

// captcha reports whether the site still keeps the captcha gap at now.
func (r siteRecord) captcha(now time.Time) bool {
	return !r.Captcha.IsZero() && now.Sub(r.Captcha) < captchaMemory
}

func newSiteLoads(home string) *siteLoads {
	if home == "" {
		return &siteLoads{memory: map[string]siteRecord{}}
	}

	return &siteLoads{file: filepath.Join(home, "sites.json")}
}

// reserve takes the next page load on host: the time it may start, which is now or later, and makes the
// one after it wait a gap past that. gap gives the gap, given whether the site keeps the captcha gap.
// Loads reserved together, here or in another process, each get their own turn.
func (l *siteLoads) reserve(host string, gap func(captcha bool) time.Duration) time.Time {
	var turn time.Time

	l.change(host, func(record *siteRecord, now time.Time) {
		turn = now
		if record.Next.After(now) {
			turn = record.Next
		}

		record.Next = turn.Add(gap(record.captcha(now)))
	})

	return turn
}

// loaded notes a page load on host that reserve did not see, such as one a click started: the next
// load there waits a gap from now, unless it already waits longer.
func (l *siteLoads) loaded(host string, gap func(captcha bool) time.Duration) {
	l.change(host, func(record *siteRecord, now time.Time) {
		if next := now.Add(gap(record.captcha(now))); next.After(record.Next) {
			record.Next = next
		}
	})
}

// sawCaptcha makes loads on host wait the captcha gap for the next captchaMemory.
func (l *siteLoads) sawCaptcha(host string) {
	l.change(host, func(record *siteRecord, now time.Time) { record.Captcha = now })
}

// change applies edit to host's record, with no other session changing the record meanwhile. Records
// with nothing left to wait for are dropped.
func (l *siteLoads) change(host string, edit func(record *siteRecord, now time.Time)) {
	l.mutex.Lock()
	defer l.mutex.Unlock()

	if l.file == "" {
		record := l.memory[host]
		edit(&record, time.Now())
		l.memory[host] = record

		return
	}

	defer lockFile(l.file + ".lock")()

	records := map[string]siteRecord{}
	if data, err := os.ReadFile(l.file); err == nil {
		json.Unmarshal(data, &records) // an unreadable record starts again empty
	}

	now := time.Now()
	record := records[host]
	edit(&record, now)
	records[host] = record

	for site, kept := range records {
		if !kept.Next.After(now) && !kept.captcha(now) {
			delete(records, site)
		}
	}

	if data, err := json.Marshal(records); err == nil {
		safefile.Write(l.file, data, 0o600) // a record that can't be saved paces only this load
	}
}

// staleLock is how old a lock file is when its process is taken to have died holding it. Holding it
// takes a read and a write of a small file.
const staleLock = 5 * time.Second

// lockFile waits until it has created file, a lock no other process holds, and returns its release. A
// lock older than staleLock is taken over. A lock that can't be made at all, such as in a folder that
// isn't there, isn't waited for: pacing is best effort.
func lockFile(file string) (unlock func()) {
	give := time.Now().Add(staleLock)

	for {
		created, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			created.Close()

			return func() { os.Remove(file) }
		}

		// No home folder yet: no lock to wait for. Any other error is the lock held, or on Windows
		// being removed (access is denied until it is gone), so it is waited for.
		if errors.Is(err, os.ErrNotExist) {
			return func() {}
		}

		if info, statErr := os.Stat(file); statErr == nil && time.Since(info.ModTime()) > staleLock {
			os.Remove(file)

			continue
		}

		if time.Now().After(give) {
			return func() {}
		}

		time.Sleep(2 * time.Millisecond)
	}
}
