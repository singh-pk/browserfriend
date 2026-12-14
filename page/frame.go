package page

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/singh-pk/browserfriend/cdp"
)

// Frame is a frame from another origin inside a tab, as clicks and snapshots use it: scripts run in the
// frame's own world, told first where the frame sits on the page (pageTools.place), so boxes come back in
// the page's coordinates; the mouse and keys go to the tab, and Chrome routes them into the frame.
type Frame struct {
	*cdp.Tab // input

	parent Tab    // the tab or frame the iframe is in
	owner  string // the iframe's ref there
	frame  *cdp.Frame
}

// frames is what a tab or frame offers to reach the frames inside it.
type frames interface {
	Frame(ctx context.Context, expression string) (*cdp.Frame, error)
}

// openFrame is the frame of the iframe ref in tab.
func openFrame(ctx context.Context, tab Tab, ref string) (*Frame, error) {
	var input *cdp.Tab

	switch parent := tab.(type) {
	case *cdp.Tab:
		input = parent
	case *Frame:
		input = parent.Tab
	default:
		return nil, errors.New("this page cannot reach its frames")
	}

	frame, err := tab.(frames).Frame(ctx, js("element", ref))
	if err != nil {
		return nil, err
	}

	return &Frame{Tab: input, parent: tab, owner: ref, frame: frame}, nil
}

// Frame is the frame of an iframe inside this frame.
func (f *Frame) Frame(ctx context.Context, expression string) (*cdp.Frame, error) {
	return f.frame.Frame(ctx, expression)
}

// place is the script that tells the frame's world where the frame sits now (it moves as the page
// scrolls).
func (f *Frame) place(ctx context.Context) (string, error) {
	var place json.RawMessage
	if err := f.parent.Eval(ctx, js("frameBox", f.owner), &place); err != nil {
		return "", err
	}

	if len(place) == 0 || string(place) == "null" {
		return "", gone(f.owner)
	}

	return "window.__bfFrame = " + string(place) + ";\n", nil
}

// Eval runs expression in the frame's world, which knows where the frame sits.
func (f *Frame) Eval(ctx context.Context, expression string, out any) error {
	place, err := f.place(ctx)
	if err != nil {
		return err
	}

	return f.frame.Eval(ctx, place+expression, out)
}

// RevealClosed is cdp.Tab.RevealClosed in the frame.
func (f *Frame) RevealClosed(ctx context.Context, expression string) (int, error) {
	return f.frame.RevealClosed(ctx, expression)
}

// SetFiles is cdp.Tab.SetFiles in the frame.
func (f *Frame) SetFiles(ctx context.Context, expression string, files []string) error {
	return f.frame.SetFiles(ctx, expression, files)
}

// Resolve is where the element of ref is, and its ref there: the tab itself for e12, the frame of e4 for
// e4.e2 (frames inside frames go on: e4.e1.e7).
func Resolve(ctx context.Context, tab Tab, ref string) (Tab, string, error) {
	steps := strings.Split(ref, ".")

	for _, owner := range steps[:len(steps)-1] {
		frame, err := openFrame(ctx, tab, owner)
		if err != nil {
			return nil, "", errors.New(ref + " is not on the page now: take a new snapshot")
		}

		tab = frame
	}

	return tab, steps[len(steps)-1], nil
}
