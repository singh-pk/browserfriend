package cdp

import (
	"context"
	"time"

	"github.com/singh-pk/browserfriend/clock"
	"github.com/singh-pk/browserfriend/humanize"
)

// Timing is the pace of a browser's input. Every field is a setting; DefaultTiming is a person's pace.
// Ranges are milliseconds, low and high: each pause is drawn log-normal, mostly inside its range (see
// humanize.Span). Pace scales every pause and the typing; 0 means none.
type Timing struct {
	Pace        float64        `json:"pace"`
	InputAckMs  float64        `json:"input_ack_ms"`  // an input unanswered this long: the tab counts as hidden
	MoveStep    humanize.Range `json:"move_step_ms"`  // between the pointer's steps along its path
	MoveBend    float64        `json:"move_bend"`     // how far the path bends, as a fraction of its length
	Hover       humanize.Range `json:"hover_ms"`      // on the target before pressing
	ClickHold   humanize.Range `json:"click_hold_ms"` // button down to up
	DragHover   humanize.Range `json:"drag_hover_ms"` // before pressing to drag, and before letting go
	DragHold    humanize.Range `json:"drag_hold_ms"`  // button down before moving
	WheelStep   humanize.Range `json:"wheel_step_ms"` // between the steps of one scroll
	WheelSpread float64        `json:"wheel_spread"`  // each step's size varies by up to this fraction
	KeyPause    humanize.Range `json:"key_pause_ms"`  // before pressing a named key
	KeyHold     humanize.Range `json:"key_hold_ms"`   // a named key down to up
	Typing      humanize.Style `json:"typing"`
}

// DefaultTiming is a person's pace.
var DefaultTiming = Timing{
	Pace: 1, InputAckMs: 8000, MoveStep: humanize.Range{6, 16}, MoveBend: 0.6,
	Hover: humanize.Range{60, 180}, ClickHold: humanize.Range{40, 110}, DragHover: humanize.Range{80, 200}, DragHold: humanize.Range{120, 300},
	WheelStep: humanize.Range{30, 90}, WheelSpread: 0.15,
	KeyPause: humanize.Range{90, 350}, KeyHold: humanize.Range{60, 120}, Typing: humanize.Default,
}

// Timing is the browser's current timing.
func (b *Browser) Timing() Timing { return *b.timing.Load() }

// SetTiming changes the timing of every tab on this connection from their next input.
func (b *Browser) SetTiming(t Timing) { b.timing.Store(&t) }

// pause waits a pause drawn from r, scaled by Pace, or until ctx ends.
func (t *Tab) pause(ctx context.Context, r humanize.Range) error {
	return t.wait(ctx, humanize.Span(humanize.Global(), r))
}

// wait waits d scaled by Pace, or until ctx ends.
func (t *Tab) wait(ctx context.Context, d time.Duration) error {
	p := t.b.Timing().Pace
	if p == 0 || d <= 0 {
		return ctx.Err()
	}
	return clock.Sleep(ctx, time.Duration(float64(d)*p))
}
