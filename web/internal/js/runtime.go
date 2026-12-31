package js

import (
	"errors"
	"fmt"
	"io"
	"runtime"
	"sync"
	"unsafe"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/interp"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/parser"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Runtime is a JS runtime: a global object and the code running in it.
// It isn't safe for concurrent use, except for Interrupt and
// RequestYield.
//
// A Runtime is one realm of its engine: NewRealm makes another, with its
// own global object and built-ins, sharing the engine's objects, job
// queue and symbols. Each Runtime's methods work in its own realm (a
// function called runs in its own, whichever Runtime calls it).
type Runtime struct {
	rt    *interp.Runtime
	realm int
	sh    *shared
	ref   any // the realm's state: its id isn't reused while r's held
}

// shared is what a runtime's realms have in common.
type shared struct {
	holdJobs    bool // HoldJobs
	holdAll     bool // JobsHeld
	hookMu      sync.Mutex
	onInterrupt []func()      // AddInterruptHook's
	dynamic     *object.Class // NewDynamicObject's
	indexed     *object.Class // NewIndexed's
	overriding  *object.Class // indexed whose names hide the prototypes' (a <form>)
	views       []*Runtime    // each realm's Runtime, by realm id
	hooks       []*realmHooks // each realm's, by realm id
}

// New makes a runtime.
func New() *Runtime { return NewOver(nil) }

// Base is scripts compiled once for every runtime made over it.
type Base = interp.Base

// BaseScript is one of a Base's scripts.
type BaseScript = interp.BaseScript

// NewBase compiles scripts for NewOver: runtimes over it have them from
// CompileShared at once. One that doesn't compile, or can't be shared, is
// left for each runtime to compile.
func NewBase(scripts []BaseScript) *Base { return interp.NewBase(scripts) }

// NewOver is New with b's scripts compiled already (nil: none).
func NewOver(b *Base) *Runtime {
	r := &Runtime{rt: interp.NewOver(b), sh: &shared{}}
	r.sh.views = []*Runtime{r}
	r.rt.Realm.Owner = r
	return r
}

// NewRealm makes a realm of r's engine: a Runtime with its own global
// object and built-ins.
func (r *Runtime) NewRealm() *Runtime {
	id := r.rt.NewRealm()
	v := &Runtime{rt: r.rt, realm: id, sh: r.sh, ref: r.rt.RealmRef(id)}
	for len(r.sh.views) <= id {
		r.sh.views = append(r.sh.views, nil)
	}
	r.sh.views[id] = v
	return v
}

// Retire lets r's realm go once nothing of it is left (its window's
// gone; its functions work while anything has them), dropping its
// hooks. False if it can't now: the first realm, the running one, or
// while code runs (try again when the engine's idle).
func (r *Runtime) Retire() bool {
	if !r.rt.RetireRealm(r.realm) {
		return false
	}
	if r.realm < len(r.sh.hooks) {
		r.sh.hooks[r.realm] = nil
	}
	if r.realm < len(r.sh.views) {
		r.sh.views[r.realm] = nil
	}
	return true
}

// Realm is r's realm's id (0: the engine's first).
func (r *Runtime) Realm() int { return r.realm }

// SameEngine says r and x are realms of one engine (their objects are
// each other's, with no proxies).
func (r *Runtime) SameEngine(x *Runtime) bool { return x != nil && r.rt == x.rt }

// Current is the Runtime of the realm that's running now (r's own when
// none of the engine's code is).
func (r *Runtime) Current() *Runtime {
	if id := r.rt.RealmID(); id < len(r.sh.views) && r.sh.views[id] != nil {
		return r.sh.views[id]
	}
	return r
}

// Caller is the Runtime of the realm whose code called the native
// running now (r if no script is running, or its realm has none).
func (r *Runtime) Caller() *Runtime {
	if id, ok := r.rt.CallerRealm(); ok && id < len(r.sh.views) && r.sh.views[id] != nil {
		return r.sh.views[id]
	}
	return r
}

// Entry is the Runtime of the script or callback the host began with (r if
// none's running).
func (r *Runtime) Entry() *Runtime {
	if id, ok := r.rt.EntryRealm(); ok && id < len(r.sh.views) && r.sh.views[id] != nil {
		return r.sh.views[id]
	}
	return r
}

// RealmOf is the Runtime of the realm o was made in (as far as can be
// told: see interp's ObjectRealm), false if none can be.
func (r *Runtime) RealmOf(o *Object) (*Runtime, bool) {
	if o == nil {
		return nil, false
	}
	id, ok := r.rt.ObjectRealm(o.raw())
	if !ok || id >= len(r.sh.views) || r.sh.views[id] == nil {
		return nil, false
	}
	return r.sh.views[id], true
}

// RealmOver says whether o is a function of a realm that's been let go.
func (r *Runtime) RealmOver(o *Object) bool {
	if o == nil {
		return false
	}
	id, ok := r.rt.ObjectRealm(o.raw())
	return ok && (id >= len(r.sh.views) || r.sh.views[id] == nil)
}

// enter makes r's realm current, and gives what makes the one before
// current again: "defer r.enter()()" at the start of a method.
func (r *Runtime) enter() func() {
	if r.rt.RealmID() == r.realm {
		return noLeave
	}
	prev := r.rt.SwitchRealm(r.realm)
	return func() { r.rt.SwitchRealm(prev) }
}

func noLeave() {}

// foreign says another realm than r's is current: a method then calls
// itself again through inRealm ("if r.foreign() { return inRealm(r, ...) }"),
// keeping the usual path free of a defer (which would stop inlining).
func (r *Runtime) foreign() bool { return r.rt.RealmID() != r.realm }

func inRealm[T any](r *Runtime, f func() T) T {
	defer r.enter()()
	return f()
}

func inRealm2[T, U any](r *Runtime, f func() (T, U)) (T, U) {
	defer r.enter()()
	return f()
}

// Engine is the runtime underneath, for what this API doesn't cover.
func (r *Runtime) Engine() *interp.Runtime { return r.rt }

// runtimeOf is the Runtime for o's engine, in its current realm.
func runtimeOf(o *object.Object) *Runtime { return o.Realm().Owner.(*Runtime).Current() }

// Global is the global object.
func (r *Runtime) Global() *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.Global() })
	}
	return (*Object)(r.rt.Global)
}

