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
	Look        humanize.Range `json:"look_ms"`       // looking over what a page showed before the next click
	Skim        humanize.Range `json:"skim_ms"`       // skimming a screen before scrolling on
	Typing      humanize.Style `json:"typing"`
}

// DefaultTiming is a person's pace.
var DefaultTiming = Timing{
	Pace: 1, InputAckMs: 8000, MoveStep: humanize.Range{6, 16}, MoveBend: 0.6,
	Hover: humanize.Range{60, 180}, ClickHold: humanize.Range{40, 110},
	WheelStep: humanize.Range{30, 90}, WheelSpread: 0.15,
	KeyPause: humanize.Range{90, 350}, KeyHold: humanize.Range{60, 120}, Look: humanize.Range{1500, 5000}, Skim: humanize.Range{600, 2000}, Typing: humanize.Default,
}

// currentTiming is the browser's current timing.
func (b *Browser) currentTiming() Timing { return *b.timing.Load() }

// SetTiming changes the timing of every tab on this connection from their next input.
func (b *Browser) SetTiming(timing Timing) { b.timing.Store(&timing) }

// pause waits a pause drawn from limits, scaled by Pace, or until ctx ends.
func (t *Tab) pause(ctx context.Context, limits humanize.Range) error {
	return t.wait(ctx, humanize.Span(humanize.Global(), limits))
}

// Look waits until what the page last showed has been on screen as long as a person looks it over
// before clicking on (Timing.Look, scaled by Pace), counted from when the page loaded or last showed
// more (Shown). Time the agent spent thinking counts.
func (t *Tab) Look(ctx context.Context) error { return t.since(ctx, t.browser.currentTiming().Look) }

// Skim is Look for scrolling on: the shorter Timing.Skim, a person skimming a screen.
func (t *Tab) Skim(ctx context.Context) error { return t.since(ctx, t.browser.currentTiming().Skim) }

func (t *Tab) since(ctx context.Context, limits humanize.Range) error {
	pace := t.browser.currentTiming().Pace

	t.mutex.Lock()
	since := t.shown
	t.mutex.Unlock()

	look := time.Duration(float64(humanize.Span(humanize.Global(), limits)) * pace)
	if remaining := look - time.Since(since); pace > 0 && remaining > 0 {
		return clock.Sleep(ctx, remaining)
	}

	return ctx.Err()
}

// Shown marks that the page showed something new to look over, such as the next part of a list.
func (t *Tab) Shown() {
	t.mutex.Lock()
	t.shown = time.Now()
	t.mutex.Unlock()
}

// wait waits duration scaled by Pace, or until ctx ends.
func (t *Tab) wait(ctx context.Context, duration time.Duration) error {
	pace := t.browser.currentTiming().Pace
	if pace == 0 || duration <= 0 {
		return ctx.Err()
	}

	return clock.Sleep(ctx, time.Duration(float64(duration)*pace))
}
