package cdp

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// sites is a local server for every *.test host, which records each request as host method path.
type sites struct {
	*httptest.Server
	port  string
	mutex sync.Mutex
	seen  []string
}

func newSites(t *testing.T, pages map[string]string) *sites {
	t.Helper()

	server := &sites{}
	server.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.Host)

		server.mutex.Lock()
		server.seen = append(server.seen, host+" "+r.Method+" "+r.URL.Path)
		server.mutex.Unlock()

		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, strings.ReplaceAll(pages[host+r.URL.Path], "PORT", server.port))
	}))
	t.Cleanup(server.Close)

	_, server.port, _ = net.SplitHostPort(server.Listener.Addr().String())

	return server
}

func (s *sites) saw(request string) bool {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	for _, seen := range s.seen {
		if seen == request {
			return true
		}
	}

	return false
}

// TestInterception: in a real Chrome, a page from a site the decision refuses does not load, and a
// change sent to a guarded site is stopped, from the page and from a frame of that site in a process of
// its own, while reading from the site goes on. Decide sees the frame's request as the tab's.
func TestInterception(t *testing.T) {
	t.Parallel()

	server := newSites(t, map[string]string{
		"shop.test/": `<p>shop</p><iframe src="http://bank.test:PORT/pay"></iframe>
			<script>fetch("http://bank.test:PORT/from-page", {method: "POST", mode: "no-cors", body: "x"}).catch(() => {})</script>`,
		"bank.test/pay": `<p>pay</p><script>fetch("/from-frame", {method: "POST", body: "x"}).catch(() => {})</script>`,
	})

	browser := headlessWith(t, "--host-resolver-rules=MAP *.test 127.0.0.1", "--site-per-process")

	var (
		mutex   sync.Mutex
		decided []string
		tabs    = map[*Tab]bool{}
	)

	browser.Intercept(&Interception{Pages: true, Sites: []string{"bank.test"}, Decide: func(tab *Tab, request Paused) bool {
		mutex.Lock()
		defer mutex.Unlock()

		decided = append(decided, fmt.Sprintf("%s %s page=%v", request.Host(), request.Method, request.Page))
		tabs[tab] = true

		if request.Page {
			return request.Host() == "shop.test"
		}

		return request.Reading()
	}})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	tab, err := browser.NewTab(ctx, false)
	if err != nil {
		t.Fatal(err)
	}

	defer tab.Close(ctx)

	// The page refused answers No Content, which the browser reports as aborted: the tab stays where it was.
	if err := tab.Open(ctx, "http://evil.test:"+server.port+"/"); err == nil || !strings.Contains(err.Error(), "ERR_ABORTED") {
		t.Errorf("a page from a refused site: %v, want it aborted", err)
	}

	var address string
	if err := tab.Eval(ctx, "location.href", &address); err != nil || address != "about:blank" {
		t.Errorf("after a page from a refused site the tab is at %q (%v), want it left at about:blank", address, err)
	}

	if err := tab.Open(ctx, "http://shop.test:"+server.port+"/"); err != nil {
		t.Fatal(err)
	}

	// The frame loads and sends its change after the page is ready.
	deadline := time.Now().Add(5 * time.Second)
	for !server.saw("bank.test GET /pay") && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}

	time.Sleep(500 * time.Millisecond)

	for _, request := range []string{"shop.test GET /", "bank.test GET /pay"} {
		if !server.saw(request) {
			t.Errorf("%s did not reach the server: reading goes on", request)
		}
	}

	for _, request := range []string{"evil.test GET /", "bank.test POST /from-page", "bank.test POST /from-frame"} {
		if server.saw(request) {
			t.Errorf("%s reached the server, want it stopped", request)
		}
	}

	mutex.Lock()
	defer mutex.Unlock()

	if !strings.Contains(strings.Join(decided, "\n"), "bank.test POST page=false") || len(tabs) != 1 || !tabs[tab] {
		t.Errorf("decided %q for %d tabs, want the changes decided for the tab", decided, len(tabs))
	}
}
