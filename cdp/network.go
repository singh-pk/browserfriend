package cdp

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/url"

	"github.com/chromedp/cdproto/cdp/jsonv2"
	"github.com/chromedp/chromedp"
)

// Request is one network request of a tab that records them (RecordRequests). A redirect stays one
// request, at its last address.
type Request struct {
	ID     string `json:"id"`
	Method string `json:"method"`
	Status int    `json:"status"` // 0 until the response comes
	Type   string `json:"type"`   // Document, XHR, Fetch, Script, Image...
	Size   int64  `json:"size"`   // bytes received
	Error  string `json:"error"`  // why it failed (net::ERR_...), or "canceled"
	URL    string `json:"url"`
}

// keptRequests is how many of a tab's latest requests it keeps.
const keptRequests = 500

// RecordRequests makes the tabs the connection attaches from now on record their network requests
// (Network.enable): Requests lists them, Body reads a response. Chrome keeps responses up to 16 MB a
// tab, 4 MB each.
func (b *Browser) RecordRequests() { b.recording.Store(true) }

// record keeps what a network event says about its request.
func (t *Tab) record(method string, params jsonv2.Value) {
	var event struct {
		RequestID string `json:"requestId"`
		Type      string `json:"type"`
		Request   struct {
			Method string `json:"method"`
			URL    string `json:"url"`
		} `json:"request"`
		Response struct {
			Status int `json:"status"`
		} `json:"response"`
		EncodedDataLength float64 `json:"encodedDataLength"`
		ErrorText         string  `json:"errorText"`
		Canceled          bool    `json:"canceled"`
	}
	if jsonv2.Unmarshal(params, &event, chromedp.DefaultUnmarshalOptions) != nil {
		return
	}

	t.mutex.Lock()
	defer t.mutex.Unlock()

	if method == "Network.requestWillBeSent" && t.request(event.RequestID) == nil {
		t.requests = append(t.requests, Request{ID: event.RequestID})
		if len(t.requests) > keptRequests {
			t.requests = t.requests[len(t.requests)-keptRequests:]
		}
	}

	request := t.request(event.RequestID)
	if request == nil {
		return // older than the requests kept
	}

	switch method {
	case "Network.requestWillBeSent": // also a redirect: the request goes on at a new address
		request.Method, request.URL, request.Type, request.Status = event.Request.Method, event.Request.URL, event.Type, 0
	case "Network.responseReceived":
		request.Status = event.Response.Status
		if request.Status >= 400 && !favicon(request.URL) {
			t.failed++
		}
	case "Network.loadingFinished":
		request.Size = int64(event.EncodedDataLength)
	case "Network.loadingFailed":
		request.Error = event.ErrorText
		if event.Canceled {
			request.Error = "canceled"
		} else if request.Status < 400 && !favicon(request.URL) { // an error status was counted already
			t.failed++
		}
	}
}

// favicon reports the site icon a visible Chrome asks every site for: a site without one is not broken.
func favicon(address string) bool {
	parsed, err := url.Parse(address)
	return err == nil && parsed.Path == "/favicon.ico"
}

// request is the kept request with the id, the latest first (t.mutex held); nil when none is kept.
func (t *Tab) request(id string) *Request {
	for i := len(t.requests) - 1; i >= 0; i-- {
		if t.requests[i].ID == id {
			return &t.requests[i]
		}
	}

	return nil
}

// Requests are the tab's latest requests, oldest first.
func (t *Tab) Requests() []Request {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	return append([]Request(nil), t.requests...)
}

// Failed counts the tab's requests that failed since the last call: an error status (400 and above),
// or no response, though not one the page canceled, nor a missing /favicon.ico.
func (t *Tab) Failed() int {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	failed := t.failed
	t.failed = 0

	return failed
}

// Body is the response body of request id, while Chrome keeps it.
func (t *Tab) Body(ctx context.Context, id string) ([]byte, error) {
	var body struct {
		Body          string `json:"body"`
		Base64Encoded bool   `json:"base64Encoded"`
	}
	if err := t.Call(ctx, "Network.getResponseBody", map[string]any{"requestId": id}, &body); err != nil {
		return nil, fmt.Errorf("the body of request %s is not kept (still loading, failed, or dropped): %w", id, err)
	}

	if body.Base64Encoded {
		return base64.StdEncoding.DecodeString(body.Body)
	}

	return []byte(body.Body), nil
}
