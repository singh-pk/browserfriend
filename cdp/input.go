package cdp

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	goruntime "runtime"
	"time"
	"unicode"

	"github.com/singh-pk/browserfriend/humanize"
)

// Human-paced input through Input.dispatch* (trusted events, so page frameworks register them like a
// person's). Timing ranges are in line with what other agent browsers found keeps sites calm: a fast,
// perfectly even rhythm is a signal on its own.

// errInputStuck: the tab did not acknowledge an input event. Chrome holds input for tabs it treats as
// hidden: a background tab, or a window that is minimised.
var errInputStuck = errors.New("the browser did not take the input: its window may be minimised or the tab hidden; open the page again in a tab of its own and try again")

// ErrHidden: input could not reach the tab: it is behind another tab of its window. The server never brings it forward, which
// would raise the window over whatever the person is doing.
var ErrHidden = errors.New("the browser did not take the input: another tab is in front of this one in its window (the person may have switched tabs). Open the page again in a new tab (it gets a window of its own) and carry on there")

// input sends one Input.* command. Chrome answers only once the page has handled the event, so a tab it
// treats as hidden never answers: after the timing's InputAckMs a minimised window is restored (show) and the event sent
// once more.
func (t *Tab) input(ctx context.Context, method string, params any) error {
	for try := 0; ; try++ {
		inputCtx, cancel := context.WithTimeout(ctx, humanize.Milliseconds(t.browser.currentTiming().InputAckMs))
		err := t.Call(inputCtx, method, params, nil)

		cancel()

		if err == nil || ctx.Err() != nil || !errors.Is(err, context.DeadlineExceeded) {
			return err
		}

		if try == 1 {
			return errInputStuck
		}

		showCtx, cancelShow := context.WithTimeout(ctx, 5*time.Second)
		err = t.show(showCtx)

		cancelShow()

		if errors.Is(err, ErrHidden) {
			return err
		}
	}
}

func (t *Tab) mouse(ctx context.Context, eventType string, x, y float64, extra map[string]any) error {
	params := map[string]any{"type": eventType, "x": x, "y": y}
	for key, value := range extra {
		params[key] = value
	}

	return t.input(ctx, "Input.dispatchMouseEvent", params)
}

// MoveTo moves the pointer along a curved path (cubic Bézier with random control points, eased out)
// from where it last was.
func (t *Tab) MoveTo(ctx context.Context, x, y float64) error {
	return t.moveAlong(ctx, x, y, nil)
}

// moveAlong is MoveTo with extra on every move event (the button held, for a drag).
func (t *Tab) moveAlong(ctx context.Context, x, y float64, extra map[string]any) error {
	startX, startY := t.mouseX, t.mouseY
	timing := t.browser.currentTiming()
	distance := math.Hypot(x-startX, y-startY)
	steps := int(math.Max(5, math.Min(30, distance/25)))
	jitter := func() float64 { return (rand.Float64() - 0.5) * timing.MoveBend * distance }
	control1X, control1Y := startX+(x-startX)*0.3+jitter(), startY+(y-startY)*0.3+jitter()
	control2X, control2Y := startX+(x-startX)*0.7+jitter(), startY+(y-startY)*0.7+jitter()

	for i := 1; i <= steps; i++ {
		progress := float64(i) / float64(steps)
		progress = 1 - (1-progress)*(1-progress) // ease out
		pointX := bezier(startX, control1X, control2X, x, progress)
		pointY := bezier(startY, control1Y, control2Y, y, progress)

		if err := t.mouse(ctx, "mouseMoved", pointX, pointY, extra); err != nil {
			return err
		}

		if err := t.pause(ctx, timing.MoveStep); err != nil {
			return err
		}
	}

	t.mouseX, t.mouseY = x, y

	return nil
}

