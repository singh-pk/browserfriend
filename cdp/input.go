package cdp

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	goruntime "runtime"
	"time"
	"unicode"

	"github.com/singh-pk/browserfriend/clock"
	"github.com/singh-pk/browserfriend/humanize"
)

// Human-paced input through Input.dispatch* (trusted events, so page frameworks register them like a
// person's). Timing ranges are in line with what other agent browsers found keeps sites calm: a fast,
// perfectly even rhythm is a signal on its own.

// ErrInputStuck: the tab did not acknowledge an input event. Chrome holds input for tabs it treats as
// hidden: a background tab, or a window that is minimised.
var ErrInputStuck = errors.New("the browser did not take the input: its window may be minimised or the tab hidden; open the page again in a tab of its own and try again")

// ErrHidden: the tab is behind another tab of its window. The engine never brings it forward, which
// would raise the window over whatever the person is doing.
var ErrHidden = errors.New("the browser did not take the input: another tab is in front of this one in its window (the person may have switched tabs). Open the page again in a new tab (it gets a window of its own) and carry on there")

// input sends one Input.* command. Chrome answers only once the page has handled the event, so a tab it
// treats as hidden never answers: after the browser's InputAck a minimised window is restored (Show) and the event sent
// once more.
func (t *Tab) input(ctx context.Context, method string, params any) error {
	for try := 0; ; try++ {
		ictx, cancel := context.WithTimeout(ctx, t.b.InputAck)
		err := t.Call(ictx, method, params, nil)
		cancel()
		if err == nil || ctx.Err() != nil || !errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		if try == 1 {
			return ErrInputStuck
		}
		bctx, bcancel := context.WithTimeout(ctx, 5*time.Second)
		err = t.Show(bctx)
		bcancel()
		if errors.Is(err, ErrHidden) {
			return err
		}
	}
}

// Pause waits a human pause drawn around lo..hi (log-normal, see humanize.Span), or until ctx ends.
func Pause(ctx context.Context, lo, hi time.Duration) error {
	return clock.Sleep(ctx, humanize.Span(humanize.Global(), lo, hi))
}

// wait waits d scaled by the browser's Pace, or until ctx ends.
func (t *Tab) wait(ctx context.Context, d time.Duration) error {
	if t.b.Pace == 0 || d <= 0 {
		return ctx.Err()
	}
	return clock.Sleep(ctx, time.Duration(float64(d)*t.b.Pace))
}

func (t *Tab) mouse(ctx context.Context, typ string, x, y float64, extra map[string]any) error {
	p := map[string]any{"type": typ, "x": x, "y": y}
	for k, v := range extra {
		p[k] = v
	}
	return t.input(ctx, "Input.dispatchMouseEvent", p)
}

// MoveTo moves the pointer along a curved path (cubic Bézier with random control points, eased out)
// from where it last was.
func (t *Tab) MoveTo(ctx context.Context, x, y float64) error { return t.move(ctx, x, y, nil) }

// move is MoveTo with extra fields on every move event (the held button while dragging).
func (t *Tab) move(ctx context.Context, x, y float64, extra map[string]any) error {
	x0, y0 := t.mouseX, t.mouseY
	dist := math.Hypot(x-x0, y-y0)
	n := int(math.Max(5, math.Min(30, dist/25)))
	jit := func() float64 { return (rand.Float64() - 0.5) * 0.6 * dist }
	c1x, c1y := x0+(x-x0)*0.3+jit(), y0+(y-y0)*0.3+jit()
	c2x, c2y := x0+(x-x0)*0.7+jit(), y0+(y-y0)*0.7+jit()
	for i := 1; i <= n; i++ {
		s := float64(i) / float64(n)
		s = 1 - (1-s)*(1-s) // ease out
		u := 1 - s
		px := u*u*u*x0 + 3*u*u*s*c1x + 3*u*s*s*c2x + s*s*s*x
		py := u*u*u*y0 + 3*u*u*s*c1y + 3*u*s*s*c2y + s*s*s*y
		if err := t.mouse(ctx, "mouseMoved", px, py, extra); err != nil {
			return err
		}
		if err := Pause(ctx, 6*time.Millisecond, 16*time.Millisecond); err != nil {
			return err
		}
	}
	t.mouseX, t.mouseY = x, y
	return nil
}

