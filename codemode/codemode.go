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

// wireBytes is how many bytes the JSON text takes in a message: encoding/json writes <, > and & as
// \u003c and the like, and U+2028 and U+2029 as \u2028 and \u2029; everything else as it is (UTF-8).
func wireBytes(text string) int {
	size := len(text)
	for _, character := range text {
		switch character {
		case '<', '>', '&':
			size += 5
		case '\u2028', '\u2029':
			size += 3
		}
	}

	return size
}

// Error is a program that did not run to the end: its message says what went wrong and, when known,
// on which line.
type Error struct{ Msg string }

// Error is the message.
func (e *Error) Error() string { return e.Msg }

// Run runs code as the body of a function and returns the JSON of what it returns (null for nothing).
func Run(ctx context.Context, env Env, limits Limits, code string) (out json.RawMessage, err error) {
	if err := checkGlobal(env.Global); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, limits.Time)
	defer cancel()
	defer func() {
		if recovered := recover(); recovered != nil {
			out, err = nil, &Error{Msg: fmt.Sprintf("the program stopped: %v", recovered)}
		}
	}()

	program, err := compile(code)
	if err != nil {
		return nil, err
	}

	vm := goja.New()
	vm.SetMaxCallStackSize(maxCallStack)

	state := &run{ctx: ctx, vm: vm, env: env, limits: limits}
	if err := state.setup(); err != nil {
		return nil, err
	}

	stop := context.AfterFunc(ctx, func() { vm.Interrupt(ctx.Err()) })
	defer stop()

	value, err := vm.RunProgram(program)
	if err != nil {
		return nil, state.thrown(err)
	}

	promise, ok := value.Export().(*goja.Promise)
	if !ok {
		return nil, &Error{Msg: "the program did not run as a function"}
	}

	switch promise.State() {
	case goja.PromiseStateRejected:
		return nil, &Error{Msg: state.describe(promise.Result())}
	case goja.PromiseStatePending:
		return nil, &Error{Msg: "the program did not finish (nothing here waits: there are no timers)"}
	}

	return state.result(promise.Result())
}

// compile wraps code in an async function, so a model that writes await gets what it expects; every
// function is synchronous, so nothing waits on a timer.
func compile(code string) (*goja.Program, error) {
	program, err := goja.Compile(programFile, "(async function () {"+code+"\n})()", false)

	var syntaxError *goja.CompilerSyntaxError
	switch {
	case err == nil:
		return program, nil
	case errors.As(err, &syntaxError):
		line := min(syntaxError.File.Position(syntaxError.Offset).Line, strings.Count(code, "\n")+1) // past the end: the last line
		return nil, &Error{Msg: fmt.Sprintf("SyntaxError: %s (line %d)", syntaxError.Message, line)}
	}

	return nil, &Error{Msg: err.Error()}
}

// thrown is the Error for what stopped the program as it ran.
func (r *run) thrown(err error) *Error {
	var (
		interrupted *goja.InterruptedError
		overflow    *goja.StackOverflowError
		exception   *goja.Exception
	)
	switch {
	case errors.As(err, &interrupted):
		return stopped(r.ctx, r.limits)
	case errors.As(err, &overflow):
		return &Error{Msg: fmt.Sprintf("RangeError: calls nest more than %d deep (recursion without end?)", maxCallStack)}
	case errors.As(err, &exception):
		return &Error{Msg: r.describe(exception.Value())}
	}

	return &Error{Msg: err.Error()}
}

// result is the program's returned value as JSON, within the result limit.
func (r *run) result(value goja.Value) (json.RawMessage, error) {
	text := "null"

	if value != nil && !goja.IsUndefined(value) {
		stringified, err := r.stringify(value, r.limits.Result)
		switch {
		case errors.Is(err, errTooBig):
			return nil, overResult(r.limits)
		case errors.Is(err, errStopped):
			return nil, stopped(r.ctx, r.limits)
		case err != nil:
			return nil, &Error{Msg: "the returned value cannot be turned into JSON: " + err.Error()}
		}

		if stringified != "" { // a function or symbol, which JSON leaves out
			text = stringified
		}
	}

	if len(text) > r.limits.Result {
		return nil, overResult(r.limits)
	}

	return json.RawMessage(text), nil
}

