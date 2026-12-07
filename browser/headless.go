package browser

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Headless starts a throwaway headless Chrome with a temporary profile, for work that needs no
// signed-in browser (printing a PDF, drawing an image). It returns the debugging websocket and a stop
// function that closes the browser, waits for it and all its helper processes to end, and removes the
// profile. The profile is a folder in tmp, the temporary folder, whose name starts with prefix (both
// required): a prefix of the caller's own, so its cleanup of left-over folders (after a crash) finds them.
// Chrome picks a free port itself and names its websocket on stderr, so nothing is polled.
func Headless(ctx context.Context, exe, tmp, prefix string) (string, func(), error) {
	if tmp == "" {
		return "", nil, errors.New("browser.Headless needs a temporary folder")
	}
	if prefix == "" || strings.ContainsAny(prefix, `/\`) {
		return "", nil, fmt.Errorf("browser.Headless needs a folder name prefix, not %q", prefix)
	}
	dir, err := os.MkdirTemp(tmp, prefix)
	if err != nil {
		return "", nil, err
	}
	cmd := exec.Command(exe, "--headless=new", "--remote-debugging-port=0", "--remote-debugging-address=127.0.0.1",
		"--user-data-dir="+dir, "--no-first-run", "--no-default-browser-check", "about:blank")
	detach(cmd) // a process group of its own, so stop can end the helpers with it
	pr, pw, err := os.Pipe()
	if err != nil {
		os.RemoveAll(dir)
		return "", nil, err
	}
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		pr.Close()
		pw.Close()
		os.RemoveAll(dir)
		return "", nil, err
	}
	pw.Close()
	exited := make(chan struct{})
	go func() { cmd.Wait(); close(exited) }()
	var ws string
	var once sync.Once
	stop := func() {
		once.Do(func() { // safe to call twice: a second kill could reach a reused process group
			if ws != "" {
				closeBrowser(ws) // lets Chrome shut down and stop writing to its profile
			}
			select {
			case <-exited:
			case <-time.After(5 * time.Second):
			}
			killGroup(cmd) // anything left of it, helpers included
			<-exited
			os.RemoveAll(dir)
		})
	}
	wctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	select {
	case got, ok := <-ReadDevToolsURL(pr):
		if ok {
			ws = got
			return ws, stop, nil
		}
		stop()
		return "", nil, errors.New("headless Chrome exited before its debugging port opened")
	case <-wctx.Done():
		stop()
		return "", nil, errors.New("headless Chrome did not open its debugging port within 20 seconds")
	}
}

// closeBrowser asks the browser at ws to quit, waiting up to 5 s to reach it.
func closeBrowser(ws string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	askToClose(ctx, ws)
}

// askToClose asks the browser at ws to quit. It reports whether the browser was reached; it does not
// wait for it to exit.
func askToClose(ctx context.Context, ws string) bool {
	b, err := control(ctx, ws)
	if err != nil {
		return false
	}
	b.Call(ctx, "Browser.close", nil, nil) // it may drop the connection before it answers
	b.Close()
	return true
}
