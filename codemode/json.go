package codemode

import (
	"errors"
	"fmt"

	"github.com/dop251/goja"
)

// maxDepth is how deep objects and arrays may nest in a value turned into JSON.
const maxDepth = 1000

var (
	errTooBig  = errors.New("over the size limit")
	errTooDeep = fmt.Errorf("objects or arrays nest more than %d deep", maxDepth)
	errStopped = errors.New("the program's time is up")
)

// stringify is v's JSON as JSON.stringify writes it ("" for a value it leaves out), or as soon as it
// would take more than limit bytes errTooBig, nest more than maxDepth errTooDeep, and once the program's
// context is done errStopped. JSON.stringify calls a replacer on every value before it writes it; this
// one returns the value unchanged and adds up the fewest bytes each one can take and how deep it is, so a
// huge or deeply nested value stops early instead of filling memory, overflowing the stack or running
// past the time limit.
func (r *run) stringify(v goja.Value, limit int) (string, error) {
	n, root := 0, true
	var stop error
	// open are the objects whose members are being written, outermost first; last is the value the
	// replacer passed on last, whose members come next when it is an object.
	var open []goja.Value
	var last goja.Value
	replacer := r.vm.ToValue(func(c goja.FunctionCall) goja.Value {
		val := c.Argument(1)
		if r.ctx.Err() != nil {
			stop = errStopped
		} else {
			if c.This == last && last != nil {
				open = append(open, last)
			} else {
				for len(open) > 0 && open[len(open)-1] != c.This {
					open = open[:len(open)-1]
				}
			}
			last = nil
			depth := len(open) // how deep val sits: its holder's own depth, and one more for an object
			if _, ok := val.(*goja.Object); ok {
				last, depth = val, depth+1
			}
			n += r.jsonBytes(c.This, c.Argument(0), val, root)
			root = false
			switch {
			case n > limit:
				stop = errTooBig
			case depth > maxDepth:
				stop = errTooDeep
			}
		}
		if stop != nil {
			r.throw(stop.Error())
		}
		return val
	})
	s, err := r.json(goja.Undefined(), v, replacer)
	if stop != nil {
		return "", stop
	}
	if err != nil {
		var ie *goja.InterruptedError
		if errors.As(err, &ie) {
			return "", errStopped
		}
		return "", err
	}
	if goja.IsUndefined(s) {
		return "", nil
	}
	return s.String(), nil
}

// jsonBytes is the fewest bytes JSON.stringify writes for val under key in holder: the comma, the key
// and the value's own text (a string's characters and quotes; an object or array only its brackets, as
// its members come one by one).
func (r *run) jsonBytes(holder, key, val goja.Value, root bool) int {
	_, fn := goja.AssertFunction(val)
	_, sym := val.(*goja.Symbol)
	omitted := val == nil || goja.IsUndefined(val) || fn || sym
	n := 0
	if h, ok := holder.(*goja.Object); ok && !root {
		switch {
		case h.ClassName() == "Array":
			if key.String() != "0" {
				n++ // the comma before every element but the first
			}
			if omitted {
				return n + 4 // a left-out value is null in an array
			}
		case omitted:
			return 0
		default:
			// "key": — the comma is not counted, as the first member written has none
			n += len(key.String()) + 3
		}
	}
	switch {
	case omitted:
		return n
	case goja.IsNull(val):
		return n + 4
	case goja.IsString(val):
		return n + val.(goja.String).Length() + 2
	}
	if _, ok := val.(*goja.Object); ok {
		return n + 2
	}
	if goja.IsNumber(val) {
		return n + 1
	}
	if b, ok := val.Export().(bool); ok && !b {
		return n + 5
	}
	return n + 4 // true
}
