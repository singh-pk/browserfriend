// Package codemode runs the short JavaScript programs a model sends to a server's code tool: a function
// body that calls the server's functions as <global>.<name>(args) (Env.Global names the object, such
// as rf), combines and filters their results in code, and returns only what the model needs. It has no
// file system, network, timers or modules: everything it reaches goes through Env.
//
// The server runs each program in a child process (Isolated, served by Serve in the worker), so a
// program that recurses without end, nests a value too deeply or fills memory ends that process, never
// the server; the calls themselves still run in the server, which the child asks over a pipe. Run is the
// program runner itself, in whatever process calls it.
package codemode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
)

// Env is what a program can reach.
type Env struct {
	// Global is the name of the object a program calls the functions on (Global.<name>, Global.batch,
	// Global.help): a short name of its own. It is required.
	Global string
	// Names are the functions a program can call, in the order Keys lists them.
	Names []string
	// Lookup is nil for a function a program can call, and otherwise the error a call to name throws
	// (a function programs may not call, or no such function).
	Lookup func(name string) error
	// Help is a function's full description and parameters.
	Help func(name string) (string, error)
	// Call runs a function on its JSON arguments and returns its text, or an error carrying its message.
	// It may run on any goroutine: batch runs several at once.
	Call func(ctx context.Context, name string, args json.RawMessage) (string, error)
}

// Limits bound one program. The server sends them to the worker, so their JSON names are part of the
// protocol.
type Limits struct {
	Time     time.Duration `json:"time_ns"`  // the whole program, its calls included
	Calls    int           `json:"calls"`    // calls a program may make, batch's included
	Result   int           `json:"result"`   // bytes of the returned value's JSON
	Parallel int           `json:"parallel"` // calls batch runs at once
}

const (
	// maxCallStack is how deep JavaScript calls may nest: far past any real program, well short of a Go
	// stack overflow.
	maxCallStack = 5000
	// maxArgs is the most bytes of JSON one call's arguments may take, as written to the server
	// (wireBytes).
	maxArgs = 4 << 20
)

// wireBytes is how many bytes the JSON text s takes in a message: encoding/json writes <, > and & as
// \u003c and the like, and U+2028 and U+2029 as \u2028 and \u2029; everything else as it is (UTF-8).
func wireBytes(s string) int {
	n := len(s)
	for _, c := range s {
		switch c {
		case '<', '>', '&':
			n += 5
		case '\u2028', '\u2029':
			n += 3
		}
	}
	return n
}

// Error is a program that did not run to the end: its message says what went wrong and, when known,
// on which line.
type Error struct{ Msg string }

// Error is the message.
func (e *Error) Error() string { return e.Msg }

// Run runs code as the body of a function and returns the JSON of what it returns (null for nothing).
func Run(ctx context.Context, env Env, lim Limits, code string) (out json.RawMessage, err error) {
	if err := checkGlobal(env.Global); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, lim.Time)
	defer cancel()
	defer func() {
		if p := recover(); p != nil {
			out, err = nil, &Error{Msg: fmt.Sprintf("the program stopped: %v", p)}
		}
	}()

	prg, err := compile(code)
	if err != nil {
		return nil, err
	}
	vm := goja.New()
	vm.SetMaxCallStackSize(maxCallStack)
	r := &run{ctx: ctx, vm: vm, env: env, lim: lim}
	if err := r.setup(); err != nil {
		return nil, err
	}

	stop := context.AfterFunc(ctx, func() { vm.Interrupt(ctx.Err()) })
	defer stop()
	v, err := vm.RunProgram(prg)
	if err != nil {
		return nil, r.thrown(err)
	}
	p, ok := v.Export().(*goja.Promise)
	if !ok {
		return nil, &Error{Msg: "the program did not run as a function"}
	}
	switch p.State() {
	case goja.PromiseStateRejected:
		return nil, &Error{Msg: r.describe(p.Result())}
	case goja.PromiseStatePending:
		return nil, &Error{Msg: "the program did not finish (nothing here waits: there are no timers)"}
	}
	return r.result(p.Result())
}

