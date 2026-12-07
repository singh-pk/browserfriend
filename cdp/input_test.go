package cdp

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/url"
	goruntime "runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/singh-pk/browserfriend/humanize"
)

func TestType(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	_, tab := newTab(t, f)
	if err := tab.Type(ctxT(t), "aB!é\n"); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range f.inputs() {
		p := m.Params
		if m.Method == "Input.insertText" {
			got = append(got, "text:"+p["text"].(string))
			continue
		}
		got = append(got, fmt.Sprintf("%s %v %v %v mod%v %q", p["type"], p["key"], p["code"], p["windowsVirtualKeyCode"], p["modifiers"], p["text"]))
	}
	want := []string{
		`keyDown a KeyA 65 mod0 "a"`, `keyUp a KeyA 65 mod0 %!q(<nil>)`,
		`keyDown B KeyB 66 mod8 "B"`, `keyUp B KeyB 66 mod8 %!q(<nil>)`,
		`keyDown ! Digit1 49 mod8 "!"`, `keyUp ! Digit1 49 mod8 %!q(<nil>)`,
		`text:é`,
		`keyDown Enter Enter 13 mod8 "\r"`, `keyUp Enter Enter 13 mod8 %!q(<nil>)`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("key events:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Whatever the timing, the keys sent spell exactly the text, with no correction.
func TestTypeExactText(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	_, tab := newTab(t, f)
	want := "Hello, I am Asha. I've led 12 teams (payments & search) — \"ok\" 100%? Yes!\nThanks."
	for range 2 { // a second field in the same session
		if err := tab.Type(ctxT(t), want); err != nil {
			t.Fatal(err)
		}
	}
	var b strings.Builder
	for _, m := range f.inputs() {
		switch {
		case m.Method == "Input.insertText":
			b.WriteString(m.Params["text"].(string))
		case m.Params["type"] == "keyDown":
			b.WriteString(strings.ReplaceAll(m.Params["text"].(string), "\r", "\n"))
		}
	}
	if b.String() != want+want {
		t.Errorf("typed %q, want %q twice", b.String(), want)
	}
}

// A tab keeps one typing session until the typing style changes.
func TestTypist(t *testing.T) {
	t.Parallel()
	_, tab := newTab(t, newFake(t, nil))
	first := tab.typist()
	if tab.typist() != first {
		t.Error("a new typing session for the same style")
	}
	slow := humanize.Default
	slow.WPM = [2]float64{10, 12}
	tab.b.SetTiming(Timing{Typing: slow})
	if ty := tab.typist(); ty == first || ty.Style() != slow {
		t.Error("the typing session kept its style after the timing changed")
	}
}

func TestKeyDefs(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		r     rune
		key   string
		code  string
		vk    int
		shift bool
	}{
		{'z', "z", "KeyZ", 90, false},
		{'Q', "Q", "KeyQ", 81, true},
		{'7', "7", "Digit7", 55, false},
		{' ', " ", "Space", 32, false},
		{'?', "?", "Slash", 191, true},
		{'@', "@", "Digit2", 50, true},
	} {
		d, ok := defOf(c.r)
		if !ok || d.key != c.key || d.code != c.code || d.vk != c.vk || d.shift != c.shift {
			t.Errorf("defOf(%q) = %+v %v", c.r, d, ok)
		}
	}
	for _, r := range []rune{'é', '₹', '😀', '\t'} {
		if _, ok := defOf(r); ok {
			t.Errorf("defOf(%q) has a US key", r)
		}
	}
}

func TestPressAndSelectAll(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	_, tab := newTab(t, f)
	for _, k := range []string{"Enter", "Space", "Tab"} {
		if err := tab.Press(ctxT(t), k); err != nil {
			t.Fatal(err)
		}
	}
	if err := tab.SelectAll(ctxT(t)); err != nil {
		t.Fatal(err)
	}
	in := f.inputs()
	if len(in) != 8 {
		t.Fatalf("%d input events", len(in))
	}
	if in[0].Params["text"] != "\r" || in[2].Params["text"] != " " || in[4].Params["text"] != nil || in[4].Params["key"] != "Tab" {
		t.Errorf("press texts: %v %v %v", in[0].Params, in[2].Params, in[4].Params)
	}
	mod := 2.0
	if goruntime.GOOS == "darwin" {
		mod = 4
	}
	sa := in[6].Params
	if sa["type"] != "rawKeyDown" || sa["modifiers"] != mod || fmt.Sprint(sa["commands"]) != "[selectAll]" || in[7].Params["type"] != "keyUp" {
		t.Errorf("select all %v / %v", sa, in[7].Params)
	}
}

func TestClickAndWheel(t *testing.T) {
	t.Parallel()
	f := newFake(t, nil)
	_, tab := newTab(t, f)
	if err := tab.Click(ctxT(t), 500, 300); err != nil {
		t.Fatal(err)
	}
	in := f.inputs()
	n := len(in)
	if n < 7 {
		t.Fatalf("only %d mouse events", n)
	}
	for _, m := range in[:n-2] {
		if m.Params["type"] != "mouseMoved" || m.SessionID != "S1" {
			t.Fatalf("path event %+v", m)
		}
	}
	last := in[n-3].Params
	if last["x"] != 500.0 || last["y"] != 300.0 {
		t.Errorf("path ends at %v,%v", last["x"], last["y"])
	}
	press, release := in[n-2].Params, in[n-1].Params
	if press["type"] != "mousePressed" || press["button"] != "left" || press["clickCount"] != 1.0 || press["x"] != 500.0 ||
		release["type"] != "mouseReleased" || release["buttons"] != 0.0 {
		t.Errorf("press %v release %v", press, release)
	}
	if x, y := tab.Pointer(); x != 500 || y != 300 {
		t.Errorf("pointer %v,%v", x, y)
	}

	before := len(f.inputs())
	if err := tab.Wheel(ctxT(t), -360); err != nil {
		t.Fatal(err)
	}
	wheel := f.inputs()[before:]
	sum := 0.0
	for _, m := range wheel {
		if m.Params["type"] != "mouseWheel" || m.Params["x"] != 500.0 {
			t.Errorf("wheel event %v", m.Params)
		}
		sum += m.Params["deltaY"].(float64)
	}
	if len(wheel) != 3 || math.Abs(sum+360) > 360*0.15+1e-9 {
		t.Errorf("%d wheel steps summing to %v, want 3 near -360", len(wheel), sum)
	}
}

func TestInputErrorsStopEarly(t *testing.T) {
	t.Parallel()
	f := newFake(t, func(m fakeMsg) (reply, bool) {
		return reply{err: "Target crashed"}, strings.HasPrefix(m.Method, "Input.")
	})
	_, tab := newTab(t, f)
	ctx := ctxT(t)
	for name, fn := range map[string]func() error{
		"click":  func() error { return tab.Click(ctx, 10, 10) },
		"type":   func() error { return tab.Type(ctx, "ab") },
		"insert": func() error { return tab.Type(ctx, "é") },
		"enter":  func() error { return tab.Type(ctx, "\n") },
		"press":  func() error { return tab.Press(ctx, "Tab") },
		"select": func() error { return tab.SelectAll(ctx) },
		"wheel":  func() error { return tab.Wheel(ctx, 100) },
	} {
		before := len(f.inputs())
		if err := fn(); err == nil || !strings.Contains(err.Error(), "Target crashed") {
			t.Errorf("%s: %v", name, err)
		}
		if n := len(f.inputs()) - before; n != 1 {
			t.Errorf("%s: %d events sent, want only the one that failed", name, n)
		}
	}
}

// A later key or button event fails on its own too: the first is answered, the second refused.
func TestInputSecondEventFails(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		refused string // the type of event refused
		fn      func(context.Context, *Tab) error
	}{
		"key up":      {"keyUp", func(ctx context.Context, tab *Tab) error { return tab.Press(ctx, "Tab") }},
		"select up":   {"keyUp", func(ctx context.Context, tab *Tab) error { return tab.SelectAll(ctx) }},
		"click press": {"mousePressed", func(ctx context.Context, tab *Tab) error { return tab.Click(ctx, 10, 10) }},
	} {
		f := newFake(t, func(m fakeMsg) (reply, bool) { return reply{err: "Target crashed"}, m.Params["type"] == c.refused })
		_, tab := newTab(t, f)
		if err := c.fn(ctxT(t), tab); err == nil || !strings.Contains(err.Error(), "Target crashed") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Every pause in an action ends with its context: the action stops there and sends nothing more.
func TestInputStopsWhenContextEnds(t *testing.T) {
	t.Parallel()
	long := humanize.Range{60_000, 60_000}
	for _, c := range []struct {
		name   string
		timing func(*Timing)
		fn     func(context.Context, *Tab) error
		sent   int // input events sent before the pause, -1 for any
	}{
		{"move step", func(tm *Timing) { tm.MoveStep = long }, func(ctx context.Context, tab *Tab) error { return tab.Click(ctx, 200, 200) }, 1},
		{"hover", func(tm *Timing) { tm.Hover = long }, func(ctx context.Context, tab *Tab) error { return tab.Click(ctx, 200, 200) }, 5},
		{"click hold", func(tm *Timing) { tm.ClickHold = long }, func(ctx context.Context, tab *Tab) error { return tab.Click(ctx, 200, 200) }, 6},
		{"wheel step", func(tm *Timing) { tm.WheelStep = long }, func(ctx context.Context, tab *Tab) error { return tab.Wheel(ctx, 100) }, 1},
		{"key pause", func(tm *Timing) { tm.KeyPause = long }, func(ctx context.Context, tab *Tab) error { return tab.Press(ctx, "Tab") }, 0},
		{"key hold", func(tm *Timing) { tm.KeyHold = long }, func(ctx context.Context, tab *Tab) error { return tab.Press(ctx, "Tab") }, 1},
		{"typing", func(tm *Timing) { tm.Typing = humanize.Default }, func(ctx context.Context, tab *Tab) error {
			return tab.Type(ctx, strings.Repeat("slow and steady ", 50))
		}, -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFake(t, nil)
			b, tab := newTab(t, f)
			tm := Timing{Pace: 1, InputAckMs: 8000}
			c.timing(&tm)
			b.SetTiming(tm)
			ctx, cancel := context.WithCancel(context.Background())
			time.AfterFunc(100*time.Millisecond, cancel)
			if err := c.fn(ctx, tab); !errors.Is(err, context.Canceled) {
				t.Errorf("err %v, want canceled", err)
			}
			if n := len(f.inputs()); c.sent >= 0 && n != c.sent {
				t.Errorf("%d events sent, want %d", n, c.sent)
			}
		})
	}
}

// Chrome holds input for a tab it treats as hidden. A minimised window is restored in place and the
// event sent once more; a tab behind another tab of its window is reported (ErrHidden) rather than
// brought forward, as is one that still takes nothing after the restore (ErrInputStuck).
func TestInputToATabThatTakesNone(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, state, visibility string
		answersAfterRestore     bool
		want                    error
		sent                    int
	}{
		{"minimised, then restored", "minimized", "visible", true, nil, 2},
		{"minimised and stuck", "minimized", "visible", false, ErrInputStuck, 2},
		{"hidden behind another tab", "normal", "hidden", false, ErrHidden, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var restored atomic.Bool
			f := newFake(t, func(m fakeMsg) (reply, bool) {
				switch m.Method {
				case "Input.dispatchKeyEvent":
					if c.answersAfterRestore && restored.Load() {
						return reply{}, true
					}
					return reply{drop: true}, true
				case "Browser.getWindowForTarget":
					return reply{result: map[string]any{"windowId": 5, "bounds": map[string]any{"windowState": c.state}}}, true
				case "Browser.setWindowBounds":
					restored.Store(true)
				case "Runtime.evaluate":
					return evaluated(c.visibility), true
				}
				return reply{}, false
			})
			b, tab := newTab(t, f)
			b.SetTiming(Timing{InputAckMs: 100})
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			err := tab.SelectAll(ctx)
			if c.want == nil && err != nil || c.want != nil && !errors.Is(err, c.want) {
				t.Fatalf("err %v, want %v", err, c.want)
			}
			if len(f.calls("Page.bringToFront")) != 0 {
				t.Error("brought the tab forward")
			}
			if n := len(f.calls("Input.dispatchKeyEvent")); c.want != nil && n != c.sent || c.want == nil && n != c.sent+1 {
				t.Errorf("%d key events: %v", n, f.methods())
			}
		})
	}
}