// overResult is the error for a returned value over the result limit.
func overResult(limits Limits) *Error {
	return &Error{Msg: fmt.Sprintf("the result is over the %d KB limit: return less (only the fields and rows you need)", (limits.Result+1023)/1024)}
}

// stopped is the error for a program its context stopped: out of time, or cancelled.
func stopped(ctx context.Context, limits Limits) *Error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return timedOut(limits)
	}

	return &Error{Msg: "the program was cancelled"}
}

func timedOut(limits Limits) *Error {
	return &Error{Msg: fmt.Sprintf("the program ran out of time (%s): do long work in fewer calls, or across several programs", limits.Time)}
}

// run is one program's state as it runs.
type run struct {
	ctx    context.Context
	vm     *goja.Runtime
	env    Env
	limits Limits
	calls  int
	parse  goja.Callable // JSON.parse
	json   goja.Callable // JSON.stringify
}

func (r *run) setup() error {
	jsonObject := r.vm.Get("JSON").ToObject(r.vm)
	parse, parseOK := goja.AssertFunction(jsonObject.Get("parse"))

	stringify, stringifyOK := goja.AssertFunction(jsonObject.Get("stringify"))
	if !parseOK || !stringifyOK {
		return &Error{Msg: "JSON is missing"}
	}

	r.parse, r.json = parse, stringify

	return r.vm.Set(r.env.Global, r.vm.NewDynamicObject(&globalObject{run: r, functions: map[string]goja.Value{}}))
}

// globalObject is the Env.Global object: <global>.<name> for every function, batch and help. A name that
// is not a function a program can call still gives a function, which throws why (an action, or a near
// name). A program cannot change it.
type globalObject struct {
	run       *run
	functions map[string]goja.Value
}

func (o *globalObject) Get(key string) goja.Value {
	if function, ok := o.functions[key]; ok {
		return function
	}

	var function goja.Value

	switch key {
	case "batch":
		function = o.run.vm.ToValue(o.run.batch)
	case "help":
		function = o.run.vm.ToValue(o.run.help)
	default:
		function = o.run.vm.ToValue(func(call goja.FunctionCall) goja.Value { return o.run.call(key, call.Argument(0)) })
	}

	o.functions[key] = function

	return function
}

func (o *globalObject) Set(string, goja.Value) bool { return false }

func (o *globalObject) Has(key string) bool {
	return key == "batch" || key == "help" || o.run.env.Lookup(key) == nil
}

func (o *globalObject) Delete(string) bool { return false }

func (o *globalObject) Keys() []string {
	return append(append([]string{}, o.run.env.Names...), "batch", "help")
}

// throw raises message as a JavaScript Error the program can catch.
func (r *run) throw(message string) {
	thrown, err := r.vm.New(r.vm.Get("Error"), r.vm.ToValue(message))
	if err != nil {
		panic(r.vm.ToValue(message))
	}

	panic(thrown)
}

// args is a call's argument object as JSON ({} when none was given).
func (r *run) args(name string, value goja.Value) (json.RawMessage, error) {
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return json.RawMessage("{}"), nil
	}

	if object, ok := value.(*goja.Object); !ok || object.ClassName() == "Array" || object.ClassName() == "Function" {
		return nil, fmt.Errorf("%s takes one object of arguments, such as %s.%s({...})", name, r.env.Global, name)
	}

	text, err := r.stringify(value, maxArgs)
	if err == nil && wireBytes(text) > maxArgs { // as the pipe to the server writes it
		err = errTooBig
	}

	switch {
	case errors.Is(err, errTooBig):
		return nil, fmt.Errorf("%s: arguments are over %d MB", name, maxArgs>>20)
	case err != nil:
		return nil, fmt.Errorf("%s: arguments cannot be turned into JSON: %v", name, err)
	}

	return json.RawMessage(text), nil
}