// Key is name as a property key.
func (r *Runtime) Key(name string) Key { return Key(r.rt.Atoms.InternString(name)) }

// NewSymbol is a new symbol with description desc.
func (r *Runtime) NewSymbol(desc string) *Symbol {
	return (*Symbol)(r.rt.Atoms.NewSymbol(atom.New(desc)))
}

// NewPrivateSymbol is a new symbol that's never among an object's own
// keys (Reflect.ownKeys, Object.getOwnPropertySymbols, spreading and
// assigning don't see properties keyed by it); proxies pass it to their
// traps like any other.
func (r *Runtime) NewPrivateSymbol(desc string) *Symbol {
	s := r.rt.Atoms.NewSymbol(atom.New(desc))
	s.Private = true
	return (*Symbol)(s)
}

// ---- running scripts

// Program is a compiled script.
type Program struct{ f *compiler.Func }

// Compile compiles a script; a syntax error is an *Exception holding a
// SyntaxError.
func (r *Runtime) Compile(name, src string) (*Program, error) {
	if r.foreign() {
		return inRealm2(r, func() (*Program, error) { return r.Compile(name, src) })
	}
	f, err := r.rt.Compile(name, src)
	if err != nil {
		return nil, r.compileError(err)
	}
	return &Program{f}, nil
}

// CompileAt is Compile for a script whose source starts at line and col
// (from 1) of another (an inline script's, in its page): its errors and
// stacks give positions in that one.
func (r *Runtime) CompileAt(name, src string, line, col int) (*Program, error) {
	if r.foreign() {
		return inRealm2(r, func() (*Program, error) { return r.CompileAt(name, src, line, col) })
	}
	f, err := r.rt.Compile(name, src)
	return r.placed(f, err, line, col)
}

// ParsedScript is a script parsed (ParseScript), to compile in a runtime
// once.
type ParsedScript struct {
	name, src string
	p         *compiler.Parsed
	err       error
}

// ParseScript parses a script, on any goroutine: a long script's parsing
// needn't hold up its runtime's. What's wrong with it is said when it's
// compiled.
func ParseScript(name, src string) (s *ParsedScript) {
	s = &ParsedScript{name: name, src: src}
	defer func() {
		if recover() != nil { // (compiling it does it again, where that's seen to)
			s.p, s.err = nil, nil
		}
	}()
	s.p, s.err = compiler.ParseScript(name, src)
	return s
}

// CompileParsedScript is CompileAt for a parsed script (line 0: it
// isn't in another).
func (r *Runtime) CompileParsedScript(p *ParsedScript, line, col int) (*Program, error) {
	if r.foreign() {
		return inRealm2(r, func() (*Program, error) { return r.CompileParsedScript(p, line, col) })
	}
	f, err := (*compiler.Func)(nil), p.err
	switch {
	case p.p != nil:
		f, err = r.rt.CompileParsed(p.p)
	case err == nil:
		f, err = r.rt.Compile(p.name, p.src)
	}
	return r.placed(f, err, line, col)
}

