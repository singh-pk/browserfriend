package cdp

import (
	"context"
	"net"
	"net/url"
	"strings"
	"sync"

	"github.com/chromedp/cdproto/target"
)

// Tabs records the tabs a process opened and has not closed, so CloseOpened can close them when the
// process ends.
//
// Each tab is recorded with the browser it was opened in (the connection's debugging address), and a
// connection sees only its own browser's tabs: CloseOpened never takes, closes or forgets another
// browser's. A tab recorded on a browser at the same address with an older debugging id (one that has
// since quit or restarted) is gone and is forgotten.
//
// The process owns one and hands it to every connection (Connect), so tabs opened on one connection
// are closed through another. The zero Tabs is an empty registry.
type Tabs struct {
	// Rewrite, when set, changes each address Tab.Open loads, such as to send a test's traffic to a
	// local stand-in for the web. Set it before the first connection; it is only read after.
	Rewrite func(address string) string

	mutex sync.Mutex
	owner map[target.ID]string // every recorded tab: the browser it was opened in (browserKey of its address)
}

// browserKey is how a browser is recorded: its debugging websocket address with the loopback host
// spelled one way (localhost, 127.0.0.1 and [::1] are the same machine) and no scheme, so one browser
// reached under two spellings is one browser.
func browserKey(address string) string {
	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" {
		return address
	}

	host := strings.ToLower(parsed.Hostname())
	if ip := net.ParseIP(host); host == "localhost" || ip != nil && ip.IsLoopback() {
		host = "loopback"
	}

	return net.JoinHostPort(host, parsed.Port()) + parsed.EscapedPath()
}

// hostOf is the host:port part of a browser key ("" when it has none).
func hostOf(key string) string {
	if strings.Contains(key, "://") {
		return ""
	}

	host, _, _ := strings.Cut(key, "/")

	return host
}

// mine reports whether tab id belongs to the browser recorded as key. A tab of a browser that was at the same
// address under another debugging id is gone: it is forgotten (o.mutex held).
func (o *Tabs) mine(id target.ID, key string) bool {
	recorded := o.owner[id]
	if recorded == key {
		return true
	}

	if host := hostOf(recorded); host != "" && host == hostOf(key) {
		delete(o.owner, id)
	}

	return false
}

// owns reports whether tab id is one the registry holds for the browser at address.
func (o *Tabs) owns(address string, id target.ID) bool {
	o.mutex.Lock()
	defer o.mutex.Unlock()

	return o.mine(id, browserKey(address))
}

func (o *Tabs) add(address string, id target.ID) {
	o.mutex.Lock()
	defer o.mutex.Unlock()

	if o.owner == nil {
		o.owner = map[target.ID]string{}
	}

	o.owner[id] = browserKey(address)
}

// drop forgets the tab: closed.
func (o *Tabs) drop(id target.ID) {
	o.mutex.Lock()
	defer o.mutex.Unlock()

	delete(o.owner, id)
}

// take removes and returns the tabs of the browser at address.
func (o *Tabs) take(address string) []target.ID {
	o.mutex.Lock()
	defer o.mutex.Unlock()

	var out []target.ID

	key := browserKey(address)
	for id := range o.owner {
		if o.mine(id, key) {
			out = append(out, id)
			delete(o.owner, id)
		}
	}

	return out
}

// CloseOpened closes every tab the connection's registry holds for its browser, as the process ends,
// and returns them.
func CloseOpened(ctx context.Context, browser *Browser) []target.ID {
	opened := browser.opened.take(browser.address)
	for _, id := range opened {
		browser.Call(ctx, "Target.closeTarget", map[string]any{"targetId": id}, nil)
	}

	return opened
}
