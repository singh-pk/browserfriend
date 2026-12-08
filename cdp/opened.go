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
// process ends, and which of them are shown: foreground tabs and windows it works in (background tabs
// only read and print), so NewPage keeps a new tab from covering one of them.
//
// It also carries where pages come from: every navigation on a connection made with it goes through
// its rewrite, so no page skips it.
//
// Each tab is recorded with the browser it was opened in (the connection's debugging address), and a
// connection sees only its own browser's tabs: CloseOpened and NewPage's check for shown tabs never
// take, close or forget another browser's. A tab recorded on a browser at the same address with an
// older debugging id (one that has since quit or restarted) is gone and is forgotten.
//
// The process owns one and hands it to every connection (Connect), so tabs opened on one connection
// are closed through another. The zero Tabs is an empty registry that loads every URL as it is.
type Tabs struct {
	rewrite func(url string) string // nil: URLs load as they are
	mutex   sync.Mutex
	shown   map[target.ID]bool
	owner   map[target.ID]string // every recorded tab: the browser it was opened in (browserKey of its address)
}

// NewTabs returns an empty registry whose connections load each page at rewrite(url).
func NewTabs(rewrite func(url string) string) *Tabs { return &Tabs{rewrite: rewrite} }

// url is where pageURL loads through o's rewrite.
func (o *Tabs) url(pageURL string) string {
	if o.rewrite == nil {
		return pageURL
	}

	return o.rewrite(pageURL)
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
		delete(o.shown, id)
		delete(o.owner, id)
	}

	return false
}

func (o *Tabs) add(address string, id target.ID, show bool) {
	o.mutex.Lock()
	defer o.mutex.Unlock()

	if o.owner == nil {
		o.shown, o.owner = map[target.ID]bool{}, map[target.ID]string{}
	}

	o.owner[id] = browserKey(address)
	if show {
		o.shown[id] = true
	}
}

// drop forgets the tab: closed.
func (o *Tabs) drop(id target.ID) {
	o.mutex.Lock()
	defer o.mutex.Unlock()

	delete(o.shown, id)
	delete(o.owner, id)
}

// busy reports whether a shown tab of the browser at address is still alive, forgetting its shown tabs that
// are not (closed by the person). Other browsers' tabs are left alone.
func (o *Tabs) busy(address string, alive map[target.ID]bool) bool {
	o.mutex.Lock()
	defer o.mutex.Unlock()

	busy, key := false, browserKey(address)
	for id := range o.shown {
		if !o.mine(id, key) {
			continue
		}

		if alive[id] {
			busy = true
		} else {
			delete(o.shown, id)
		}
	}

	return busy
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
			delete(o.shown, id)
			delete(o.owner, id)
		}
	}

	return out
}

// CloseOpened closes every tab the connection's registry holds for its browser, as the process ends.
func CloseOpened(ctx context.Context, browser *Browser) []target.ID {
	var closed []target.ID

	for _, id := range browser.opened.take(browser.address) {
		if browser.Call(ctx, "Target.closeTarget", map[string]any{"targetId": id}, nil) == nil {
			closed = append(closed, id)
		}
	}

	return closed
}