// placed is a compilation's outcome, as a program of a script that
// starts at line and col of another (line 0: its own).
func (r *Runtime) placed(f *compiler.Func, err error, line, col int) (*Program, error) {
	if line == 0 {
		if err != nil {
			return nil, r.compileError(err)
		}
		return &Program{f}, nil
	}
	if err != nil {
		var pe *parser.Error
		var list parser.ErrorList
		switch {
		case errors.As(err, &list) && len(list) > 0:
			pe = list[0]
		case errors.As(err, &pe):
		}
		if pe != nil && pe.File != nil {
			pe.File.SetStart(line, col)
		}
		return nil, r.compileError(err)
	}
	if f.File != nil {
		f.File.SetStart(line, col)
	}
	return &Program{f}, nil
}

// CompileShared is Compile for a script every realm runs the same (an
// embedder's setup): it's compiled once, by key, for all the runtime's
// realms.
func (r *Runtime) CompileShared(key, name, src string) (*Program, error) {
	if r.foreign() {
		return inRealm2(r, func() (*Program, error) { return r.CompileShared(key, name, src) })
	}
	f, err := r.rt.CompileShared(key, name, src)
	if err != nil {
		return nil, r.compileError(err)
	}
	return &Program{f}, nil
}

// CompiledShared is the names of the scripts given to CompileShared that
// the engine compiled for itself (not its Base's).
func (r *Runtime) CompiledShared() []string { return r.rt.CompiledShared() }

// compileError is err as a SyntaxError, as browsers make one: its
// message the parser's or compiler's alone, its stack where it is.
func (r *Runtime) compileError(err error) *Exception {
	msg, at := err.Error(), ""
	var src func() (string, int, int)
	var pe *parser.Error
	var list parser.ErrorList
	var ce *compiler.SyntaxError
	switch {
	case errors.As(err, &list) && len(list) > 0:
		pe = list[0]
	case errors.As(err, &pe):
	case errors.As(err, &ce):
		msg = ce.Msg
	}
	if pe != nil {
		msg = pe.Message
		if pe.File != nil {
			p := pe.File.Position(pe.Offset)
			src = func() (string, int, int) { return pe.File.Name(), p.Line, p.Column }
			at = fmt.Sprintf("\n    at %s:%d:%d", pe.File.Name(), p.Line, p.Column)
		}
	}
	o := r.rt.NewError("SyntaxError", msg)
	if at != "" {
		o.DefineOwnProperty(r.rt.Atoms.InternString("stack"), object.Property{Value: atom.New("SyntaxError: " + msg + at).Value(), Flags: object.Writable | object.Configurable})
	}
	return &Exception{val: o.Value(), src: src, r: r}
}

// RunProgram runs a compiled script, and then the jobs it queued.
func (r *Runtime) RunProgram(p *Program) (Value, error) {
	if r.foreign() {
		return inRealm2(r, func() (Value, error) { return r.RunProgram(p) })
	}
	v, err := r.rt.Run(p.f)
	if err != nil {
		return Undefined, r.exception(err)
	}
	return Value(v), nil
}

// CompileHandler is Compile for the script making an event handler
// attribute's function, whose code doesn't see the function by its name.
func (r *Runtime) CompileHandler(name, src string) (*Program, error) {
	if r.foreign() {
		return inRealm2(r, func() (*Program, error) { return r.CompileHandler(name, src) })
	}
	f, err := r.rt.CompileHandler(name, src)
	if err != nil {
		return nil, r.compileError(err)
	}
	return &Program{f}, nil
}

// RunScript compiles and runs a script, and then the jobs it queued.
func (r *Runtime) RunScript(name, src string) (Value, error) {
	if r.foreign() {
		return inRealm2(r, func() (Value, error) { return r.RunScript(name, src) })
	}
	p, err := r.Compile(name, src)
	if err != nil {
		return Undefined, err
	}
	return r.RunProgram(p)
}

// RunJobs runs the queued jobs (promise reactions) till there are none.
func (r *Runtime) RunJobs() error {
	if err := r.rt.RunJobs(); err != nil {
		return r.exception(err)
	}
	return nil
}

// PendingJobs is how many jobs (promise reactions) are queued: those a
// stop (Interrupt) left, to be run after it.
func (r *Runtime) PendingJobs() int { return r.rt.PendingJobs() }

