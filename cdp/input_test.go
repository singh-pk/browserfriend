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
	fake := newFake(t, nil)

	_, tab := newTab(t, fake)
	if err := tab.Type(testContext(t), "aB!é\n"); err != nil {
		t.Fatal(err)
	}

	var got []string

	for _, message := range fake.inputs() {
		params := message.Params
		if message.Method == "Input.insertText" {
			got = append(got, "text:"+params["text"].(string))
			continue
		}

		got = append(got, fmt.Sprintf("%s %v %v %v mod%v %q", params["type"], params["key"], params["code"], params["windowsVirtualKeyCode"], params["modifiers"], params["text"]))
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
	fake := newFake(t, nil)
	_, tab := newTab(t, fake)

	want := "Hello, I am Asha. I've led 12 teams (payments & search) — \"ok\" 100%? Yes!\nThanks."
	for range 2 { // a second field in the same session
		if err := tab.Type(testContext(t), want); err != nil {
			t.Fatal(err)
		}
	}

	var typed strings.Builder

	for _, message := range fake.inputs() {
		switch {
		case message.Method == "Input.insertText":
			typed.WriteString(message.Params["text"].(string))
		case message.Params["type"] == "keyDown":
			typed.WriteString(strings.ReplaceAll(message.Params["text"].(string), "\r", "\n"))
		}
	}

	if typed.String() != want+want {
		t.Errorf("typed %q, want %q twice", typed.String(), want)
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
	tab.browser.SetTiming(Timing{Typing: slow})

	if typist := tab.typist(); typist == first || typist.Style() != slow {
		t.Error("the typing session kept its style after the timing changed")
	}
}

func TestKeyDefs(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		char           rune
		key            string
		code           string
		virtualKeyCode int
		shift          bool
	}{
		{'z', "z", "KeyZ", 90, false},
		{'Q', "Q", "KeyQ", 81, true},
		{'7', "7", "Digit7", 55, false},
		{' ', " ", "Space", 32, false},
		{'?', "?", "Slash", 191, true},
		{'@', "@", "Digit2", 50, true},
	} {
		definition, ok := definitionOf(test.char)
		if !ok || definition.key != test.key || definition.code != test.code || definition.virtualKeyCode != test.virtualKeyCode || definition.shift != test.shift {
			t.Errorf("definitionOf(%q) = %+v %v", test.char, definition, ok)
		}
	}

	for _, char := range []rune{'é', '₹', '😀', '\t'} {
		if _, ok := definitionOf(char); ok {
			t.Errorf("definitionOf(%q) has a US key", char)
		}
	}
}

func TestPressAndSelectAll(t *testing.T) {
	t.Parallel()
	fake := newFake(t, nil)
	_, tab := newTab(t, fake)

	for _, name := range []string{"Enter", "Space", "Tab"} {
		if err := tab.Press(testContext(t), name); err != nil {
			t.Fatal(err)
		}
	}

	if err := tab.SelectAll(testContext(t)); err != nil {
		t.Fatal(err)
	}

	inputs := fake.inputs()
	if len(inputs) != 8 {
		t.Fatalf("%d input events", len(inputs))
	}

	if inputs[0].Params["text"] != "\r" || inputs[2].Params["text"] != " " || inputs[4].Params["text"] != nil || inputs[4].Params["key"] != "Tab" {
		t.Errorf("press texts: %v %v %v", inputs[0].Params, inputs[2].Params, inputs[4].Params)
	}

	modifiers := 2.0
	if goruntime.GOOS == "darwin" {
		modifiers = 4
	}

	selectAll := inputs[6].Params
	if selectAll["type"] != "rawKeyDown" || selectAll["modifiers"] != modifiers || fmt.Sprint(selectAll["commands"]) != "[selectAll]" || inputs[7].Params["type"] != "keyUp" {
		t.Errorf("select all %v / %v", selectAll, inputs[7].Params)
	}
}