// value is a function's text as a JavaScript value: parsed when it is JSON, else the string.
func (r *run) value(text string) goja.Value {
	if json.Valid([]byte(text)) {
		if value, err := r.parse(goja.Undefined(), r.vm.ToValue(text)); err == nil {
			return value
		}
	}

	return r.vm.ToValue(text)
}

// count takes that many calls from the program's allowance.
func (r *run) count(calls int) error {
	if r.calls+calls > r.limits.Calls {
		return fmt.Errorf("the program would make more than %d calls: split the work across programs", r.limits.Calls)
	}

	r.calls += calls

	return nil
}

// call is <global>.<name>(argument): the function's result, or a thrown Error.
func (r *run) call(name string, argument goja.Value) goja.Value {
	if err := r.env.Lookup(name); err != nil {
		r.throw(err.Error())
	}

	args, err := r.args(name, argument)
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
func (r *run) batch(call goja.FunctionCall) goja.Value {
	jobs := r.jobs(call.Argument(0))
	if err := r.count(len(jobs)); err != nil {
		r.throw(err.Error())
	}

	var waitGroup sync.WaitGroup

	slots := make(chan struct{}, max(1, r.limits.Parallel))

	for i := range jobs {
		job := &jobs[i]
		if job.err != nil {
			continue
		}

		waitGroup.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()

			if job.err = r.ctx.Err(); job.err != nil { // the time ran out while it waited its turn
				return
			}

			job.text, job.err = r.env.Call(r.ctx, job.name, job.args)
		})
	}

	waitGroup.Wait()

	out := make([]any, len(jobs))
	for i, job := range jobs {
		object := r.vm.NewObject()
		if job.err != nil {
			object.Set("error", job.err.Error())
		} else {
			object.Set("ok", r.value(job.text))
		}

		out[i] = object
	}

	return r.vm.NewArray(out...)
}

// jobs reads batch's list of [name, args] pairs; a pair it cannot call carries its error.
func (r *run) jobs(argument goja.Value) []job {
	list, ok := argument.(*goja.Object)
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

		job := &jobs[i]

		job.name = name.String()
		if job.err = r.env.Lookup(job.name); job.err == nil {
			job.args, job.err = r.args(job.name, pair.Get("1"))
		}
	}

	return jobs
}

// help is <global>.help(name): the function's help text.
func (r *run) help(call goja.FunctionCall) goja.Value {
	name := call.Argument(0)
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

// globalPattern is the shape Env.Global must have: a plain JavaScript identifier.
var globalPattern = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)

// checkGlobal refuses a name a program could not use as its global object: not an identifier, a
// reserved word (strict mode, or await inside the async wrapper), or a name the runtime already
// defines (undefined, NaN, Error, globalThis ...), which the object would break or could not replace.
func checkGlobal(name string) error {
	ok := globalPattern.MatchString(name) && name != "await"
	if ok {
		_, err := goja.Compile("", `"use strict"; var `+name+`;`, true)
		ok = err == nil && goja.New().Get(name) == nil
	}

	if !ok {
		return &Error{Msg: fmt.Sprintf("codemode: Env.Global %q is not a free JavaScript name such as rf", name)}
	}

	return nil
}

// programFile is the name goja gives the program in stack traces; linePattern finds its line numbers.
const programFile = "program.js"

var linePattern = regexp.MustCompile(`program\.js:(\d+):\d+`)

// describe is what a thrown value says, with the program line it came from when known. A function's
// own error keeps its message as it is.
func (r *run) describe(value goja.Value) string {
	if value == nil {
		return "the program threw nothing"
	}

	object, ok := value.(*goja.Object)
	if !ok {
		return "the program threw " + value.String()
	}

	message := value.String()
	if messageValue := object.Get("message"); messageValue != nil && !goja.IsUndefined(messageValue) {
		message = messageValue.String()
		if name := object.Get("name"); name != nil && name.String() != "Error" {
			message = name.String() + ": " + message
		}
	}

	if stack := object.Get("stack"); stack != nil && !goja.IsUndefined(stack) {
		if match := linePattern.FindStringSubmatch(stack.String()); match != nil {
			message += " (line " + match[1] + ")"
		}
	}

	return message
}