// DropJobs drops the queued jobs.
func (r *Runtime) DropJobs() { r.rt.DropJobs() }

// Interrupt stops the running script (an uncatchable exception: the
// error its run returns says Interrupted). It may be called from any
// goroutine; the flag stays set till ClearInterrupt.
func (r *Runtime) Interrupt() {
	r.rt.Interrupt()
	r.sh.hookMu.Lock()
	hooks := r.sh.onInterrupt
	r.sh.hookMu.Unlock()
	for _, f := range hooks {
		f()
	}
}

// AddInterruptHook has f called (on Interrupt's goroutine) when the
// runtime's interrupted: for what runs outside it, such as WebAssembly,
// to stop too.
func (r *Runtime) AddInterruptHook(f func()) {
	r.sh.hookMu.Lock()
	r.sh.onInterrupt = append(r.sh.onInterrupt, f)
	r.sh.hookMu.Unlock()
}

// ClearInterrupt clears Interrupt's flag.
func (r *Runtime) ClearInterrupt() { r.rt.ClearInterrupt() }

// SetYield sets f to be called between instructions after RequestYield.
func (r *Runtime) SetYield(f func()) {
	r.hooks().yield = f
	r.rt.SetYield(r.sh.dispatchYield)
}

// RequestYield asks for the yield function soon; any goroutine may.
func (r *Runtime) RequestYield() { r.rt.RequestYield() }

// SetThrowHook has f told of every exception as it's thrown, caught or
// not. f must not call into r.
func (r *Runtime) SetThrowHook(f func(v Value)) {
	r.hooks().throw = f
	if !r.sh.any(func(h *realmHooks) bool { return h.throw != nil }) {
		r.rt.SetThrowHook(nil) // (none: the engine needn't stop to tell)
		return
	}
	r.rt.SetThrowHook(func(v value.Value) {
		if h := r.sh.pick(r.rt.RealmID(), func(h *realmHooks) bool { return h.throw != nil }); h != nil {
			h.throw(Value(v))
		}
	})
}

// RejectionOp is what a rejection tracker is told.
type RejectionOp = interp.RejectionOp

const (
	RejectionReject = interp.RejectionReject // rejected with no handler
	RejectionHandle = interp.RejectionHandle // a handler was added after
)

// SetRejectionTracker sets HostPromiseRejectionTracker.
func (r *Runtime) SetRejectionTracker(f func(p *Object, op RejectionOp)) {
	r.hooks().reject = f
	r.rt.SetRejectionTracker(func(p value.Value, op interp.RejectionOp) {
		o := object.Of(p)
		id, ok := r.rt.ObjectRealm(o) // the promise's realm's window hears of it
		if !ok {
			id = r.rt.RealmID()
		}
		if h := r.sh.pick(id, func(h *realmHooks) bool { return h.reject != nil }); h != nil {
			h.reject((*Object)(o), op)
		}
	})
}

// SetFinalizationScheduler sets how FinalizationRegistry callbacks run:
// schedule is called on another goroutine with a job to run on r's.
func (r *Runtime) SetFinalizationScheduler(schedule func(job func() error)) {
	r.hooks().fin = func(job func() error) {
		schedule(func() error {
			if err := job(); err != nil {
				return r.exception(err)
			}
			return nil
		})
	}
	r.rt.SetFinalizationScheduler(func(job func() error) {
		if h := r.sh.pick(r.rt.RealmID(), func(h *realmHooks) bool { return h.fin != nil }); h != nil {
			h.fin(job)
		}
	})
}

// MarkBuiltin says the functions of scripts compiled with this name
// print as native code.
func (r *Runtime) MarkBuiltin(name string) { r.rt.MarkBuiltin(name) }

// IsBuiltin says whether name is a script MarkBuiltin marked.
func (r *Runtime) IsBuiltin(name string) bool { return r.rt.IsBuiltin(name) }

// CalledByBuiltin says whether what called the native function running is
// one of the built-in scripts.
func (r *Runtime) CalledByBuiltin() bool { return r.rt.CalledByBuiltin() }

// IsBuiltinFunction says whether v is a function a script MarkBuiltin
// marked defines.
func (r *Runtime) IsBuiltinFunction(v Value) bool { return r.rt.IsBuiltinFunction(v.raw()) }

// HoldJobs says whether a call that throws leaves the promise jobs waiting
// (for RunJobs, once the exception's been reported, as browsers do) rather
// than running them before it returns. It returns what it was.
func (r *Runtime) HoldJobs(on bool) bool {
	was := r.sh.holdJobs
	r.sh.holdJobs = on
	return was
}

