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

// stringify is value's JSON as JSON.stringify writes it ("" for a value it leaves out), or as soon as it
// would take more than limit bytes errTooBig, nest more than maxDepth errTooDeep, and once the program's
// context is done errStopped. JSON.stringify calls a replacer on every value before it writes it; this
// one returns the value unchanged and adds up the fewest bytes each one can take and how deep it is, so a
// huge or deeply nested value stops early instead of filling memory, overflowing the stack or running
// past the time limit.
func (r *execution) stringify(value goja.Value, limit int) (string, error) {
	size, root := 0, true

	var stop error
	// open are the objects whose members are being written, outermost first; last is the value the
	// replacer passed on last, whose members come next when it is an object.
	var (
		open []goja.Value
		last goja.Value
	)

	replacer := r.vm.ToValue(func(call goja.FunctionCall) goja.Value {
		item := call.Argument(1)

		if r.ctx.Err() != nil {
			stop = errStopped
		} else {
			if call.This == last && last != nil {
				open = append(open, last)
			} else {
				for len(open) > 0 && open[len(open)-1] != call.This {
					open = open[:len(open)-1]
				}
			}

			last = nil

			depth := len(open) // how deep item sits: its holder's own depth, and one more for an object
			if _, ok := item.(*goja.Object); ok {
				last, depth = item, depth+1
			}

			size += r.jsonBytes(call.This, call.Argument(0), item, root)
			root = false

			switch {
			case size > limit:
				stop = errTooBig
			case depth > maxDepth:
				stop = errTooDeep
			}
		}

		if stop != nil {
			r.throw(stop.Error())
		}

		return item
	})

	text, err := r.json(goja.Undefined(), value, replacer)

	if stop != nil {
		return "", stop
	}

	if err != nil {
		var interrupted *goja.InterruptedError
		if errors.As(err, &interrupted) {
			return "", errStopped
		}

		return "", err
	}

	if goja.IsUndefined(text) {
		return "", nil
	}

	return text.String(), nil
}

// jsonBytes is the fewest bytes JSON.stringify writes for value under key in holder: the comma, the key
// and the value's own text (a string's characters and quotes; an object or array only its brackets, as
// its members come one by one).
func (r *execution) jsonBytes(holder, key, value goja.Value, root bool) int {
	_, isFunction := goja.AssertFunction(value)
	_, isSymbol := value.(*goja.Symbol)
	omitted := value == nil || goja.IsUndefined(value) || isFunction || isSymbol

	size := 0

	if holderObject, ok := holder.(*goja.Object); ok && !root {
		switch {
		case holderObject.ClassName() == "Array":
			if key.String() != "0" {
				size++ // the comma before every element but the first
			}

			if omitted {
				return size + 4 // a left-out value is null in an array
			}
		case omitted:
			return 0
		default:
			// "key": — the comma is not counted, as the first member written has none
			size += len(key.String()) + 3
		}
	}

	switch {
	case omitted:
		return size
	case goja.IsNull(value):
		return size + 4
	case goja.IsString(value):
		return size + value.(goja.String).Length() + 2
	}

	if _, ok := value.(*goja.Object); ok {
		return size + 2
	}

	if goja.IsNumber(value) {
		return size + 1
	}

	if boolean, ok := value.Export().(bool); ok && !boolean {
		return size + 5
	}

	return size + 4 // true
}
