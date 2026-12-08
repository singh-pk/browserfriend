package browserfriend

import "testing"

// With features.network on: a page's failed request is noted on the next result and listed by
// requests(), and the program reads a fetched JSON body, parsed.
func TestNetworkInChrome(t *testing.T) {
	t.Parallel()

	session, site := start(t, "network")
	opened := session.code(`bf.open({url: "`+site+`/fetches"}); bf.wait({text: "fetched"}); return bf.requests().filter(r => r.status >= 400)`, false)
	has(t, "failed requests", opened, "404", "/missing.png", "requests failed: 1")

	has(t, "body", session.code(`const api = bf.requests().find(r => r.url.endsWith("/api")); return bf.body({id: api.id}).items.length`, false), "3")
	has(t, "a body that is not kept", session.function("body", map[string]any{"id": "no-such-request"}, true), "is not kept")
}