// Click moves to (x, y), hovers briefly, and clicks with a short hold.
func (t *Tab) Click(ctx context.Context, x, y float64) error {
	if err := t.MoveTo(ctx, x, y); err != nil {
		return err
	}
	if err := Pause(ctx, 60*time.Millisecond, 180*time.Millisecond); err != nil {
		return err
	}
	btn := map[string]any{"button": "left", "buttons": 1, "clickCount": 1}
	if err := t.mouse(ctx, "mousePressed", x, y, btn); err != nil {
		return err
	}
	if err := Pause(ctx, 40*time.Millisecond, 110*time.Millisecond); err != nil {
		return err
	}
	return t.mouse(ctx, "mouseReleased", x, y, map[string]any{"button": "left", "buttons": 0, "clickCount": 1})
}

// Drag presses at (x0, y0), moves to (x1, y1) with the button held along a curved path, and releases.
func (t *Tab) Drag(ctx context.Context, x0, y0, x1, y1 float64) error {
	if err := t.MoveTo(ctx, x0, y0); err != nil {
		return err
	}
	if err := Pause(ctx, 80*time.Millisecond, 200*time.Millisecond); err != nil {
		return err
	}
	held := map[string]any{"button": "left", "buttons": 1}
	if err := t.mouse(ctx, "mousePressed", x0, y0, map[string]any{"button": "left", "buttons": 1, "clickCount": 1}); err != nil {
		return err
	}
	if err := Pause(ctx, 120*time.Millisecond, 300*time.Millisecond); err != nil {
		return err
	}
	if err := t.move(ctx, x1, y1, held); err != nil {
		return err
	}
	if err := Pause(ctx, 80*time.Millisecond, 200*time.Millisecond); err != nil {
		return err
	}
	return t.mouse(ctx, "mouseReleased", x1, y1, map[string]any{"button": "left", "buttons": 0, "clickCount": 1})
}

// Wheel scrolls by dy pixels in a few uneven steps at the pointer.
func (t *Tab) Wheel(ctx context.Context, dy float64) error {
	steps := int(math.Max(1, math.Min(6, math.Abs(dy)/120)))
	for i := 0; i < steps; i++ {
		d := dy / float64(steps) * (0.85 + rand.Float64()*0.3)
		if err := t.mouse(ctx, "mouseWheel", t.mouseX, t.mouseY, map[string]any{"deltaX": 0, "deltaY": d}); err != nil {
			return err
		}
		if err := Pause(ctx, 30*time.Millisecond, 90*time.Millisecond); err != nil {
			return err
		}
	}
	return nil
}

type keyDef struct {
	key, code string
	vk        int
	shift     bool
}

var punct = map[rune]keyDef{
	' ': {" ", "Space", 32, false}, '.': {".", "Period", 190, false}, ',': {",", "Comma", 188, false},
	'-': {"-", "Minus", 189, false}, '=': {"=", "Equal", 187, false}, '/': {"/", "Slash", 191, false},
	';': {";", "Semicolon", 186, false}, '\'': {"'", "Quote", 222, false}, '[': {"[", "BracketLeft", 219, false},
	']': {"]", "BracketRight", 221, false}, '\\': {"\\", "Backslash", 220, false}, '`': {"`", "Backquote", 192, false},
	'!': {"!", "Digit1", 49, true}, '@': {"@", "Digit2", 50, true}, '#': {"#", "Digit3", 51, true},
	'$': {"$", "Digit4", 52, true}, '%': {"%", "Digit5", 53, true}, '^': {"^", "Digit6", 54, true},
	'&': {"&", "Digit7", 55, true}, '*': {"*", "Digit8", 56, true}, '(': {"(", "Digit9", 57, true},
	')': {")", "Digit0", 48, true}, '_': {"_", "Minus", 189, true}, '+': {"+", "Equal", 187, true},
	'?': {"?", "Slash", 191, true}, ':': {":", "Semicolon", 186, true}, '"': {"\"", "Quote", 222, true},
	'{': {"{", "BracketLeft", 219, true}, '}': {"}", "BracketRight", 221, true}, '|': {"|", "Backslash", 220, true},
	'~': {"~", "Backquote", 192, true}, '<': {"<", "Comma", 188, true}, '>': {">", "Period", 190, true},
}