// bezier is the point at progress (0 to 1) along a cubic Bézier curve from start to end.
func bezier(start, control1, control2, end, progress float64) float64 {
	remaining := 1 - progress

	return remaining*remaining*remaining*start + 3*remaining*remaining*progress*control1 +
		3*remaining*progress*progress*control2 + progress*progress*progress*end
}

// Click moves to (x, y), hovers briefly, and clicks with a short hold.
func (t *Tab) Click(ctx context.Context, x, y float64) error {
	if err := t.MoveTo(ctx, x, y); err != nil {
		return err
	}

	if err := t.pause(ctx, t.browser.currentTiming().Hover); err != nil {
		return err
	}

	pressed := map[string]any{"button": "left", "buttons": 1, "clickCount": 1}
	if err := t.mouse(ctx, "mousePressed", x, y, pressed); err != nil {
		return err
	}

	if err := t.pause(ctx, t.browser.currentTiming().ClickHold); err != nil {
		return err
	}

	return t.mouse(ctx, "mouseReleased", x, y, map[string]any{"button": "left", "buttons": 0, "clickCount": 1})
}

// Drag presses the left button at (fromX, fromY), moves there first as Click does, carries the pointer
// to (toX, toY) with the button held, and releases it there.
func (t *Tab) Drag(ctx context.Context, fromX, fromY, toX, toY float64) error {
	timing := t.browser.currentTiming()

	if err := t.MoveTo(ctx, fromX, fromY); err != nil {
		return err
	}

	if err := t.pause(ctx, timing.Hover); err != nil {
		return err
	}

	if err := t.mouse(ctx, "mousePressed", fromX, fromY, map[string]any{"button": "left", "buttons": 1, "clickCount": 1}); err != nil {
		return err
	}

	if err := t.pause(ctx, timing.ClickHold); err != nil {
		return err
	}

	if err := t.moveAlong(ctx, toX, toY, map[string]any{"button": "left", "buttons": 1}); err != nil {
		return err
	}

	if err := t.pause(ctx, timing.Hover); err != nil {
		return err
	}

	return t.mouse(ctx, "mouseReleased", toX, toY, map[string]any{"button": "left", "buttons": 0, "clickCount": 1})
}

// Wheel scrolls by deltaY pixels in a few uneven steps at the pointer.
func (t *Tab) Wheel(ctx context.Context, deltaY float64) error {
	timing := t.browser.currentTiming()

	steps := int(math.Max(1, math.Min(6, math.Abs(deltaY)/120)))
	for i := 0; i < steps; i++ {
		delta := deltaY / float64(steps) * (1 + (rand.Float64()*2-1)*timing.WheelSpread)
		if err := t.mouse(ctx, "mouseWheel", t.mouseX, t.mouseY, map[string]any{"deltaX": 0, "deltaY": delta}); err != nil {
			return err
		}

		if err := t.pause(ctx, timing.WheelStep); err != nil {
			return err
		}
	}

	return nil
}

type keyDefinition struct {
	key, code      string
	virtualKeyCode int
	shift          bool
}

