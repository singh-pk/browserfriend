package cdp

import (
	"context"
	"fmt"
	"time"

	"github.com/chromedp/cdproto/cdp/jsonv2"
	"github.com/chromedp/chromedp"
)

// screenshotCap is how long Chrome may take over one screenshot: a tab it does not draw never answers.
const screenshotCap = 20 * time.Second

// Screenshot is a PNG of what the tab shows. It never takes the whole page at once: for that Chrome
// resizes the page for a moment, to a pixel and back, which the page's scripts see. A tab behind another
// of its window is ErrHidden.
func (t *Tab) Screenshot(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, screenshotCap)
	defer cancel()

	if err := t.show(ctx); err != nil {
		return nil, err
	}

	var shot struct {
		Data []byte `json:"data"`
	}
	if err := t.Call(ctx, "Page.captureScreenshot", map[string]any{"format": "png"}, &shot); err != nil {
		return nil, fmt.Errorf("the browser took no screenshot: %w", err)
	}

	return shot.Data, nil
}

// Screencast calls frame with a PNG of what the tab shows, now and each time it changes, scaled down to
// fit width by height, until StopScreencast. Calls come one at a time and must return soon: the tab's
// other events wait for them. A tab behind another of its window is ErrHidden.
func (t *Tab) Screencast(ctx context.Context, width, height int, frame func(png []byte, at time.Time)) error {
	if err := t.show(ctx); err != nil {
		return err
	}

	t.mutex.Lock()
	t.screencast = frame
	t.mutex.Unlock()

	return t.Call(ctx, "Page.startScreencast", map[string]any{"format": "png", "maxWidth": width, "maxHeight": height}, nil)
}

// StopScreencast ends the tab's Screencast.
func (t *Tab) StopScreencast(ctx context.Context) error {
	t.mutex.Lock()
	t.screencast = nil
	t.mutex.Unlock()

	return t.Call(ctx, "Page.stopScreencast", nil, nil)
}

// screencastFrame hands a frame of the screencast on, and tells Chrome to send the next.
func (t *Tab) screencastFrame(params jsonv2.Value) {
	var event struct {
		Data      []byte `json:"data"`
		SessionID int64  `json:"sessionId"`
	}
	if jsonv2.Unmarshal(params, &event, chromedp.DefaultUnmarshalOptions) != nil {
		return
	}

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		t.Call(ctx, "Page.screencastFrameAck", map[string]any{"sessionId": event.SessionID}, nil)
	}()

	t.mutex.Lock()
	frame := t.screencast
	t.mutex.Unlock()

	if frame != nil {
		frame(event.Data, time.Now())
	}
}