// Against a real Chrome: keys and clicks arrive as trusted events and type exactly the text.
func TestTypeAndClick(t *testing.T) {
	t.Parallel()
	b, tab, ctx := chromeTab(t)
	b.SetTiming(fast)
	page := `<title>f</title><input id=a style="position:absolute;left:20px;top:20px;width:300px;height:30px">
<button id=b style="position:absolute;left:20px;top:80px;width:100px;height:30px" onclick="this.textContent='clicked:'+event.isTrusted">go</button>
<script>document.getElementById('a').addEventListener('keydown', e => { if (e.isTrusted) document.title = 'trusted' })</script>`
	if err := tab.Navigate(ctx, "data:text/html,"+url.PathEscape(page)); err != nil {
		t.Fatal(err)
	}
	if err := tab.Click(ctx, 100, 35); err != nil {
		t.Fatal(err)
	}
	want := `Hi, I'm Ana (é ₹) — "ok" 100%`
	if err := tab.Type(ctx, want); err != nil {
		t.Fatal(err)
	}
	var got []string
	if err := tab.Eval(ctx, `[document.getElementById('a').value, document.title]`, &got); err != nil {
		t.Fatal(err)
	}
	if got[0] != want || got[1] != "trusted" {
		t.Fatalf("typed %q (title %q), want %q", got[0], got[1], want)
	}
	if err := tab.SelectAll(ctx); err != nil {
		t.Fatal(err)
	}
	if err := tab.Press(ctx, "Backspace"); err != nil {
		t.Fatal(err)
	}
	if err := tab.Click(ctx, 60, 95); err != nil {
		t.Fatal(err)
	}
	if err := tab.Eval(ctx, `[document.getElementById('a').value, document.getElementById('b').textContent]`, &got); err != nil {
		t.Fatal(err)
	}
	if got[0] != "" || got[1] != "clicked:true" {
		t.Fatalf("after clear and click: %q", got)
	}
}