// compile wraps code in an async function, so a model that writes await gets what it expects; every
// function is synchronous, so nothing waits on a timer.
func compile(code string) (*goja.Program, error) {
	prg, err := goja.Compile(programFile, "(async function () {"+code+"\n})()", false)
	var se *goja.CompilerSyntaxError
	switch {
	case err == nil:
		return prg, nil
	case errors.As(err, &se):
		line := min(se.File.Position(se.Offset).Line, strings.Count(code, "\n")+1) // past the end: the last line
		return nil, &Error{Msg: fmt.Sprintf("SyntaxError: %s (line %d)", se.Message, line)}
	}
	return nil, &Error{Msg: err.Error()}
}

// thrown is the Error for what stopped the program as it ran.
func (r *run) thrown(err error) *Error {
	var ie *goja.InterruptedError
	var so *goja.StackOverflowError
	var ex *goja.Exception
	switch {
	case errors.As(err, &ie):
		return stopped(r.ctx, r.lim)
	case errors.As(err, &so):
		return &Error{Msg: fmt.Sprintf("RangeError: calls nest more than %d deep (recursion without end?)", maxCallStack)}
	case errors.As(err, &ex):
		return &Error{Msg: r.describe(ex.Value())}
	}
	return &Error{Msg: err.Error()}
}

// result is the program's returned value as JSON, within the result limit.
func (r *run) result(v goja.Value) (json.RawMessage, error) {
	text := "null"
	if v != nil && !goja.IsUndefined(v) {
		s, err := r.stringify(v, r.lim.Result)
		switch {
		case errors.Is(err, errTooBig):
			return nil, overResult(r.lim)
		case errors.Is(err, errStopped):
			return nil, stopped(r.ctx, r.lim)
		case err != nil:
			return nil, &Error{Msg: "the returned value cannot be turned into JSON: " + err.Error()}
		}
		if s != "" { // a function or symbol, which JSON leaves out
			text = s
		}
	}
	if len(text) > r.lim.Result {
		return nil, overResult(r.lim)
	}
	return json.RawMessage(text), nil
}

// overResult is the error for a returned value over the result limit.
func overResult(lim Limits) *Error {
	return &Error{Msg: fmt.Sprintf("the result is over the %d KB limit: return less (only the fields and rows you need)", (lim.Result+1023)/1024)}
}

// stopped is the error for a program its context stopped: out of time, or cancelled.
func stopped(ctx context.Context, lim Limits) *Error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return timedOut(lim)
	}
	return &Error{Msg: "the program was cancelled"}
}

func timedOut(lim Limits) *Error {
	return &Error{Msg: fmt.Sprintf("the program ran out of time (%s): do long work in fewer calls, or across several programs", lim.Time)}
}

// run is one program's state as it runs.
type run struct {
	ctx   context.Context
	vm    *goja.Runtime
	env   Env
	lim   Limits
	calls int
	parse goja.Callable // JSON.parse
	json  goja.Callable // JSON.stringify
}

func (r *run) setup() error {
	j := r.vm.Get("JSON").ToObject(r.vm)
	parse, ok1 := goja.AssertFunction(j.Get("parse"))
	stringify, ok2 := goja.AssertFunction(j.Get("stringify"))
	if !ok1 || !ok2 {
		return &Error{Msg: "JSON is missing"}
	}
	r.parse, r.json = parse, stringify
	return r.vm.Set(r.env.Global, r.vm.NewDynamicObject(&globalObject{r: r, fns: map[string]goja.Value{}}))
}

// globalObject is the Env.Global object: <global>.<name> for every function, batch and help. A name that
// is not a function a program can call still gives a function, which throws why (an action, or a near
// name). A program cannot change it.
type globalObject struct {
	r   *run
	fns map[string]goja.Value
}

