package browserfriend

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/singh-pk/browserfriend/browser"
	"github.com/singh-pk/browserfriend/browser/browsertest"
	"github.com/singh-pk/browserfriend/mcptool"
)

// guarded is a session on a headless Chrome that sends every *.test site to a local server, with
// sites.allow shop.test and bank.test and sites.confirm bank.test, and a client that answers the
// person's questions with answer ("" for a client that cannot ask).
type guarded struct {
	*session
	port   string
	mutex  sync.Mutex
	seen   []string // host method path of each request the server got
	forms  []string // the form each request sent, encoded
	asked  []string // the questions the person was asked
	answer string
}

func startGuarded(t *testing.T, answer, ask string) *guarded {
	t.Helper()

	return startOn(t, answer, map[string]any{"sites": map[string]any{"allow": []string{"shop.test", "bank.test"}, "confirm": []string{"bank.test"}, "ask": ask}}, map[string]string{
		"shop.test/": `<!doctype html><title>Shop</title><form method=post action="http://bank.test:PORT/pay"><button>Pay</button></form>
			<button onclick="window.open('http://evil.test:PORT/', '_blank', 'popup')">Pop up</button><p><a href="http://evil.test:PORT/away">Away</a></p>`,
		"bank.test/pay": `<!doctype html><title>Bank</title><p>Paid</p>`,
	})
}

// startOn starts a session on a headless Chrome that sends every *.test site to a local server, which
// serves pages by host and path (PORT in them is its port; any other page is a blank "Elsewhere"), with
// the settings in extra over the test's own, and a client that answers the person's
// questions with answer ("" for a client that cannot ask).
func startOn(t *testing.T, answer string, extra map[string]any, pages map[string]string) *guarded {
	t.Helper()
	browsertest.Require(t)

	test := &guarded{answer: answer}

	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.Host)
		r.ParseForm()

		test.mutex.Lock()
		test.seen = append(test.seen, host+" "+r.Method+" "+r.URL.Path)
		test.forms = append(test.forms, r.PostForm.Encode())
		test.mutex.Unlock()

		page, ok := pages[host+r.URL.Path]
		if !ok {
			page = `<!doctype html><title>Elsewhere</title>`
		}

		fmt.Fprint(w, strings.ReplaceAll(page, "PORT", test.port))
	}))
	t.Cleanup(site.Close)

	_, test.port, _ = net.SplitHostPort(site.Listener.Addr().String())

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()

	home := t.TempDir()
	fields := map[string]any{
		"browser": map[string]any{"port": port, "executable": browsertest.FakeBrowser(t, "--host-resolver-rules=MAP *.test 127.0.0.1")},
		"timing":  map[string]any{"pace": 0},
	}
	maps.Copy(fields, extra)

	settings, _ := json.Marshal(fields)

	if err := os.WriteFile(filepath.Join(home, "settings.json"), settings, 0o600); err != nil {
		t.Fatal(err)
	}

	server := newServer(t, home)

	mcpServer := mcp.NewServer(&mcp.Implementation{Name: "browserfriend"}, nil)
	tool := mcptool.New(server.Config("bf"))
	server.AddTo(tool)
	tool.Register(mcpServer)

	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	if _, err := mcpServer.Connect(t.Context(), serverTransport, nil); err != nil {
		t.Fatal(err)
	}

	options := &mcp.ClientOptions{}
	if answer != "" {
		options.ElicitationHandler = func(_ context.Context, request *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
			test.mutex.Lock()
			defer test.mutex.Unlock()

			test.asked = append(test.asked, request.Params.Message)

			return &mcp.ElicitResult{Action: test.answer}, nil
		}
	}

	client, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, options).Connect(t.Context(), clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		client.Close()
		server.Close()

		if err := browser.Close(server.browserConfig()); err != nil {
			t.Error(err)
		}
	})

	test.session = &session{t, client, server}

	return test
}

