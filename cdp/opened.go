package cdp

import (
	"context"
	"net"
	"net/url"
	"strings"
	"sync"

	"github.com/chromedp/cdproto/target"
)

// Tabs records the tabs a process opened and has neither closed nor handed to the person (Release),
// with how many of its sessions are attached to each. A tab with none is left open between calls (a
// page the agent opened for later, a form it finishes by hand) and is closed when the run ends; one still
// attached is in use (a harvest, a fill) and closes itself when that work ends. It also records which
// of them are shown: foreground tabs and windows the engine works in (background tabs only read and
// print), so NewPage keeps a new tab from covering one of them.
//
// It also carries where pages come from: every navigation on a connection made with it goes through
// its rewrite (a product passes its dev sandbox's devnet.Sandbox.URL), so no page the engine opens can
// skip the sandbox.
//
// Each tab is recorded with the browser it was opened in (the connection's debugging address), and a
// connection sees only its own browser's tabs: closing the ones left open (CloseLeftOpen,
// CloseOpened) or checking for shown tabs (NewPage) never takes, closes or forgets another browser's.
// So one registry may serve several browsers (sessions) without harm, though one per session is
// simplest. A tab recorded on a browser at the same address with an older debugging id (one that has
// since quit or restarted) is gone and is forgotten.
//
// The process that serves (or runs checks) owns one and hands it to every connection (Connect), so tabs
// opened on one connection are closed through another (browser.Finish). The zero Tabs is an empty
// registry that loads every URL as it is.
type Tabs struct {
	rewrite func(url string) string // nil: URLs load as they are
	mu      sync.Mutex
	m       map[target.ID]int
	shown   map[target.ID]bool
	owner   map[target.ID]string // the browser the tab was opened in (browserKey of its address)
}

// NewTabs returns an empty registry whose connections load each page at rewrite(url).
func NewTabs(rewrite func(url string) string) *Tabs { return &Tabs{rewrite: rewrite} }

// url is where u loads through o's rewrite.
func (o *Tabs) url(u string) string {
	if o.rewrite == nil {
		return u
	}
	return o.rewrite(u)
}

// browserKey is how a browser is recorded: its debugging websocket address with the loopback host
// spelled one way (localhost, 127.0.0.1 and [::1] are the same machine) and no scheme, so one browser
// reached under two spellings is one browser.
func browserKey(ws string) string {
	u, err := url.Parse(ws)
	if err != nil || u.Host == "" {
		return ws
	}
	host := strings.ToLower(u.Hostname())
	if ip := net.ParseIP(host); host == "localhost" || ip != nil && ip.IsLoopback() {
		host = "loopback"
	}
	return net.JoinHostPort(host, u.Port()) + u.EscapedPath()
}

// hostOf is the host:port part of a browser key ("" when it has none).
func hostOf(key string) string {
	if strings.Contains(key, "://") {
		return ""
	}
	h, _, _ := strings.Cut(key, "/")
	return h
}

// mine reports whether tab id belongs to the browser at ws. A tab of a browser that was at the same
// address under another debugging id is gone: it is forgotten (o.mu held).
func (o *Tabs) mine(id target.ID, key string) bool {
	own := o.owner[id]
	if own == key {
		return true
	}
	if h := hostOf(own); h != "" && h == hostOf(key) {
		delete(o.m, id)
		delete(o.shown, id)
		delete(o.owner, id)
	}
	return false
}

func (o *Tabs) add(ws string, id target.ID, show bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.m == nil {
		o.m, o.shown, o.owner = map[target.ID]int{}, map[target.ID]bool{}, map[target.ID]string{}
	}
	if _, ok := o.m[id]; !ok {
		o.m[id] = 0
	}
	o.owner[id] = browserKey(ws)
	if show {
		o.shown[id] = true
	}
}

// drop forgets the tab: closed, or handed to the person.
func (o *Tabs) drop(id target.ID) {
	o.mu.Lock()
	defer o.mu.Unlock()
	delete(o.m, id)
	delete(o.shown, id)
	delete(o.owner, id)
}

// attach counts a session on the tab and reports whether it was counted (the tab is one of ours).
func (o *Tabs) attach(id target.ID) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	n, ok := o.m[id]
	if ok {
		o.m[id] = n + 1
	}
	return ok
}

func (o *Tabs) detach(id target.ID) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if n, ok := o.m[id]; ok && n > 0 {
		o.m[id] = n - 1
	}
}

// busy reports whether a shown tab of the browser at ws is still alive, forgetting its shown tabs that
// are not (closed by the person). Other browsers' tabs are left alone.
func (o *Tabs) busy(ws string, alive map[target.ID]bool) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	busy, key := false, browserKey(ws)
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

// take removes and returns the tabs of the browser at ws to close: those no session is attached to, or
// all of them.
func (o *Tabs) take(ws string, all bool) []target.ID {
	o.mu.Lock()
	defer o.mu.Unlock()
	var out []target.ID
	key := browserKey(ws)
	for id, n := range o.m {
		if !o.mine(id, key) {
			continue
		}
		if all || n == 0 {
			out = append(out, id)
			delete(o.m, id)
			delete(o.shown, id)
			delete(o.owner, id)
		}
	}
	return out
}

// ShowPerson opens u in a new tab in front of its window for the person, without raising the window or
// taking focus. The tab is theirs, not recorded as one of the engine's; it loads through the sandbox
// like every page.
func (b *Browser) ShowPerson(ctx context.Context, u string) error {
	return b.Call(ctx, "Target.createTarget", map[string]any{"url": b.opened.url(u), "background": false, "focus": false}, nil)
}

// Adopt counts a tab the engine's own action opened (a popup window from a click) as one of its own,
// so it is closed with the rest when the work ends.
func (b *Browser) Adopt(id target.ID) { b.opened.add(b.ws, id, false) }

// Release hands a tab to the person while it stays open: a parked form that waits for them takes no
// input from the engine, so the next page may share its window, and the engine no longer closes it
// when its work ends (CloseLeftOpen, CloseOpened).
func (b *Browser) Release(id target.ID) { b.opened.drop(id) }

// CloseLeftOpen closes the tabs the connection's registry holds that were left open between calls, and
// returns the ones it closed. Tabs in use and tabs handed to the person stay.
func CloseLeftOpen(ctx context.Context, b *Browser) []target.ID {
	return closeTabs(ctx, b, b.opened.take(b.ws, false))
}

// CloseOpened closes every tab the connection's registry holds, in use or not, as the process ends.
// Tabs handed to the person stay.
func CloseOpened(ctx context.Context, b *Browser) []target.ID {
	return closeTabs(ctx, b, b.opened.take(b.ws, true))
}

func closeTabs(ctx context.Context, b *Browser, ids []target.ID) []target.ID {
	var closed []target.ID
	for _, id := range ids {
		if b.Call(ctx, "Target.closeTarget", map[string]any{"targetId": id}, nil) == nil {
			closed = append(closed, id)
		}
	}
	return closed
}