func TestClickAndWheel(t *testing.T) {
	t.Parallel()
	fake := newFake(t, nil)

	_, tab := newTab(t, fake)
	if err := tab.Click(testContext(t), 500, 300); err != nil {
		t.Fatal(err)
	}

	inputs := fake.inputs()

	count := len(inputs)
	if count < 7 {
		t.Fatalf("only %d mouse events", count)
	}

	for _, message := range inputs[:count-2] {
		if message.Params["type"] != "mouseMoved" || message.SessionID != "S1" {
			t.Fatalf("path event %+v", message)
		}
	}

	last := inputs[count-3].Params
	if last["x"] != 500.0 || last["y"] != 300.0 {
		t.Errorf("path ends at %v,%v", last["x"], last["y"])
	}

	press, release := inputs[count-2].Params, inputs[count-1].Params
	if press["type"] != "mousePressed" || press["button"] != "left" || press["clickCount"] != 1.0 || press["x"] != 500.0 ||
		release["type"] != "mouseReleased" || release["buttons"] != 0.0 {
		t.Errorf("press %v release %v", press, release)
	}

	if x, y := tab.Pointer(); x != 500 || y != 300 {
		t.Errorf("pointer %v,%v", x, y)
	}

	before := len(fake.inputs())

	if err := tab.Wheel(testContext(t), -360); err != nil {
		t.Fatal(err)
	}

	wheel := fake.inputs()[before:]
	sum := 0.0

	for _, message := range wheel {
		if message.Params["type"] != "mouseWheel" || message.Params["x"] != 500.0 {
			t.Errorf("wheel event %v", message.Params)
		}

		sum += message.Params["deltaY"].(float64)
	}

	if len(wheel) != 3 || math.Abs(sum+360) > 360*0.15+1e-9 {
		t.Errorf("%d wheel steps summing to %v, want 3 near -360", len(wheel), sum)
	}
}

func TestInputErrorsStopEarly(t *testing.T) {
	t.Parallel()
	fake := newFake(t, func(message fakeMessage) (reply, bool) {
		return reply{err: "Target crashed"}, strings.HasPrefix(message.Method, "Input.")
	})

	_, tab := newTab(t, fake)
	ctx := testContext(t)

	for name, action := range map[string]func() error{
		"click":  func() error { return tab.Click(ctx, 10, 10) },
		"type":   func() error { return tab.Type(ctx, "ab") },
		"insert": func() error { return tab.Type(ctx, "é") },
		"enter":  func() error { return tab.Type(ctx, "\n") },
		"press":  func() error { return tab.Press(ctx, "Tab") },
		"select": func() error { return tab.SelectAll(ctx) },
		"wheel":  func() error { return tab.Wheel(ctx, 100) },
	} {
		before := len(fake.inputs())

		if err := action(); err == nil || !strings.Contains(err.Error(), "Target crashed") {
			t.Errorf("%s: %v", name, err)
		}

		if count := len(fake.inputs()) - before; count != 1 {
			t.Errorf("%s: %d events sent, want only the one that failed", name, count)
		}
	}
}

// A later key or button event fails on its own too: the first is answered, the second refused.
func TestInputSecondEventFails(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		refused string // the type of event refused
		action  func(context.Context, *Tab) error
	}{
		"key up":      {"keyUp", func(ctx context.Context, tab *Tab) error { return tab.Press(ctx, "Tab") }},
		"select up":   {"keyUp", func(ctx context.Context, tab *Tab) error { return tab.SelectAll(ctx) }},
		"click press": {"mousePressed", func(ctx context.Context, tab *Tab) error { return tab.Click(ctx, 10, 10) }},
	} {
		fake := newFake(t, func(message fakeMessage) (reply, bool) {
			return reply{err: "Target crashed"}, message.Params["type"] == test.refused
		})

		_, tab := newTab(t, fake)
		if err := test.action(testContext(t), tab); err == nil || !strings.Contains(err.Error(), "Target crashed") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Every pause in an action ends with its context: the action stops there and sends nothing more.
func TestInputStopsWhenContextEnds(t *testing.T) {
	t.Parallel()

	long := humanize.Range{60_000, 60_000}

	for _, test := range []struct {
		name   string
		timing func(*Timing)
		action func(context.Context, *Tab) error
		sent   int // input events sent before the pause, -1 for any
	}{
		{"move step", func(timing *Timing) { timing.MoveStep = long }, func(ctx context.Context, tab *Tab) error { return tab.Click(ctx, 200, 200) }, 1},
		{"hover", func(timing *Timing) { timing.Hover = long }, func(ctx context.Context, tab *Tab) error { return tab.Click(ctx, 200, 200) }, 5},
		{"click hold", func(timing *Timing) { timing.ClickHold = long }, func(ctx context.Context, tab *Tab) error { return tab.Click(ctx, 200, 200) }, 6},
		{"wheel step", func(timing *Timing) { timing.WheelStep = long }, func(ctx context.Context, tab *Tab) error { return tab.Wheel(ctx, 100) }, 1},
		{"key pause", func(timing *Timing) { timing.KeyPause = long }, func(ctx context.Context, tab *Tab) error { return tab.Press(ctx, "Tab") }, 0},
		{"key hold", func(timing *Timing) { timing.KeyHold = long }, func(ctx context.Context, tab *Tab) error { return tab.Press(ctx, "Tab") }, 1},
		{"typing", func(timing *Timing) { timing.Typing = humanize.Default }, func(ctx context.Context, tab *Tab) error {
			return tab.Type(ctx, strings.Repeat("slow and steady ", 50))
		}, -1},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			fake := newFake(t, nil)
			browser, tab := newTab(t, fake)
			timing := Timing{Pace: 1, InputAckMs: 8000}
			test.timing(&timing)
			browser.SetTiming(timing)

			ctx, cancel := context.WithCancel(context.Background())
			time.AfterFunc(100*time.Millisecond, cancel)

			if err := test.action(ctx, tab); !errors.Is(err, context.Canceled) {
				t.Errorf("err %v, want canceled", err)
			}

			if count := len(fake.inputs()); test.sent >= 0 && count != test.sent {
				t.Errorf("%d events sent, want %d", count, test.sent)
			}
		})
	}
}