func (g *guarded) saw(request string) bool {
	g.mutex.Lock()
	defer g.mutex.Unlock()

	return slices.Contains(g.seen, request)
}

func (g *guarded) questions() int {
	g.mutex.Lock()
	defer g.mutex.Unlock()

	return len(g.asked)
}

// pay opens the shop and clicks Pay, which posts a form to bank.test, and returns the click's result.
func (g *guarded) pay() string {
	g.t.Helper()

	return g.code(`bf.open({url: "http://shop.test:`+g.port+`/"}); const pay = bf.find({text: "Pay"}).matches[0].match(/\((e[\d.e]+)\)/)[1]; return bf.click({ref: pay})`, false)
}

// TestSitesAllow: the agent cannot open a page from a site sites.allow leaves out, nor follow a link to
// one, which the server never sees; a window a page opens on one is closed once the action ends.
func TestSitesAllow(t *testing.T) {
	test := startGuarded(t, "accept", "session")

	has(t, "open elsewhere", test.code(`return bf.open({url: "http://evil.test:`+test.port+`/"})`, true), "sites.allow")

	clicked := test.code(`bf.open({url: "http://shop.test:`+test.port+`/"}); const button = bf.find({text: "Pop up"}).matches[0].match(/\((e[\d.e]+)\)/)[1]; return bf.click({ref: button})`, false)
	has(t, "pop-up elsewhere", clicked, "opened a window", "closed t2", "does not allow")

	if tabs := test.code(`return bf.tabs()`, false); strings.Contains(tabs, "evil.test") {
		t.Errorf("the window on a site not allowed is still open:\n%s", tabs)
	}

	clicked = test.code(`const away = bf.find({text: "Away"}).matches[0].match(/\((e[\d.e]+)\)/)[1]; return bf.click({ref: away})`, false)
	has(t, "link elsewhere", clicked, `"title":"Shop"`, "did not load http://evil.test:"+test.port+"/away", "sites.allow")

	if test.saw("evil.test GET /away") || test.questions() != 0 {
		t.Errorf("the link elsewhere reached the server (%v) or asked the person (%d), want neither", test.saw("evil.test GET /away"), test.questions())
	}
}

// TestSitesConfirm: a change sent to a site in sites.confirm is stopped until the person says yes, asked
// once per site and session, in the AI app; a no stops it for the session; a client that cannot ask
// gets it stopped and the agent told why.
func TestSitesConfirm(t *testing.T) {
	t.Run("yes", func(t *testing.T) {
		test := startGuarded(t, "accept", "session")

		has(t, "first pay", test.pay(), `"title":"Shop"`, "stopped a change sent to bank.test", "allowed changes on bank.test")

		if test.saw("bank.test POST /pay") || test.questions() != 1 {
			t.Fatalf("before the yes: posted %v, asked %d times, want stopped and asked once", test.saw("bank.test POST /pay"), test.questions())
		}

		has(t, "second pay", test.pay(), `"title":"Bank"`)

		if !test.saw("bank.test POST /pay") || test.questions() != 1 {
			t.Errorf("after the yes: posted %v, asked %d times, want sent and asked once", test.saw("bank.test POST /pay"), test.questions())
		}
	})

	t.Run("no", func(t *testing.T) {
		test := startGuarded(t, "decline", "session")

		has(t, "first pay", test.pay(), "said no to changes on bank.test")
		has(t, "second pay", test.pay(), "the person said no to changes there")

		if test.saw("bank.test POST /pay") || test.questions() != 1 {
			t.Errorf("posted %v, asked %d times, want stopped and asked once", test.saw("bank.test POST /pay"), test.questions())
		}
	})

	t.Run("cannot ask", func(t *testing.T) {
		test := startGuarded(t, "", "session")

		has(t, "pay", test.pay(), "stopped a change sent to bank.test", "cannot ask the person", "sites.confirm in settings.json")

		if test.saw("bank.test POST /pay") {
			t.Error("the change went through with no one asked")
		}
	})
}
