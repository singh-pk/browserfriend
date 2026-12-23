package cdp

import (
	"context"
	"encoding/base64"
	"testing"
	"time"
)

// Screenshot asks for what is in view and nothing that would resize the page.
func TestScreenshot(t *testing.T) {
	t.Parallel()

	fake := newFake(t, func(message fakeMessage) (reply, bool) {
		switch message.Method {
		case "Page.captureScreenshot":
			return reply{result: map[string]any{"data": base64.StdEncoding.EncodeToString([]byte("picture"))}}, true
		case "Runtime.evaluate":
			return reply{result: map[string]any{"result": map[string]any{"type": "string", "value": "visible"}}}, true
		}

		return reply{}, false
	})
	_, tab := newTab(t, fake)

	got, err := tab.Screenshot(context.Background())
	if err != nil || string(got) != "picture" {
		t.Errorf("%q %v", got, err)
	}

	if calls := fake.calls("Page.captureScreenshot"); len(calls) != 1 || len(calls[0].Params) != 1 {
		t.Errorf("captureScreenshot: %v", calls)
	}
}

// Each frame of a screencast is handed on and acknowledged, else Chrome sends no more; one that comes
// after StopScreencast is only acknowledged.
func TestScreencast(t *testing.T) {
	t.Parallel()

	fake := newFake(t, func(message fakeMessage) (reply, bool) {
		if message.Method == "Runtime.evaluate" {
			return reply{result: map[string]any{"result": map[string]any{"type": "string", "value": "visible"}}}, true
		}

		return reply{}, false
	})
	_, tab := newTab(t, fake)
	frames := make(chan string, 4)

	if err := tab.Screencast(context.Background(), 800, 600, func(png []byte, _ time.Time) { frames <- string(png) }); err != nil {
		t.Fatal(err)
	}

	frame := func(number int) {
		fake.event("S1", "Page.screencastFrame", map[string]any{"data": base64.StdEncoding.EncodeToString([]byte("frame")), "sessionId": number})
		settled(t, func() bool { return len(fake.calls("Page.screencastFrameAck")) == number })
	}
	frame(1)

	if got := <-frames; got != "frame" {
		t.Errorf("frame %q", got)
	}

	if err := tab.StopScreencast(context.Background()); err != nil {
		t.Fatal(err)
	}

	frame(2)

	if len(frames) != 0 {
		t.Error("a frame came after StopScreencast")
	}
}