// JobsHeld runs f, whose calls leave all promise jobs waiting.
func (r *Runtime) JobsHeld(f func()) {
	was := r.sh.holdAll
	r.sh.holdAll = true
	defer func() { r.sh.holdAll = was }()
	f()
}

// Checkpoint runs the jobs queued if no script of the page's is running,
// only the embedder's (which has just called one of the page's
// functions, as a browser itself does).
func (r *Runtime) Checkpoint() {
	if r.rt.PendingJobs() > 0 && !r.rt.InJobs() && !r.sh.holdAll && r.rt.Running() && r.rt.OnlyBuiltins() {
		r.rt.RunJobs() // (an interruption stops what's running, too)
	}
}

// Running says whether script is.
func (r *Runtime) Running() bool { return r.rt.Running() }

// ExceptionOf is v as an exception, as if it had been thrown.
func (r *Runtime) ExceptionOf(v Value) *Exception { return &Exception{val: v.raw(), r: r} }

// NativizeBuiltins makes the builtin scripts' functions on interfaces'
// prototypes (and their statics, and global functions) as natives are:
// not constructors, without prototype properties. It's for once the
// builtin scripts have run.
func (r *Runtime) NativizeBuiltins() {
	if r.foreign() {
		defer r.enter()()
	}
	r.rt.NativizeBuiltins()
}

// StackFrame is a script frame on the call stack.
type StackFrame = interp.StackFrame

// CaptureStack is the script frames on the call stack, the innermost
// first (at most max; all if max <= 0).
func (r *Runtime) CaptureStack(max int) []StackFrame {
	if r.foreign() {
		return inRealm(r, func() []StackFrame { return r.CaptureStack(max) })
	}
	return r.rt.CaptureStack(max)
}

// ---- exceptions

// Exception is a thrown JS value, as a Go error.
type Exception struct {
	val         value.Value
	stack       string
	interrupted bool
	at          []StackFrame // an interrupt's frames
	src         func() (string, int, int)
	r           *Runtime
}

// Value is what was thrown.
func (e *Exception) Value() Value { return Value(e.val) }

// Interrupted reports whether it's Interrupt's.
func (e *Exception) Interrupted() bool { return e.interrupted }

// StackOverflow reports whether it's the engine's, for too deep a stack.
func (e *Exception) StackOverflow() bool { return interp.StackOverflow(e.val) }

// Error is the exception as an uncaught one's message ("TypeError: x is
// not a function").
func (e *Exception) Error() string {
	if e.interrupted {
		return "interrupted"
	}
	if o := object.Of(e.val); o != nil && e.r != nil && e.r.rt.IsError(e.val) {
		if s := e.r.rt.Stack(e.val); s != "" {
			if i := indexNL(s); i >= 0 {
				return s[:i]
			}
			return s
		}
	}
	if e.r != nil {
		if s := e.r.thrownObject(e.val); s != "" {
			return s
		}
		return e.r.rt.Describe(e.val)
	}
	if s := atom.StringOf(e.val); s != nil {
		return s.String()
	}
	return "exception"
}

// thrownObject is a thrown object that isn't an Error, as consoles show
// one: its name (or its constructor's) and its message, when it has a
// message ("" if not). Only data properties are read: no getter runs.
func (r *Runtime) thrownObject(v value.Value) string {
	o := object.Of(v)
	if o == nil {
		return ""
	}
	str := func(name string) string {
		k := r.rt.Atoms.InternString(name)
		for x, depth := o, 0; x != nil && depth < 32; x, depth = x.Proto(), depth+1 {
			if p, ok := x.OrdinaryGetOwnProperty(k); ok {
				if p.IsAccessor() {
					return ""
				}
				if s := atom.StringOf(p.Value); s != nil {
					return s.String()
				}
				if f := object.Of(p.Value); f != nil && name == "constructor" {
					if np, ok := f.OrdinaryGetOwnProperty(r.rt.Atoms.InternString("name")); ok && !np.IsAccessor() {
						if s := atom.StringOf(np.Value); s != nil {
							return s.String()
						}
					}
				}
				return ""
			}
		}
		return ""
	}
	msg := str("message")
	if msg == "" {
		return ""
	}
	label := str("name")
	if label == "" {
		label = str("constructor")
	}
	if label == "" {
		label = "Object"
	}
	return label + ": " + msg
}

func indexNL(s string) int {
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			return i
		}
	}
	return -1
}

