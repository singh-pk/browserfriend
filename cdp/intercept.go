package cdp

import (
	"context"
	"net/url"
	"time"

	"github.com/chromedp/cdproto/cdp/jsonv2"
	"github.com/chromedp/cdproto/target"
)

// Interception is what a connection's tabs stop before it reaches the network, for Decide to let
// through or not. It covers the requests of the tab's page and of the frames in it, those in processes
// of their own too (a payment form from another site); not those of service workers, nor what a
// WebSocket sends once open.
type Interception struct {
	Pages bool     // every document a tab or a frame in it loads
	Sites []string // every request to these hosts and their subdomains
	// Decide says whether request goes on; it runs on a goroutine of its own, and the request waits for
	// it. tab is the tab the request came from, for a frame's request too.
	Decide func(tab *Tab, request Paused) bool
}

// Paused is a request Interception stopped.
type Paused struct {
	URL    string
	Method string
	Page   bool // the document of the tab itself: a page it loads, not a frame's
}

// Host is the request's host name, without the port.
func (p Paused) Host() string {
	parsed, err := url.Parse(p.URL)
	if err != nil {
		return ""
	}

	return parsed.Hostname()
}

// Reading reports a request that only reads (GET, HEAD, OPTIONS): one that sends a change is anything
// else, such as a form posted.
func (p Paused) Reading() bool {
	return p.Method == "GET" || p.Method == "HEAD" || p.Method == "OPTIONS"
}

// Intercept sets what the tabs attached from now on stop (nil: nothing). Set it before the first tab
// is attached: tabs attached before keep what they had.
func (b *Browser) Intercept(interception *Interception) { b.interception.Store(interception) }

// patterns are the Fetch.enable patterns for interception: documents, and every request to its sites,
// with a port or without.
func (i *Interception) patterns() []map[string]any {
	var patterns []map[string]any
	if i.Pages {
		patterns = append(patterns, map[string]any{"urlPattern": "*", "resourceType": "Document", "requestStage": "Request"})
	}

	for _, site := range i.Sites {
		for _, host := range []string{site, "*." + site} {
			patterns = append(patterns,
				map[string]any{"urlPattern": "*://" + host + "/*", "requestStage": "Request"},
				map[string]any{"urlPattern": "*://" + host + ":*/*", "requestStage": "Request"})
		}
	}

	return patterns
}

// intercept starts the connection's interception on session, the tab's own or a frame's: requests stop
// for decide, and frames in processes of their own are attached as they start, so theirs stop too.
func (t *Tab) intercept(ctx context.Context, session target.SessionID) error {
	interception := t.browser.interception.Load()
	if interception == nil {
		return nil
	}

	if patterns := interception.patterns(); len(patterns) > 0 {
		if err := t.browser.call(ctx, session, "Fetch.enable", map[string]any{"patterns": patterns}, nil); err != nil {
			return err
		}
	}

	// A frame from another site starts paused until it is let go, so its first request is stopped too.
	return t.browser.call(ctx, session, "Target.setAutoAttach", map[string]any{
		"autoAttach": true, "waitForDebuggerOnStart": true, "flatten": true, "filter": []map[string]any{{"type": "iframe"}},
	}, nil)
}

// paused decides on a request Interception stopped, from params of Fetch.requestPaused on session, and
// lets it go on or stops it.
func (t *Tab) paused(session target.SessionID, params jsonv2.Value) {
	var request struct {
		RequestID    string `json:"requestId"`
		FrameID      string `json:"frameId"`
		ResourceType string `json:"resourceType"`
		Request      struct {
			URL    string `json:"url"`
			Method string `json:"method"`
		} `json:"request"`
	}
	if jsonv2.Unmarshal(params, &request) != nil {
		return
	}

	interception := t.browser.interception.Load()
	allowed := interception == nil || interception.Decide == nil || interception.Decide(t, Paused{
		URL: request.Request.URL, Method: request.Request.Method,
		Page: request.ResourceType == "Document" && request.FrameID == string(t.TargetID),
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if allowed {
		t.browser.call(ctx, session, "Fetch.continueRequest", map[string]any{"requestId": request.RequestID}, nil)
		return
	}

	// A document stopped answers No Content, which leaves the page as it was (a form keeps what was typed
	// in it) where a failure would put the browser's error page in its place. Anything else fails, so a
	// script does not take it for sent.
	if request.ResourceType == "Document" {
		t.browser.call(ctx, session, "Fetch.fulfillRequest", map[string]any{"requestId": request.RequestID, "responseCode": 204}, nil)
		return
	}

	t.browser.call(ctx, session, "Fetch.failRequest", map[string]any{"requestId": request.RequestID, "errorReason": "BlockedByClient"}, nil)
}

// frameAttached starts interception in a frame of the tab's that the browser attached on its own
// (Target.attachedToTarget), then lets the frame start.
func (t *Tab) frameAttached(params jsonv2.Value) {
	var attached struct {
		SessionID  target.SessionID `json:"sessionId"`
		TargetInfo struct {
			Type string `json:"type"`
		} `json:"targetInfo"`
	}
	if jsonv2.Unmarshal(params, &attached) != nil || attached.SessionID == "" {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if attached.TargetInfo.Type == "iframe" {
		t.browser.mutex.Lock()
		t.browser.frames[attached.SessionID] = t
		t.browser.mutex.Unlock()

		t.intercept(ctx, attached.SessionID)
	}

	t.browser.call(ctx, attached.SessionID, "Runtime.runIfWaitingForDebugger", nil, nil)
}

// frameDetached forgets a frame's session the browser detached (Target.detachedFromTarget).
func (t *Tab) frameDetached(params jsonv2.Value) {
	var detached struct {
		SessionID target.SessionID `json:"sessionId"`
	}
	if jsonv2.Unmarshal(params, &detached) == nil {
		t.browser.mutex.Lock()
		delete(t.browser.frames, detached.SessionID)
		t.browser.mutex.Unlock()
	}
}
