package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"time"

	"github.com/chromedp/cdproto/target"

	"github.com/singh-pk/browserfriend/cdp"
)

// plainProbe opens t in a plain Chrome, the control for what a person's browser on the same network
// gets: a fresh profile and a visible window, the address given on the command line, and nothing
// attached while the page loads. At each observation it is read the way the browserfriend attempt is
// (the same capture, in a world of its own, and a screenshot), then left alone again. It gets no input.
func plainProbe(ctx context.Context, chrome, dir string, t task) evidence {
	ev := evidence{
		TaskID: t.ID, RequestedURL: t.URL, Observation: int(observeAt[len(observeAt)-1].Seconds()),
		Protocol: "stealth-access-v2.2-60s (plain Chrome)", CapturedAt: time.Now().UTC().Format(time.RFC3339),
	}

	defer func() {
		data, _ := json.MarshalIndent(ev, "", "  ")
		os.WriteFile(filepath.Join(dir, "access.json"), data, 0o600)
	}()

	profile := filepath.Join(dir, "profile")
	os.MkdirAll(profile, 0o700)

	defer os.RemoveAll(profile) // after the browser closes: its cookies and page data stay out of the results

	start := time.Now()

	webSocket, stop, err := launchPlain(chrome, profile, t.URL)
	if err != nil {
		ev.Error = firstLine(err.Error())
		return ev
	}
	defer stop()

	for i, at := range observeAt {
		time.Sleep(time.Until(start.Add(at)))

		shot := snapshot{Elapsed: time.Since(start).Round(time.Millisecond).Seconds()}
		name := fmt.Sprintf("access-%d.png", i)

		captured, err := readPlain(ctx, webSocket, captureJS(t.Check), filepath.Join(dir, name))
		if err != nil {
			shot.CaptureError = firstLine(err.Error())
		} else {
			shot.URL, shot.Title, shot.Text, shot.Screenshot = captured.URL, captured.Title, captured.Text, name
			ev.Vendors, ev.Check = merge(ev.Vendors, captured.Vendors), captured.Check

			if i == 0 && captured.Status > 0 {
				ev.Responses = append(ev.Responses, response{URL: captured.URL, Status: captured.Status})
			}
		}

		ev.Snapshots = append(ev.Snapshots, shot)
	}

	return ev
}

type capture struct {
	URL     string   `json:"url"`
	Title   string   `json:"title"`
	Text    string   `json:"text"`
	Status  int      `json:"status"`
	Vendors []string `json:"vendors"`
	Check   *check   `json:"check"`
}

// readPlain attaches to the browser's one page, runs the capture in a world of its own, saves a
// screenshot to file, and detaches.
func readPlain(ctx context.Context, webSocket, captureJS, file string) (capture, error) {
	var captured capture

	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	connection, err := cdp.Connect(ctx, webSocket, &cdp.Tabs{})
	if err != nil {
		return captured, err
	}
	defer connection.Close()

	var targets struct {
		TargetInfos []struct {
			TargetID string `json:"targetId"`
			Type     string `json:"type"`
		} `json:"targetInfos"`
	}

	if err := connection.Call(ctx, "Target.getTargets", nil, &targets); err != nil {
		return captured, err
	}

	id := ""

	for _, info := range targets.TargetInfos {
		if info.Type == "page" {
			if id != "" {
				return captured, fmt.Errorf("more than one page open")
			}

			id = info.TargetID
		}
	}

	if id == "" {
		return captured, fmt.Errorf("no page open")
	}

	tab, err := connection.Attach(ctx, target.ID(id))
	if err != nil {
		return captured, err
	}
	defer tab.Detach(ctx)

	if err := tab.Eval(ctx, "(() => { "+captureJS+" })()", &captured); err != nil {
		return captured, err
	}

	return captured, saveScreenshot(ctx, tab, file)
}

var devToolsLine = regexp.MustCompile(`DevTools listening on (ws://\S+)`)

// launchPlain starts Chrome on profile with pageURL, on a debugging port Chrome picks and names on
// stderr. stop asks it to close over DevTools, so it shuts down with its helpers, and kills it if it
// is still running 10 s later.
func launchPlain(chrome, profile, pageURL string) (string, func(), error) {
	command := exec.Command(chrome, "--user-data-dir="+profile, "--no-first-run", "--no-default-browser-check",
		"--remote-debugging-port=0", pageURL)

	stderr, err := command.StderrPipe()
	if err != nil {
		return "", nil, err
	}

	if err := command.Start(); err != nil {
		return "", nil, err
	}

	exited := make(chan struct{})
	found := make(chan string, 1)

	go func() {
		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			if m := devToolsLine.FindStringSubmatch(scanner.Text()); m != nil {
				select {
				case found <- m[1]:
				default:
				}
			}
		}
	}()

	go func() {
		command.Wait()
		close(exited)
	}()

	webSocket := ""

	stop := func() {
		if webSocket != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)

			if connection, err := cdp.Connect(ctx, webSocket, &cdp.Tabs{}); err == nil {
				connection.Call(ctx, "Browser.close", nil, nil) // it may drop the connection before it answers
				connection.Close()
			}

			cancel()
		}

		select {
		case <-exited:
		case <-time.After(10 * time.Second):
			command.Process.Kill()
			<-exited
		}
	}

	select {
	case webSocket = <-found:
		return webSocket, stop, nil
	case <-exited:
		return "", nil, fmt.Errorf("plain Chrome exited before its debugging port opened")
	case <-time.After(20 * time.Second):
		stop()
		return "", nil, fmt.Errorf("plain Chrome did not open its debugging port in 20 s")
	}
}

// saveScreenshot saves the visible part of tab's page as a PNG.
func saveScreenshot(ctx context.Context, tab *cdp.Tab, file string) error {
	var shot struct {
		Data string `json:"data"`
	}

	if err := tab.Call(ctx, "Page.captureScreenshot", map[string]any{"format": "png"}, &shot); err != nil {
		return err
	}

	return writePNG(file, shot.Data)
}

// plainOutcome is the control's outcome for one attempt: a challenge's own check when it has one, else
// the judge's.
func plainOutcome(ctx context.Context, model, dir string, t task, ev evidence) (string, float64) {
	switch {
	case t.Check != "" && ev.Check != nil:
		return map[bool]string{true: "pass", false: "fail"}[ev.Check.Pass], 0
	case t.Check != "":
		return "uncertain", 0
	}

	v := judge(ctx, model, dir, ev)

	return v.Classification, v.CostUSD
}
