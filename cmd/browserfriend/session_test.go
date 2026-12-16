package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend"
	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/browser/browsertest"
)

// runIn runs code with browserfriend run on home, and returns what it printed.
func runIn(t *testing.T, home string, args ...string) (string, error) {
	t.Helper()

	var stdout, stderr bytes.Buffer

	err := run(append([]string{"run", "--home", home}, args...), strings.NewReader(""), &stdout, &stderr)
	if err != nil {
		return stderr.String(), err
	}

	return strings.TrimSpace(stdout.String()), nil
}

// sessionHome is a home folder whose background session, if a test starts one, ends with the test.
func sessionHome(t *testing.T) string {
	t.Helper()

	home := t.TempDir()

	t.Cleanup(func() {
		if info, ok := readSessionInfo(home); ok {
			stopSession(context.Background(), home, info)
		}
	})

	return home
}

// gone waits until home has no background session answering.
func gone(home string, info sessionInfo) bool {
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if _, ok := readSessionInfo(home); !ok && !info.answers(context.Background()) {
			return true
		}
	}

	return false
}

// The first run starts the background session and the next one uses it; --once doesn't; stop ends it.
func TestRunSession(t *testing.T) {
	home := sessionHome(t)

	if got, err := runIn(t, home, "-e", "return 1"); err != nil || got != "1" {
		t.Fatalf("first run: %q %v", got, err)
	}

	first, ok := readSessionInfo(home)
	if !ok || first.Version != version || first.Config != "" {
		t.Fatalf("run-session.json: %+v %v", first, ok)
	}

	if info, _ := os.Stat(sessionPath(home)); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("run-session.json is %v, not only for this user", info.Mode().Perm())
	}

	if got, err := runIn(t, home, "-e", "return 2"); err != nil || got != "2" {
		t.Fatalf("second run: %q %v", got, err)
	}

	if second, _ := readSessionInfo(home); second != first {
		t.Errorf("the second run started another session: %+v, then %+v", first, second)
	}

	once := t.TempDir()
	if got, err := runIn(t, once, "--once", "-e", "return 3"); err != nil || got != "3" {
		t.Errorf("--once: %q %v", got, err)
	}

	if _, ok := readSessionInfo(once); ok {
		t.Error("--once started a background session")
	}

	run([]string{"stop", "--home", home}, strings.NewReader(""), io.Discard, io.Discard) // the browser part may refuse another's: not ours to judge here

	if !gone(home, first) {
		t.Error("stop left the background session running")
	}
}

// Only a request with the token in run-session.json is answered.
func TestSessionToken(t *testing.T) {
	home := sessionHome(t)

	if _, err := runIn(t, home, "-e", "return 1"); err != nil {
		t.Fatal(err)
	}

	info, _ := readSessionInfo(home)
	info.Token = strings.Repeat("0", len(info.Token))

	if response, err := info.call(t.Context(), sessionRequest{Code: "return 'ran'"}); err == nil {
		t.Errorf("a wrong token got an answer: %+v", response)
	}
}

// A run interrupted while its program runs ends that program, so the next run isn't kept waiting.
func TestSessionInterrupt(t *testing.T) {
	home := sessionHome(t)

	info, err := ensureSession(t.Context(), home, "")
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()

	if _, err := info.call(ctx, sessionRequest{Code: "for (;;) {}"}); err == nil {
		t.Fatal("the endless program returned")
	}

	start := time.Now()

	response, err := info.call(t.Context(), sessionRequest{Code: "return 'next'"})
	if err != nil || response.Text != "next" || time.Since(start) > 5*time.Second {
		t.Errorf("after the interrupt: %+v %v, in %v", response, err, time.Since(start))
	}
}

// The background session ends after tabs.idle_minutes without a program.
func TestSessionIdle(t *testing.T) {
	t.Setenv("BF_TEST_IDLE_UNIT", "50ms") // the session's minute: idle_minutes 2 is 100 ms

	home := sessionHome(t)
	os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"tabs": {"idle_minutes": 2}}`), 0o600)

	if _, err := runIn(t, home, "-e", "return 1"); err != nil {
		t.Fatal(err)
	}

	info, _ := readSessionInfo(home)
	if !gone(home, info) {
		t.Error("the idle session is still running")
	}
}

// A run-session.json left by a session that is gone is taken over; one that answers is not.
func TestClaimSession(t *testing.T) {
	home := t.TempDir()

	listener, _ := net.Listen("tcp", "127.0.0.1:0")
	stale := sessionInfo{PID: 1, Port: listener.Addr().(*net.TCPAddr).Port, Token: "old", Version: version}
	listener.Close()

	ours := sessionInfo{PID: os.Getpid(), Port: 1, Token: "new", Version: version}

	if err := os.WriteFile(sessionPath(home), fmt.Appendf(nil, `{"pid": 1, "port": %d, "token": "old"}`, stale.Port), 0o600); err != nil {
		t.Fatal(err)
	}

	if claimed, err := claimSession(t.Context(), home, ours); !claimed || err != nil {
		t.Fatalf("a stale file: %v %v", claimed, err)
	}

	if now, _ := readSessionInfo(home); now.Token != "new" {
		t.Errorf("run-session.json is %+v", now)
	}

	releaseSession(home, "someone else's")

	if _, ok := readSessionInfo(home); !ok {
		t.Error("released another session's file")
	}

	releaseSession(home, "new")

	if _, ok := readSessionInfo(home); ok {
		t.Error("kept its own file")
	}

	running := sessionHome(t)
	if _, err := runIn(t, running, "-e", "return 1"); err != nil {
		t.Fatal(err)
	}

	if claimed, _ := claimSession(t.Context(), running, ours); claimed {
		t.Error("took over a session that answers")
	}
}

// Programs in the background session go on in the same tab: the second one reads the page the first
// opened without naming it. Stop closes the browser the session started. Run with BF_CDP_TEST=1.
func TestSessionTabs(t *testing.T) {
	browsertest.Require(t)

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<title>Kept</title><p>still here</p>`)
	}))
	defer site.Close()

	listener, _ := net.Listen("tcp", "127.0.0.1:0")
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()

	home := sessionHome(t)
	settings := fmt.Sprintf(`{"browser": {"executable": %q, "port": %d}}`, browsertest.FakeBrowser(t), port)

	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}

	if got, err := runIn(t, home, "-e", fmt.Sprintf("bf.open({ url: %q }); return 'opened'", site.URL)); err != nil || got != "opened" {
		t.Fatalf("first run: %q %v", got, err)
	}

	if got, err := runIn(t, home, "-e", "return bf.snapshot()"); err != nil || !strings.Contains(got, "still here") || !strings.HasPrefix(got, "t1 ") {
		t.Errorf("second run: %q %v", got, err)
	}

	config, _ := browserfriend.BrowserConfig(home)

	if err := run([]string{"stop", "--home", home}, strings.NewReader(""), io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}

	if browser.WebSocketURL(config) != "" {
		t.Error("stop left the browser open")
	}
}