// Chrome holds input for a tab it treats as hidden. A minimised window is restored in place and the
// event sent once more; a tab behind another tab of its window is reported (ErrHidden) rather than
// brought forward, as is one that still takes nothing after the restore (errInputStuck).
func TestInputToATabThatTakesNone(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name, state, visibility string
		answersAfterRestore     bool
		want                    error
		sent                    int
	}{
		{"minimised, then restored", "minimized", "visible", true, nil, 2},
		{"minimised and stuck", "minimized", "visible", false, errInputStuck, 2},
		{"hidden behind another tab", "normal", "hidden", false, ErrHidden, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			var restored atomic.Bool

			fake := newFake(t, func(message fakeMessage) (reply, bool) {
				switch message.Method {
				case "Input.dispatchKeyEvent":
					if test.answersAfterRestore && restored.Load() {
						return reply{}, true
					}

					return reply{drop: true}, true
				case "Browser.getWindowForTarget":
					return reply{result: map[string]any{"windowId": 5, "bounds": map[string]any{"windowState": test.state}}}, true
				case "Browser.setWindowBounds":
					restored.Store(true)
				case "Runtime.evaluate":
					return evaluated(test.visibility), true
				}

				return reply{}, false
			})

			browser, tab := newTab(t, fake)
			browser.SetTiming(Timing{InputAckMs: 100})

			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()

			err := tab.SelectAll(ctx)
			if test.want == nil && err != nil || test.want != nil && !errors.Is(err, test.want) {
				t.Fatalf("err %v, want %v", err, test.want)
			}

			if len(fake.calls("Page.bringToFront")) != 0 {
				t.Error("brought the tab forward")
			}

			if count := len(fake.calls("Input.dispatchKeyEvent")); test.want != nil && count != test.sent || test.want == nil && count != test.sent+1 {
				t.Errorf("%d key events: %v", count, fake.methods())
			}
		})
	}
}

// Against a real Chrome: keys and clicks arrive as trusted events and type exactly the text.
func TestTypeAndClick(t *testing.T) {
	t.Parallel()
	browser, tab, ctx := chromeTab(t)
	browser.SetTiming(fast)

	page := `<title>f</title><input id=a style="position:absolute;left:20px;top:20px;width:300px;height:30px">
<button id=b style="position:absolute;left:20px;top:80px;width:100px;height:30px" onclick="this.textContent='clicked:'+event.isTrusted">go</button>
<script>document.getElementById('a').addEventListener('keydown', e => { if (e.isTrusted) document.title = 'trusted' })</script>`
	if err := tab.Open(ctx, "data:text/html,"+url.PathEscape(page)); err != nil {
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

// Drag moves to the start, presses there, carries the pointer with the button held, and releases at
// the end.
func TestDrag(t *testing.T) {
	t.Parallel()
	fake := newFake(t, nil)

	_, tab := newTab(t, fake)
	if err := tab.Drag(testContext(t), 100, 100, 400, 120); err != nil {
		t.Fatal(err)
	}

	pressed := -1

	inputs := fake.inputs()
	for i, message := range inputs {
		if message.Params["type"] == "mousePressed" {
			pressed = i
		}
	}

	if pressed < 1 || pressed > len(inputs)-3 {
		t.Fatalf("press at %d of %d events", pressed, len(inputs))
	}

	if press := inputs[pressed].Params; press["x"] != 100.0 || press["y"] != 100.0 {
		t.Errorf("pressed at %v,%v", press["x"], press["y"])
	}

	for _, message := range inputs[pressed+1 : len(inputs)-1] {
		if message.Params["type"] != "mouseMoved" || message.Params["buttons"] != 1.0 {
			t.Fatalf("a carrying move without the button held: %v", message.Params)
		}
	}

	if release := inputs[len(inputs)-1].Params; release["type"] != "mouseReleased" || release["x"] != 400.0 || release["y"] != 120.0 {
		t.Errorf("release %v", release)
	}

	if x, y := tab.Pointer(); x != 400 || y != 120 {
		t.Errorf("pointer %v,%v", x, y)
	}
}
