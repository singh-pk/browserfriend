package cdp

import (
	"context"
	"time"

	"github.com/singh-pk/browserfriend/humanize"
	"github.com/singh-pk/browserfriend/internal/clock"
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
	WheelStep   humanize.Range `json:"wheel_step_ms"` // between the steps of one scroll
	WheelSpread float64        `json:"wheel_spread"`  // each step's size varies by up to this fraction
	KeyPause    humanize.Range `json:"key_pause_ms"`  // before pressing a named key
	KeyHold     humanize.Range `json:"key_hold_ms"`   // a named key down to up
	Typing      humanize.Style `json:"typing"`
}

// DefaultTiming is a person's pace.
var DefaultTiming = Timing{
	Pace: 1, InputAckMs: 8000, MoveStep: humanize.Range{6, 16}, MoveBend: 0.6,
	Hover: humanize.Range{60, 180}, ClickHold: humanize.Range{40, 110},
	WheelStep: humanize.Range{30, 90}, WheelSpread: 0.15,
	KeyPause: humanize.Range{90, 350}, KeyHold: humanize.Range{60, 120}, Typing: humanize.Default,
}

// currentTiming is the browser's current timing.
func (b *Browser) currentTiming() Timing { return *b.timing.Load() }

// SetTiming changes the timing of every tab on this connection from their next input.
func (b *Browser) SetTiming(timing Timing) { b.timing.Store(&timing) }

// pause waits a pause drawn from limits, scaled by Pace, or until ctx ends.
func (t *Tab) pause(ctx context.Context, limits humanize.Range) error {
	return t.wait(ctx, humanize.Span(humanize.Global(), limits))
}

// wait waits duration scaled by Pace, or until ctx ends.
func (t *Tab) wait(ctx context.Context, duration time.Duration) error {
	pace := t.browser.currentTiming().Pace
	if pace == 0 || duration <= 0 {
		return ctx.Err()
	}

	return clock.Sleep(ctx, time.Duration(float64(duration)*pace))
}