// Frames are the script frames the thrown error was made in, the
// innermost first (nil if it isn't an error); an interrupt's are where
// the script was when it was stopped.
func (e *Exception) Frames() []StackFrame {
	if e.interrupted {
		return e.at
	}
	if e.r == nil {
		return nil
	}
	return e.r.rt.ErrorFrames(e.val)
}

// Thrown is where it was thrown (or, a script that didn't parse, where it
// doesn't): the script's name ("" if that's not known, or eval's code),
// the line and the column (0 if not known).
func (e *Exception) Thrown() (file string, line, col int) {
	if e.src == nil {
		return "", 0, 0
	}
	return e.src()
}

// Stack is the thrown error's stack ("" if it isn't an error).
func (e *Exception) Stack() string {
	if e.stack == "" && e.r != nil {
		e.stack = e.r.rt.Stack(e.val)
	}
	return e.stack
}

// exception is an error from the engine as an *Exception (others as
// they are).
func (r *Runtime) exception(err error) error {
	var ie *interp.Error
	if errors.As(err, &ie) {
		return &Exception{val: ie.Value, interrupted: ie.Interrupted(), at: ie.At(), src: ie.Thrown, r: r}
	}
	return err
}

// As has the engine find what e is of, given it back by a module loader.
func (e *Exception) As(target any) bool {
	if t, ok := target.(**interp.Error); ok {
		*t = &interp.Error{Value: e.val}
		return true
	}
	return false
}

func (r *Runtime) exceptionOf(th *interp.Throw) *Exception {
	return &Exception{val: th.Value, interrupted: th.Uncatchable(), at: th.At(), src: r.rt.ThrownBy(th), r: r}
}

// Throw throws v (from a native function: it panics).
func (r *Runtime) Throw(v Value) { panic(&Exception{val: v.raw(), r: r}) }

// NewError is a new error of a built-in kind ("Error", "TypeError",
// "RangeError"...) with a message.
func (r *Runtime) NewError(kind, msg string) *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.NewError(kind, msg) })
	}
	return (*Object)(r.rt.NewError(kind, msg))
}

// Error is an exception holding a new error of kind, for a native
// function to panic with.
func (r *Runtime) Error(kind, format string, args ...any) *Exception {
	if r.foreign() {
		return inRealm(r, func() *Exception { return r.Error(kind, format, args...) })
	}
	if len(args) > 0 {
		format = fmt.Sprintf(format, args...)
	}
	return &Exception{val: r.rt.NewError(kind, r.rt.WithHostPrefix(format)).Value(), r: r}
}

// SetIDL makes host function fn a web API's binding: its length the IDL
// operation's required arguments, calls with fewer refused (a TypeError,
// as Blink's), and its errors saying what failed: method's start for a
// call ("Failed to execute 'm' on 'I': "), ctor's for a construction
// ("Failed to construct 'I': "). False if fn isn't a host function or is
// one already.
// A promise-returning one's (promise) rejects its promise instead.
// A window's function (window) refuses a primitive receiver ("Illegal
// invocation").
func (r *Runtime) SetIDL(fn *Object, method, ctor string, required int, promise bool, recv Receiver) bool {
	if fn == nil {
		return false
	}
	return r.rt.SetIDL((*object.Object)(fn), method, ctor, required, promise, recv)
}

// FixGlobalProto has the global object and its prototypes keep the
// prototypes they have.
func (r *Runtime) FixGlobalProto() { r.rt.FixGlobalProto() }

// FinishScope makes the members a worker's scope script gave the global
// object and its prototypes as a browser's are, once it's run.
func (r *Runtime) FinishScope() { r.rt.FinishScope() }

// OnlyNew has binding fn (SetIDL's), an interface's constructor, refuse
// to be called without new by a page, saying msg.
func (r *Runtime) OnlyNew(fn *Object, msg string) { r.rt.OnlyNew(fn.raw(), msg) }

// Receiver is what a binding (SetIDL) takes as its this.
type Receiver = interp.Receiver

const (
	AnyReceiver      = interp.AnyReceiver
	WindowReceiver   = interp.WindowReceiver
	PlatformReceiver = interp.PlatformReceiver
	TargetReceiver   = interp.TargetReceiver
)

// IsWindow reports whether v is a window (or a worker's scope), or a
// proxy of one (SetWindow).
func IsWindow(v Value) bool { return object.IsWindow(v.raw()) }