func (o *globalObject) Get(key string) goja.Value {
	if f, ok := o.fns[key]; ok {
		return f
	}
	var f goja.Value
	switch key {
	case "batch":
		f = o.r.vm.ToValue(o.r.batch)
	case "help":
		f = o.r.vm.ToValue(o.r.help)
	default:
		f = o.r.vm.ToValue(func(c goja.FunctionCall) goja.Value { return o.r.call(key, c.Argument(0)) })
	}
	o.fns[key] = f
	return f
}

func (o *globalObject) Set(string, goja.Value) bool { return false }

func (o *globalObject) Has(key string) bool {
	return key == "batch" || key == "help" || o.r.env.Lookup(key) == nil
}

func (o *globalObject) Delete(string) bool { return false }

func (o *globalObject) Keys() []string {
	return append(append([]string{}, o.r.env.Names...), "batch", "help")
}

// throw raises msg as a JavaScript Error the program can catch.
func (r *run) throw(msg string) {
	e, err := r.vm.New(r.vm.Get("Error"), r.vm.ToValue(msg))
	if err != nil {
		panic(r.vm.ToValue(msg))
	}
	panic(e)
}

// args is a call's argument object as JSON ({} when none was given).
func (r *run) args(name string, v goja.Value) (json.RawMessage, error) {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return json.RawMessage("{}"), nil
	}
	if o, ok := v.(*goja.Object); !ok || o.ClassName() == "Array" || o.ClassName() == "Function" {
		return nil, fmt.Errorf("%s takes one object of arguments, such as %s.%s({...})", name, r.env.Global, name)
	}
	s, err := r.stringify(v, maxArgs)
	if err == nil && wireBytes(s) > maxArgs { // as the pipe to the server writes it
		err = errTooBig
	}
	switch {
	case errors.Is(err, errTooBig):
		return nil, fmt.Errorf("%s: arguments are over %d MB", name, maxArgs>>20)
	case err != nil:
		return nil, fmt.Errorf("%s: arguments cannot be turned into JSON: %v", name, err)
	}
	return json.RawMessage(s), nil
}

// value is a function's text as a JavaScript value: parsed when it is JSON, else the string.
func (r *run) value(text string) goja.Value {
	if json.Valid([]byte(text)) {
		if v, err := r.parse(goja.Undefined(), r.vm.ToValue(text)); err == nil {
			return v
		}
	}
	return r.vm.ToValue(text)
}

// count takes n calls from the program's allowance.
func (r *run) count(n int) error {
	if r.calls+n > r.lim.Calls {
		return fmt.Errorf("the program would make more than %d calls: split the work across programs", r.lim.Calls)
	}
	r.calls += n
	return nil
}

// call is <global>.<name>(argv): the function's result, or a thrown Error.
func (r *run) call(name string, argv goja.Value) goja.Value {
	if err := r.env.Lookup(name); err != nil {
		r.throw(err.Error())
	}
	args, err := r.args(name, argv)
	if err != nil {
		r.throw(err.Error())
	}
	if err := r.count(1); err != nil {
		r.throw(err.Error())
	}
	text, err := r.env.Call(r.ctx, name, args)
	if err != nil {
		r.throw(err.Error())
	}
	return r.value(text)
}

// job is one call of a batch.
type job struct {
	name string
	args json.RawMessage
	text string
	err  error
}

// batch runs [[name, args], ...] at most Parallel at a time and returns, in order, {ok: result} or
// {error: message} for each.
func (r *run) batch(c goja.FunctionCall) goja.Value {
	jobs := r.jobs(c.Argument(0))
	if err := r.count(len(jobs)); err != nil {
		r.throw(err.Error())
	}

	var wg sync.WaitGroup
	sem := make(chan struct{}, max(1, r.lim.Parallel))
	for i := range jobs {
		j := &jobs[i]
		if j.err != nil {
			continue
		}
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			if j.err = r.ctx.Err(); j.err != nil { // the time ran out while it waited its turn
				return
			}
			j.text, j.err = r.env.Call(r.ctx, j.name, j.args)
		})
	}
	wg.Wait()

	out := make([]any, len(jobs))
	for i, j := range jobs {
		o := r.vm.NewObject()
		if j.err != nil {
			o.Set("error", j.err.Error())
		} else {
			o.Set("ok", r.value(j.text))
		}
		out[i] = o
	}
	return r.vm.NewArray(out...)
}

