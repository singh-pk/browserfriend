package cdp

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// settled waits until done reports the events sent so far dispatched.
func settled(t *testing.T, done func() bool) {
	t.Helper()

	for deadline := time.Now().Add(2 * time.Second); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("events not dispatched")
		}
	}
}

// A tab records requests only when its connection does.
func TestNetworkOnlyWhenRecording(t *testing.T) {
	t.Parallel()

	fake := newFake(t, nil)
	newTab(t, fake)

	if len(fake.calls("Network.enable")) != 0 {
		t.Error("Network enabled without RecordRequests")
	}

	recording := newFake(t, nil)
	browser := connect(t, recording)
	browser.RecordRequests()

	if _, err := browser.NewTab(context.Background(), true); err != nil {
		t.Fatal(err)
	}

	if calls := recording.calls("Network.enable"); len(calls) != 1 || calls[0].SessionID != "S1" {
		t.Errorf("Network.enable: %v", calls)
	}
}

// A request goes from sent to its response and size; a redirect is the same request at its new
// address; an error status and a failure count as failed, a cancel does not, nor a site without a
// favicon (which a visible Chrome asks every site for). Every one is listed.
func TestRequestsRecorded(t *testing.T) {
	t.Parallel()

	fake := newFake(t, nil)
	browser := connect(t, fake)
	browser.RecordRequests()

	tab, err := browser.NewTab(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}

	sent := func(id, url, kind string) {
		fake.event("S1", "Network.requestWillBeSent", map[string]any{"requestId": id, "type": kind, "request": map[string]any{"method": "GET", "url": url}})
	}
	sent("1", "https://example.com/", "Document")
	fake.event("S1", "Network.responseReceived", map[string]any{"requestId": "1", "response": map[string]any{"status": 301}})
	sent("1", "https://www.example.com/", "Document")
	fake.event("S1", "Network.responseReceived", map[string]any{"requestId": "1", "response": map[string]any{"status": 200}})
	fake.event("S1", "Network.loadingFinished", map[string]any{"requestId": "1", "encodedDataLength": 1234})
	sent("2", "https://example.com/api", "Fetch")
	fake.event("S1", "Network.responseReceived", map[string]any{"requestId": "2", "response": map[string]any{"status": 500}})
	fake.event("S1", "Network.loadingFinished", map[string]any{"requestId": "2", "encodedDataLength": 10})
	sent("3", "https://gone.example/x.js", "Script")
	fake.event("S1", "Network.loadingFailed", map[string]any{"requestId": "3", "errorText": "net::ERR_NAME_NOT_RESOLVED"})
	sent("4", "https://example.com/slow", "XHR")
	fake.event("S1", "Network.loadingFailed", map[string]any{"requestId": "4", "errorText": "net::ERR_ABORTED", "canceled": true})
	sent("5", "https://example.com/favicon.ico", "Other")
	fake.event("S1", "Network.responseReceived", map[string]any{"requestId": "5", "response": map[string]any{"status": 404}})
	fake.event("S1", "Network.loadingFinished", map[string]any{"requestId": "unknown"})
	settled(t, func() bool { requests := tab.Requests(); return len(requests) == 5 && requests[4].Status == 404 })

	want := []Request{
		{ID: "1", Method: "GET", Status: 200, Type: "Document", Size: 1234, URL: "https://www.example.com/"},
		{ID: "2", Method: "GET", Status: 500, Type: "Fetch", Size: 10, URL: "https://example.com/api"},
		{ID: "3", Method: "GET", Type: "Script", Error: "net::ERR_NAME_NOT_RESOLVED", URL: "https://gone.example/x.js"},
		{ID: "4", Method: "GET", Type: "XHR", Error: "canceled", URL: "https://example.com/slow"},
		{ID: "5", Method: "GET", Status: 404, Type: "Other", URL: "https://example.com/favicon.ico"},
	}
	if got := tab.Requests(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("requests\n%v\nwant\n%v", got, want)
	}

	if failed, again := tab.Failed(), tab.Failed(); failed != 2 || again != 0 {
		t.Errorf("failed %d then %d, want 2 then 0", failed, again)
	}
}

// A tab keeps its latest requests only.
func TestRequestsKeptLatest(t *testing.T) {
	t.Parallel()

	fake := newFake(t, nil)
	browser := connect(t, fake)
	browser.RecordRequests()

	tab, err := browser.NewTab(context.Background(), true)
	if err != nil {
		t.Fatal(err)
	}

	total := keptRequests + 20
	for i := range total {
		fake.event("S1", "Network.requestWillBeSent", map[string]any{"requestId": fmt.Sprint(i), "request": map[string]any{"url": "https://example.com/"}})
	}

	last := fmt.Sprint(total - 1)

	// Until the first event is dispatched there are no requests, so the wait checks for some first.
	settled(t, func() bool {
		requests := tab.Requests()

		return len(requests) > 0 && requests[len(requests)-1].ID == last
	})

	if requests := tab.Requests(); len(requests) != keptRequests || requests[0].ID != "20" {
		t.Errorf("kept %d, the first %s", len(requests), requests[0].ID)
	}
}

// Body is the response as text, decoded when Chrome sends it in base64, and says so when Chrome no
// longer keeps it.
func TestBody(t *testing.T) {
	t.Parallel()

	fake := newFake(t, func(message fakeMessage) (reply, bool) {
		if message.Method != "Network.getResponseBody" {
			return reply{}, false
		}

		switch message.Params["requestId"] {
		case "text":
			return reply{result: map[string]any{"body": `{"ok":true}`}}, true
		case "binary":
			return reply{result: map[string]any{"body": "aGk=", "base64Encoded": true}}, true
		}

		return reply{err: "No resource with given identifier found"}, true
	})
	_, tab := newTab(t, fake)
	ctx := testContext(t)

	for id, want := range map[string]string{"text": `{"ok":true}`, "binary": "hi"} {
		if body, err := tab.Body(ctx, id); err != nil || string(body) != want {
			t.Errorf("%s: %q %v", id, body, err)
		}
	}

	if _, err := tab.Body(ctx, "gone"); err == nil {
		t.Error("a body Chrome no longer keeps read")
	}
}

// In Chrome: a page's fetch and its broken image are recorded, and the fetched JSON is read back.
func TestRequestsInChrome(t *testing.T) {
	t.Parallel()

	browser := headless(t)
	browser.RecordRequests()

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"items":[1,2,3]}`)
		case "/":
			fmt.Fprint(w, `<!doctype html><img src="/missing.png"><script>fetch("/api").then(r => r.json()).then(() => document.title = "done")</script>`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(site.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)

	tab, err := browser.NewTab(ctx, false)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { tab.Close(ctx) })

	if err := tab.Open(ctx, site.URL); err != nil {
		t.Fatal(err)
	}

	byPath := map[string]Request{}

	settled(t, func() bool {
		for _, request := range tab.Requests() {
			byPath[strings.TrimPrefix(request.URL, site.URL)] = request
		}

		return byPath["/api"].Size > 0 && byPath["/missing.png"].Status != 0
	})

	if api, missing := byPath["/api"], byPath["/missing.png"]; api.Status != 200 || api.Type != "Fetch" || missing.Status != 404 || byPath["/"].Type != "Document" {
		t.Errorf("requests %+v", byPath)
	}

	if failed := tab.Failed(); failed != 1 {
		t.Errorf("failed %d, want 1", failed)
	}

	if body, err := tab.Body(ctx, byPath["/api"].ID); err != nil || string(body) != `{"items":[1,2,3]}` {
		t.Errorf("body %q: %v", body, err)
	}
}