// TakeAnyReceiver has fns, native attributes of the window's, called
// whatever their receiver, which they see to themselves.
func (r *Runtime) TakeAnyReceiver(fns ...*Object) {
	for _, f := range fns {
		interp.TakeAnyReceiver(f.raw())
	}
}

// IsPlatform reports whether v is an object of a web API's interface (it
// inherits from an interface's prototype, and isn't one itself).
func IsPlatform(v Value) bool { return object.IsPlatform(v.raw()) }

// CloneFunction is a new function doing what host function (or builtin
// script function) fn does, with its name and length (nil if it's bound
// or a binding).
func (r *Runtime) CloneFunction(fn *Object) *Object {
	if fn == nil {
		return nil
	}
	return (*Object)(r.rt.CloneFunction((*object.Object)(fn)))
}

// WithHostPrefix is msg as an error made now by host code says it: the
// running binding's "Failed to execute 'm' on 'I': " first, unless it
// says what failed already (or script runs above the binding).
func (r *Runtime) WithHostPrefix(msg string) string { return r.rt.WithHostPrefix(msg) }

// TypeError is an exception holding a new TypeError, to panic with.
func (r *Runtime) TypeError(format string, args ...any) *Exception {
	if r.foreign() {
		return inRealm(r, func() *Exception { return r.TypeError(format, args...) })
	}
	return r.Error("TypeError", format, args...)
}

// RangeError is an exception holding a new RangeError, to panic with.
func (r *Runtime) RangeError(format string, args ...any) *Exception {
	if r.foreign() {
		return inRealm(r, func() *Exception { return r.RangeError(format, args...) })
	}
	return r.Error("RangeError", format, args...)
}

// Try runs f, catching the exception it throws (as a native function
// would see it: an *Exception panic).
func (r *Runtime) Try(f func()) (err *Exception) {
	if r.foreign() {
		return inRealm(r, func() *Exception { return r.Try(f) })
	}
	defer func() {
		if x := recover(); x != nil {
			if e, ok := x.(*Exception); ok {
				err = e
				return
			}
			panic(x)
		}
	}()
	f()
	return nil
}

// must panics with th's exception if there is one.
func (r *Runtime) must(th *interp.Throw) {
	if th != nil {
		panic(r.exceptionOf(th))
	}
}

// ---- native functions

// Func is a function written in Go. A throw is a panic with an
// *Exception (Runtime.Throw, TypeError...), or the *Object or Value to
// throw; a Go error (not a runtime error, which stays a panic) throws an
// Error with its message. What it returns is the call's result (for a
// constructor, its object).
type Func func(c Call) Value

// Call is a native function's call.
type Call struct {
	r    *Runtime
	This Value
	Args []Value
	// NewTarget is new.target in a constructor's call (nil: called
	// without new).
	NewTarget *Object
}

// Runtime is the call's runtime.
func (c Call) Runtime() *Runtime { return c.r }

// Arg is the i'th argument (undefined if there are fewer).
func (c Call) Arg(i int) Value {
	if i < len(c.Args) {
		return c.Args[i]
	}
	return Undefined
}

// Len is how many arguments there are.
func (c Call) Len() int { return len(c.Args) }

func values(args []value.Value) []Value {
	return unsafe.Slice((*Value)(unsafe.Pointer(unsafe.SliceData(args))), len(args))
}

func raws(args []Value) []value.Value {
	return unsafe.Slice((*value.Value)(unsafe.Pointer(unsafe.SliceData(args))), len(args))
}

// caught turns a native function's panic into a throw.
func (r *Runtime) caught(x any) *interp.Throw {
	if e, ok := x.(*Exception); ok {
		if e.interrupted {
			return interp.Uncatchable()
		}
		return &interp.Throw{Value: e.val, From: e.src}
	}
	switch v := x.(type) {
	case *Object:
		return &interp.Throw{Value: v.raw().Value()}
	case Value:
		return &interp.Throw{Value: v.raw()}
	case runtime.Error:
	case error:
		return &interp.Throw{Value: r.NewError("Error", v.Error()).raw().Value()}
	}
	panic(x)
}

func (r *Runtime) native(f Func) interp.Native {
	return func(_ *interp.Runtime, this value.Value, args []value.Value) (ret value.Value, th *interp.Throw) {
		defer func() {
			if x := recover(); x != nil {
				ret, th = value.Undefined, r.caught(x)
			}
		}()
		return f(Call{r: r, This: Value(this), Args: values(args)}).raw(), nil
	}
}

// NewFunction is a function written in Go (not a constructor).
func (r *Runtime) NewFunction(name string, length int, f Func) *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.NewFunction(name, length, f) })
	}
	fn := r.rt.NewNative(name, length, r.native(f))
	fn.MarkAPI()
	return (*Object)(&fn.Object)
}