// jobs reads batch's list of [name, args] pairs; a pair it cannot call carries its error.
func (r *run) jobs(arg goja.Value) []job {
	list, ok := arg.(*goja.Object)
	if !ok || list.ClassName() != "Array" {
		r.throw(fmt.Sprintf(`%[1]s.batch takes a list of [name, args] pairs: %[1]s.batch([[%[2]q, {...}], [%[3]q, {...}]])`, r.env.Global, r.example(0), r.example(1)))
	}
	jobs := make([]job, list.Get("length").ToInteger())
	for i := range jobs {
		pair, ok := list.Get(strconv.Itoa(i)).(*goja.Object)
		if !ok || pair.ClassName() != "Array" {
			r.throw(fmt.Sprintf("%s.batch item %d is not a [name, args] pair", r.env.Global, i))
		}
		name := pair.Get("0")
		if name == nil || goja.IsUndefined(name) {
			r.throw(fmt.Sprintf("%s.batch item %d has no function name", r.env.Global, i))
		}
		j := &jobs[i]
		j.name = name.String()
		if j.err = r.env.Lookup(j.name); j.err == nil {
			j.args, j.err = r.args(j.name, pair.Get("1"))
		}
	}
	return jobs
}

// help is <global>.help(name): the function's help text.
func (r *run) help(c goja.FunctionCall) goja.Value {
	name := c.Argument(0)
	if name == nil || goja.IsUndefined(name) {
		r.throw(fmt.Sprintf(`%[1]s.help takes a function name: %[1]s.help(%[2]q)`, r.env.Global, r.example(0)))
	}
	text, err := r.env.Help(strings.TrimPrefix(name.String(), r.env.Global+"."))
	if err != nil {
		r.throw(err.Error())
	}
	return r.vm.ToValue(text)
}

// example is the i-th function name, for usage hints in its own words ("name" when it has fewer
// functions).
func (r *run) example(i int) string {
	if i < len(r.env.Names) {
		return r.env.Names[i]
	}
	return "name"
}

// globalRe is the shape Env.Global must have: a plain JavaScript identifier.
var globalRe = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)

// checkGlobal refuses a name a program could not use as its global object: not an identifier, a
// reserved word (strict mode, or await inside the async wrapper), or a name the runtime already
// defines (undefined, NaN, Error, globalThis ...), which the object would break or could not replace.
func checkGlobal(name string) error {
	ok := globalRe.MatchString(name) && name != "await"
	if ok {
		_, err := goja.Compile("", `"use strict"; var `+name+`;`, true)
		ok = err == nil && goja.New().Get(name) == nil
	}
	if !ok {
		return &Error{Msg: fmt.Sprintf("codemode: Env.Global %q is not a free JavaScript name such as rf", name)}
	}
	return nil
}

// programFile is the name goja gives the program in stack traces; lineRe finds its line numbers.
const programFile = "program.js"

var lineRe = regexp.MustCompile(`program\.js:(\d+):\d+`)

// describe is what a thrown value says, with the program line it came from when known. A function's
// own error keeps its message as it is.
func (r *run) describe(v goja.Value) string {
	if v == nil {
		return "the program threw nothing"
	}
	o, ok := v.(*goja.Object)
	if !ok {
		return "the program threw " + v.String()
	}
	msg := v.String()
	if m := o.Get("message"); m != nil && !goja.IsUndefined(m) {
		msg = m.String()
		if name := o.Get("name"); name != nil && name.String() != "Error" {
			msg = name.String() + ": " + msg
		}
	}
	if st := o.Get("stack"); st != nil && !goja.IsUndefined(st) {
		if m := lineRe.FindStringSubmatch(st.String()); m != nil {
			msg += " (line " + m[1] + ")"
		}
	}
	return msg
}