var punctuation = map[rune]keyDefinition{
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

func definitionOf(char rune) (keyDefinition, bool) {
	switch {
	case char >= 'a' && char <= 'z':
		return keyDefinition{string(char), "Key" + string(unicode.ToUpper(char)), int(unicode.ToUpper(char)), false}, true
	case char >= 'A' && char <= 'Z':
		return keyDefinition{string(char), "Key" + string(char), int(char), true}, true
	case char >= '0' && char <= '9':
		return keyDefinition{string(char), "Digit" + string(char), int(char), false}, true
	}

	definition, ok := punctuation[char]

	return definition, ok
}

func (t *Tab) key(ctx context.Context, definition keyDefinition, text string, modifiers int, hold time.Duration) error {
	down := map[string]any{"type": "keyDown", "key": definition.key, "code": definition.code, "windowsVirtualKeyCode": definition.virtualKeyCode, "modifiers": modifiers}
	if text != "" {
		down["text"], down["unmodifiedText"] = text, text
	}

	if err := t.input(ctx, "Input.dispatchKeyEvent", down); err != nil {
		return err
	}

	if err := t.wait(ctx, hold); err != nil {
		return err
	}

	return t.input(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": definition.key, "code": definition.code, "windowsVirtualKeyCode": definition.virtualKeyCode, "modifiers": modifiers})
}

// Type types text into the focused element one key at a time, timed by the tab's typing session
// (humanize.Typist: its own speed, uneven gaps, slower after spaces, punctuation and for capitals, an
// occasional pause between words). Exactly text is typed: no typos, no corrections. A newline is
// Shift+Enter: a new line in text areas and chat boxes alike, where a plain Enter sends. Characters
// with no US key (é, ₹, emoji) are entered as text input, like an IME.
func (t *Tab) Type(ctx context.Context, text string) error {
	typist := t.typist()
	typist.Field()

	for _, char := range text {
		keystroke := typist.Next(char)
		if err := t.wait(ctx, keystroke.Before); err != nil {
			return err
		}

		if char == '\n' {
			if err := t.key(ctx, named["Enter"], "\r", 8, keystroke.Hold); err != nil {
				return err
			}
		} else if definition, ok := definitionOf(char); ok {
			modifiers := 0
			if definition.shift {
				modifiers = 8
			}

			if err := t.key(ctx, definition, string(char), modifiers, keystroke.Hold); err != nil {
				return err
			}
		} else if err := t.input(ctx, "Input.insertText", map[string]any{"text": string(char)}); err != nil {
			return err
		}
	}

	return nil
}

// typist is the tab's typing session, started on first use: one speed for every field in the tab, until the typing style changes.
func (t *Tab) typist() *humanize.Typist {
	t.mutex.Lock()
	defer t.mutex.Unlock()

	if style := t.browser.currentTiming().Typing; t.typing == nil || t.typing.Style() != style {
		t.typing = humanize.New(humanize.Global(), style)
	}

	return t.typing
}

var named = map[string]keyDefinition{
	"Enter": {"Enter", "Enter", 13, false}, "Tab": {"Tab", "Tab", 9, false}, "Backspace": {"Backspace", "Backspace", 8, false},
	"Escape": {"Escape", "Escape", 27, false}, "ArrowDown": {"ArrowDown", "ArrowDown", 40, false}, "ArrowUp": {"ArrowUp", "ArrowUp", 38, false},
	"Space": {" ", "Space", 32, false}, "ArrowLeft": {"ArrowLeft", "ArrowLeft", 37, false},
	"ArrowRight": {"ArrowRight", "ArrowRight", 39, false}, "Home": {"Home", "Home", 36, false}, "End": {"End", "End", 35, false},
}

// Press presses a named key (Enter, Tab, Backspace, Escape, Space, the four arrows, Home, End) after a
// short human pause.
func (t *Tab) Press(ctx context.Context, name string) error {
	if err := t.pause(ctx, t.browser.currentTiming().KeyPause); err != nil {
		return err
	}

	definition := named[name]

	text := ""
	if name == "Enter" {
		text = "\r"
	} else if name == "Space" {
		text = " "
	}

	return t.key(ctx, definition, text, 0, humanize.Span(humanize.Global(), t.browser.currentTiming().KeyHold))
}

// SelectAll selects the focused field's text (Cmd+A on macOS, Ctrl+A elsewhere).
func (t *Tab) SelectAll(ctx context.Context) error {
	modifiers := 2 // Ctrl
	if goruntime.GOOS == "darwin" {
		modifiers = 4 // Meta
	}

	if err := t.input(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "rawKeyDown", "key": "a", "code": "KeyA", "windowsVirtualKeyCode": 65, "modifiers": modifiers, "commands": []string{"selectAll"}}); err != nil {
		return err
	}

	return t.input(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": "a", "code": "KeyA", "windowsVirtualKeyCode": 65, "modifiers": modifiers})
}