// NewConstructor is a constructor written in Go: f is called with
// NewTarget set and This a new object whose prototype is NewTarget's
// prototype property (proto by default), and returns the object made.
// Called without new, f is called with NewTarget nil (call may then
// throw). proto, when set, becomes its prototype property.
func (r *Runtime) NewConstructor(name string, length int, f Func, proto *Object) *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.NewConstructor(name, length, f, proto) })
	}
	var self *object.Object
	ctor := func(_ *interp.Runtime, args []value.Value, nt *object.Object) (ret value.Value, th *interp.Throw) {
		defer func() {
			if x := recover(); x != nil {
				ret, th = value.Undefined, r.caught(x)
			}
		}()
		def := (*object.Object)(proto)
		if def == nil && self != nil {
			// (its prototype property, set after: an interface's)
			if p, ok := self.GetOwnProperty(r.rt.Atoms.InternString("prototype")); ok && p.Flags&object.Writable == 0 {
				def = object.Of(p.Value)
			}
		}
		if def == nil {
			def = r.rt.ObjectProto
		}
		o, th := r.rt.OrdinaryCreate(nt, def)
		if th != nil {
			return value.Undefined, th
		}
		v := f(Call{r: r, This: Value(o.Value()), Args: values(args), NewTarget: (*Object)(nt)})
		if !v.IsObject() {
			v = Value(o.Value())
		}
		return v.raw(), nil
	}
	if proto != nil && name != "" {
		r.rt.RegisterHostProto(name, (*object.Object)(proto))
	}
	fn := r.rt.NewNativeCtor(name, length, r.native(f), ctor, (*object.Object)(proto))
	fn.MarkAPI()
	self = &fn.Object
	return (*Object)(self)
}

// RegisterInterface records proto as the prototype of the interface
// name in r's realm: a constructor's fallback prototype, when
// new.target's prototype property isn't an object, is the same
// interface's in new.target's realm (as Web IDL has it).
func (r *Runtime) RegisterInterface(name string, proto *Object) {
	if r.foreign() {
		inRealm(r, func() struct{} { r.RegisterInterface(name, proto); return struct{}{} })
		return
	}
	r.rt.RegisterHostProto(name, proto.raw())
}

// Call calls fn (a function) with this and args, and runs the jobs it
// queued if no other script is running.
func (r *Runtime) Call(fn Value, this Value, args ...Value) (Value, error) {
	if r.foreign() {
		return inRealm2(r, func() (Value, error) { return r.Call(fn, this, args...) })
	}
	if !fn.IsFunction() {
		return Undefined, r.TypeError("%s is not a function", r.rt.Describe(fn.raw()))
	}
	outer := !r.rt.Running()
	v, th := r.rt.Call(fn.raw(), this.raw(), raws(args))
	if th != nil {
		ex := r.exceptionOf(th) // (where it was thrown is known till the next one is)
		if outer && !r.sh.holdJobs && !r.sh.holdAll {
			r.rt.RunJobs()
		}
		return Undefined, ex
	}
	if outer && !r.sh.holdAll {
		if err := r.RunJobs(); err != nil {
			return Value(v), err
		}
	}
	return Value(v), nil
}

// Construct is new fn(...args).
func (r *Runtime) Construct(fn Value, args ...Value) (*Object, error) {
	if r.foreign() {
		return inRealm2(r, func() (*Object, error) { return r.Construct(fn, args...) })
	}
	if !interp.IsConstructor(fn.raw()) {
		return nil, r.TypeError("%s is not a constructor", r.rt.Describe(fn.raw()))
	}
	outer := !r.rt.Running()
	v, th := r.rt.Construct(fn.raw(), raws(args), nil)
	if th != nil {
		if outer && !r.sh.holdJobs && !r.sh.holdAll {
			r.rt.RunJobs()
		}
		return nil, r.exceptionOf(th)
	}
	if outer && !r.sh.holdAll {
		if err := r.RunJobs(); err != nil {
			return (*Object)(object.Of(v)), err
		}
	}
	return (*Object)(object.Of(v)), nil
}

// StartProfile starts profiling JS code in every runtime (a sample
// every 10ms of each one running), writing pprof's format to w when
// StopProfile is called; an error if a profile is being taken.
func StartProfile(w io.Writer) error { return interp.StartProfile(w) }

// StopProfile stops the profile and writes it.
func StopProfile() { interp.StopProfile() }