func defOf(r rune) (keyDef, bool) {
	switch {
	case r >= 'a' && r <= 'z':
		return keyDef{string(r), "Key" + string(unicode.ToUpper(r)), int(unicode.ToUpper(r)), false}, true
	case r >= 'A' && r <= 'Z':
		return keyDef{string(r), "Key" + string(r), int(r), true}, true
	case r >= '0' && r <= '9':
		return keyDef{string(r), "Digit" + string(r), int(r), false}, true
	}
	d, ok := punct[r]
	return d, ok
}

func (t *Tab) key(ctx context.Context, d keyDef, text string, modifiers int, hold time.Duration) error {
	down := map[string]any{"type": "keyDown", "key": d.key, "code": d.code, "windowsVirtualKeyCode": d.vk, "modifiers": modifiers}
	if text != "" {
		down["text"], down["unmodifiedText"] = text, text
	}
	if err := t.input(ctx, "Input.dispatchKeyEvent", down); err != nil {
		return err
	}
	if err := t.wait(ctx, hold); err != nil {
		return err
	}
	return t.input(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": d.key, "code": d.code, "windowsVirtualKeyCode": d.vk, "modifiers": modifiers})
}

// Type types text into the focused element one key at a time, timed by the tab's typing session
// (humanize.Typist: its own speed, uneven gaps, slower after spaces, punctuation and for capitals, an
// occasional pause between words). Exactly text is typed: no typos, no corrections. A newline is
// Shift+Enter: a new line in text areas and chat boxes alike, where a plain Enter sends. Characters
// with no US key (é, ₹, emoji) are entered as text input, like an IME.
func (t *Tab) Type(ctx context.Context, text string) error {
	ty := t.typist()
	ty.Field()
	for _, r := range text {
		k := ty.Next(r)
		if err := t.wait(ctx, k.Before); err != nil {
			return err
		}
		if r == '\n' {
			if err := t.key(ctx, named["Enter"], "\r", 8, k.Hold); err != nil {
				return err
			}
		} else if d, ok := defOf(r); ok {
			mod := 0
			if d.shift {
				mod = 8
			}
			if err := t.key(ctx, d, string(r), mod, k.Hold); err != nil {
				return err
			}
		} else if err := t.input(ctx, "Input.insertText", map[string]any{"text": string(r)}); err != nil {
			return err
		}
	}
	return nil
}

// typist is the tab's typing session, started on first use: one speed for every field in the tab.
func (t *Tab) typist() *humanize.Typist {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.typing == nil {
		t.typing = humanize.New(humanize.Seeded(rand.Uint64(), rand.Uint64()))
	}
	return t.typing
}

var named = map[string]keyDef{
	"Enter": {"Enter", "Enter", 13, false}, "Tab": {"Tab", "Tab", 9, false}, "Backspace": {"Backspace", "Backspace", 8, false},
	"Escape": {"Escape", "Escape", 27, false}, "ArrowDown": {"ArrowDown", "ArrowDown", 40, false}, "ArrowUp": {"ArrowUp", "ArrowUp", 38, false},
	"Space": {" ", "Space", 32, false}, "ArrowLeft": {"ArrowLeft", "ArrowLeft", 37, false},
	"ArrowRight": {"ArrowRight", "ArrowRight", 39, false}, "Home": {"Home", "Home", 36, false}, "End": {"End", "End", 35, false},
}

// Press presses a named key (Enter, Tab, Backspace, Escape, Space, the four arrows, Home, End) after a
// short human pause.
func (t *Tab) Press(ctx context.Context, name string) error {
	if err := Pause(ctx, 90*time.Millisecond, 350*time.Millisecond); err != nil {
		return err
	}
	d := named[name]
	text := ""
	if name == "Enter" {
		text = "\r"
	} else if name == "Space" {
		text = " "
	}
	return t.key(ctx, d, text, 0, humanize.Span(humanize.Global(), 60*time.Millisecond, 120*time.Millisecond))
}

// SelectAll selects the focused field's text (Cmd+A on macOS, Ctrl+A elsewhere).
func (t *Tab) SelectAll(ctx context.Context) error {
	mod := 2 // Ctrl
	if goruntime.GOOS == "darwin" {
		mod = 4 // Meta
	}
	if err := t.input(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "rawKeyDown", "key": "a", "code": "KeyA", "windowsVirtualKeyCode": 65, "modifiers": mod, "commands": []string{"selectAll"}}); err != nil {
		return err
	}
	return t.input(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": "a", "code": "KeyA", "windowsVirtualKeyCode": 65, "modifiers": mod})
}
