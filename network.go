package browserfriend

import (
	"context"
	"encoding/json"

	"github.com/singh-pk/browserfriend/mcptool"
)

// networkFunctions are the functions that read a tab's network requests (features.network).
func (s *Session) networkFunctions() []Function {
	return []Function{
		function(false, mcptool.Func{
			Name: "requests", Summary: "the tab's network requests",
			Description: "The tab's latest network requests (up to 500), oldest first: [{id, method, status, type, size, error, url}]. " +
				"status is 0 until a response comes; error is net::ERR_... or canceled. Filter in the program, " +
				"e.g. .filter(r => r.status >= 400 || r.error).",
			Schema: objectSchema(nil, mcptool.Object{}),
		}, s.requests),

		function(false, mcptool.Func{
			Name: "body", Summary: "a response's body",
			Description: "The response body of a request from requests(), while Chrome keeps it: JSON comes back parsed, anything else as text.",
			Schema:      objectSchema([]string{"id"}, mcptool.Object{"id": stringSchema("A request's id from requests().")}),
		}, s.body),
	}
}

func (s *Session) requests(ctx context.Context, arguments args) (any, error) {
	tab, id, err := s.tab(ctx, arguments.Tab)
	if err != nil {
		return nil, err
	}

	listed, err := json.Marshal(tab.Requests()) // addresses and errors the page chose: page text
	if err != nil {
		return nil, err
	}

	return s.screen(id, json.RawMessage(listed))
}

func (s *Session) body(ctx context.Context, arguments args) (any, error) {
	tab, id, err := s.tab(ctx, arguments.Tab)
	if err != nil {
		return nil, err
	}

	body, err := tab.Body(ctx, arguments.ID)
	if err != nil {
		return nil, err
	}

	return s.screen(id, string(body))
}
