// Package interp is the new engine's runtime and tier-0 interpreter:
// it runs the register bytecode web/internal/js/compiler makes, on the
// values and objects of js/value, js/atom and js/object.
//
// A Runtime belongs to one goroutine at a time. JS exceptions are
// *Throw results, never panics.
package interp

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"
	"weak"

	"golang.org/x/text/collate"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Throw is a thrown JS value on its way out.
type Throw struct {
	Value       value.Value
	uncatchable bool         // an interrupt: no handler catches it
	told        bool         // the throw hook has been told of it
	at          []StackFrame // an interrupt's: where the script was
	// From is where it was thrown, for one that came through native code
	// from another run (or is of a script that didn't parse).
	From func() (file string, line, col int)
}

// interruptThrow is the uncatchable throw that stops a script Interrupt
// stopped, with where it was (out of the run loop: it's rare).
//
//go:noinline
func (rt *Runtime) interruptThrow() *Throw {
	return &Throw{Value: atom.New("interrupted").Value(), uncatchable: true, at: rt.CaptureStack(16)}
}

// Native is a function written in Go. args are the caller's: a native
// must not keep or change them.
type Native func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw)

// NativeCtor is a native function's [[Construct]]: newTarget is the
// constructor new was applied to (a subclass's, for super()).
type NativeCtor func(rt *Runtime, args []value.Value, newTarget *object.Object) (value.Value, *Throw)

// Function is a function object: the object, then how to call it.
type Function struct {
	object.Object
	code *compiler.Func // a JS function's (nil: a native one)
	ctx  *Context       // the context it closes over
	alt  *fnAlt         // a native or bound function's parts (nil: neither)
}

// fnAlt is what a native or bound function has besides an Object (kept
// out of Function so closures are smaller).
type fnAlt struct {
	native Native
	ctor   NativeCtor // a native constructor's (nil: not one)
	bound  *bound
	home   *object.Object // a method's home object
	fields *Function      // a class constructor's initializer of its instances' fields
	realm  uint16         // a native's realm's id
	ref    *realmState    // that realm (it lives while its functions do)
	api    bool           // the host's (a web API's: not in errors' stacks, as Blink's aren't)
	class  bool           // a class's default constructor (written in JS, though native)
	// anyRecv: an attribute of the window's that sees to its receiver
	// itself ([LegacyLenientThis]).
	anyRecv bool
	hidden  bool       // not in errors' stacks (Function.prototype.call and apply, as V8's aren't)
	elem    *combiElem // a Promise.all, allSettled or any element function's
	idl     *idlInfo   // a web API binding's (SetIDL)
	// src is a class's source text, its default constructor having none
	// of its own (for toString).
	src string
}

func (f *Function) nativeFn() Native {
	if f.alt == nil {
		return nil
	}
	return f.alt.native
}

func (f *Function) ctorFn() NativeCtor {
	if f.alt == nil {
		return nil
	}
	return f.alt.ctor
}

func (f *Function) boundFn() *bound {
	if f.alt == nil {
		return nil
	}
	return f.alt.bound
}

type bound struct {
	target *Function
	this   value.Value
	args   []value.Value
}

// fnOf is o's Function, if o is one.
func fnOf(o *object.Object) *Function {
	if o != nil && o.IsCallable() {
		return (*Function)(unsafe.Pointer(o))
	}
	return nil
}

func fnOfValue(v value.Value) *Function { return fnOf(object.Of(v)) }

// IsConstructor reports whether new can be applied to f.
func (f *Function) IsConstructor() bool {
	switch {
	case f.code != nil:
		return !f.code.Arrow && !f.code.Method && !f.code.Generator && !f.code.Async && !f.NoConstruct()
	case f.boundFn() != nil:
		return f.alt.bound.target.IsConstructor()
	}
	return f.ctorFn() != nil
}

// Context holds a scope's captured variables. A with's context, or a
// function's whose sloppy eval adds vars, has an object in a slot whose
// properties are names too.
type Context struct {
	parent *Context
	vals   []value.Value
	inl    [2]value.Value
}

func newContext(parent *Context, n int) *Context {
	c := &Context{parent: parent}
	if n <= len(c.inl) {
		c.vals = c.inl[:n]
	} else {
		c.vals = make([]value.Value, n)
	}
	return c
}

type frame struct {
	fn    *Function
	f     *compiler.Func
	this  value.Value
	ctx   *Context
	pc    int32
	base  int32
	nargs int32 // a function's that keeps its arguments: them, below its registers
	ret   int32 // the caller's register for the result (-1: none)
	depth int16 // block contexts pushed
	flags uint8
}

const (
	frConstruct uint8 = 1 << iota // a [[Construct]]: a non-object result is this
	frDerived                     // a derived class's constructor: this is new.target until super() binds it
	frThisBound                   // (frDerived) super() has run
	frInNative                    // in the native its call (before pc) calls
	frAsyncInit                   // an async function's call, running its body (in a frame above): not a frame of its own in stacks
	frTail                        // made by a tail call: its caller's frame (a strict function's) is gone
)

// maxFrames is how deep calls go before a RangeError.
const maxFrames = 10000

// Runtime is an agent: the interpreter, its stack and job queue, and its
// realms, one of them current (realmState).
type Runtime struct {
	Storing bool // what's cloned is to be kept (shared memory can't be)
	Atoms   *atom.Table
	Realm   *object.Realm // (the shapes, shared by all the realms)

	shared map[string]sharedScript // CompileShared's scripts, by key
	base   *Base                   // those every runtime has (nil: none)

	stack       []value.Value
	frames      []frame
	interrupted uint32
	arg1        [1]value.Value // a setter's argument, on its way into its frame
	backEdges   uint32
	nativeDepth int32
	// natives are the native calls running, the innermost last (for
	// errors' stacks: V8 shows builtins' frames too).
	natives []nativeAt
	realmID uint16 // the current realm's id

	realmState // the current realm's

	sym          wellKnown
	jobs         []func() // the job queue (promise reactions)
	jobHead      int
	inJobs       bool                    // runJobs is going
	pendingThrow *Throw                  // an interrupt that came in a job
	newTarget    *object.Object          // the next [[Construct]]'s new.target (nil: the callee)
	symRegistry  map[string]*atom.Symbol // Symbol.for's
	joining      []*object.Object        // arrays being joined (a cycle joins as "")
	hostThrow    *Throw                  // HostThrow's, until the failed set or delete takes it

	atoms struct {
		length, name, prototype, constructor, message, toString, valueOf,
		callee, caller, arguments, next atom.Atom
		lastIndex, stack                                    atom.Atom
		done, value, ret, exec, index, input, groups, flags atom.Atom
		stackTraceLimit, prepareStackTrace                  atom.Atom
	}
	preparing bool // Error.prepareStackTrace is running (errors it makes get V8's stack text)
	// asyncBottom is the async function resumed (by its await's promise
	// settling) at the bottom of the stack: errors' stacks go on with
	// what awaits it ("at async f").
	asyncBottom *generator
	// bindings are the web API bindings (SetIDL's) running, innermost
	// last: what errors host code makes in them say first ("Failed to
	// execute 'm' on 'I': "), while no script runs above them.
	bindings []binding

	collator *collate.Collator // localeCompare's (made when first used)
	taClass  *object.Class     // typed arrays' exotic methods
	kept     []value.Value     // AddToKeptObjects's
	finMu    sync.Mutex
	finDue   []*finCell    // cells whose targets were collected
	tailBuf  []value.Value // a tail call's this and arguments, off the frame it replaces
	realms   []realmSlot   // each realm's, by id (the current one's is stale)
	cur      *realmState   // the current realm's own (realmState is its copy)

	modResolver ModuleResolver
	modImporter DynamicImporter
	modMeta     func(*Module, *object.Object)
	asyncOrder  int // the modules evaluated asynchronously so far

	stackGet, stackSet *Function // errors' stack accessors
	yieldFn            func()
	throwHook          func(value.Value)
	thrown             thrownAt // the last throw unwound
	caught             thrownAt // the last a handler took
	rejectionTracker   func(value.Value, RejectionOp)
	compileGuard       func(src string, function, trusted bool) error // HostEnsureCanCompileStrings (nil: always)
	codeOf             func(*object.Object) (string, bool)            // SetCodeOf's
	finScheduler       func(job func() error)
	builtinFiles       map[string]bool          // MarkBuiltin's
	profiler           atomic.Pointer[profiler] // the profile a sample is due for
}

// realmState is a realm: its global object and environment, and its
// intrinsics.
type realmState struct {
	// hostProtos are the embedder's interfaces' prototypes, by name
	// (RegisterHostProto), and hostKeys their names: so a fallback
	// prototype is the same interface's in NewTarget's realm.
	hostProtos map[string]*object.Object
	hostKeys   map[*object.Object]string
	cloned     *cloneProtos // deserializing's intrinsics (cloneProtosOf)
	Global     *object.Object
	glex       []value.Value // the global lexical cells
	glexConst  []bool
	glexNames  map[atom.Atom]int

	// Object.prototype.toString and Error.prototype.toString, as made
	// (V8's messages show an object by which it has)
	objToString, errToString *Function
	// errCtor is Error (its stackTraceLimit and prepareStackTrace say
	// how errors' stacks are made); callSiteProto, the CallSites'
	// prototype prepareStackTrace is given (made when first wanted).
	errCtor       *Function
	callSiteProto *object.Object

	ObjectProto, FunctionProto, ArrayProto, StringProto, NumberProto,
	BooleanProto, SymbolProto, ErrorProto, IteratorProto *object.Object
	errorProtos map[string]*object.Object

	thrower                                      *Function // %ThrowTypeError%
	evalFn                                       *Function // %eval%
	reflectApply                                 *Function // Reflect.apply
	generatorProto, genFnProto                   *object.Object
	functionCtor                                 *Function
	promiseCtor                                  *Function
	promiseProto, asyncFnProto                   *object.Object
	asyncGenProto, agFnProto, asyncFromSyncProto *object.Object
	agFnShape                                    *object.Shape
	asyncFnShape                                 *object.Shape
	templates                                    map[*compiler.Template]*object.Object // tagged templates' strings arrays, by site
	genFnShape                                   *object.Shape
	iterResultShape                              *object.Shape
	chars                                        *[256]*atom.String // (char)
	argShapes                                    [2]*object.Shape
	arrayICs                                     [3]object.IC // (Array.prototype.constructor, Array[@@species], @@isConcatSpreadable)
	throwerSlot                                  value.Value  // (the strict ones' callee)
	arrayIterProto                               *object.Object
	arrayIterNext, arrayValues                   *Function
	mapIterNext, setIterNext                     *Function
	fnShape, ctorShape, protoShape, argsShape    *object.Shape
	objRoot                                      *object.Shape

	RegExpProto        *object.Object
	DateProto          *object.Object
	Temporal           temporalProtos
	temporalLocale     value.Value // (see SetTemporalLocale)
	regexpCtor, execFn *Function
	lastMatch          lastMatch      // RegExp.$1 and company's
	hasInstanceFn      *Function      // Function.prototype[Symbol.hasInstance]
	objectCtor         *object.Object // %Object%
	arrayCtor          *Function      // %Array%
	speciesGetter      *Function      // Array[Symbol.species]'s getter
	iterHelperProto    *object.Object // %IteratorHelperPrototype%
	typedArrayProto    *object.Object
	taProtos           [taKinds]*object.Object
	taCtors            [taKinds]*Function
	arrayBufferProto   *object.Object
	arrayBufferCtor    *Function
	BigIntProto        *object.Object
	ctorProtos         []*object.Object // the native constructors' prototypes, in the order made (the same in every realm)
}

// New makes a runtime with the standard global objects.
func New() *Runtime { return NewOver(nil) }

// NewOver is New with b's scripts compiled already (nil: none).
func NewOver(b *Base) *Runtime {
	runPad() // (kept, for run's alignment)
	tab := atom.NewTable()
	if b != nil {
		tab = atom.NewTableOver(b.atoms)
	}
	rt := &Runtime{Atoms: tab, base: b, Realm: object.NewRealm(tab), stack: make([]value.Value, 1<<12)}
	rt.cur = new(realmState)
	rt.realms = []realmSlot{{strong: rt.cur, weak: weak.Make(rt.cur)}}
	rt.register()
	rt.initRealmState()
	a := &rt.atoms
	a.length, a.name, a.prototype, a.constructor = tab.InternString("length"), tab.InternString("name"), tab.InternString("prototype"), tab.InternString("constructor")
	a.lastIndex, a.stack = tab.InternString("lastIndex"), tab.InternString("stack")
	for name, at := range map[string]*atom.Atom{"done": &a.done, "value": &a.value, "return": &a.ret, "exec": &a.exec, "index": &a.index,
		"input": &a.input, "groups": &a.groups, "flags": &a.flags} {
		*at = tab.InternString(name)
	}
	a.stackTraceLimit, a.prepareStackTrace = tab.InternString("stackTraceLimit"), tab.InternString("prepareStackTrace")
	a.message, a.toString, a.valueOf = tab.InternString("message"), tab.InternString("toString"), tab.InternString("valueOf")
	a.callee, a.caller, a.arguments, a.next = tab.InternString("callee"), tab.InternString("caller"), tab.InternString("arguments"), tab.InternString("next")
	rt.setup()
	return rt
}

// Interrupt stops the running script at its next loop back edge or
// call, with an uncatchable error. It's safe to call from any
// goroutine.
func (rt *Runtime) Interrupt() { atomic.OrUint32(&rt.interrupted, 1) }

// yieldBit in the interrupt flags asks for the yield function.
const yieldBit = 2

// SetYield sets f to be called, on the goroutine running JavaScript,
// between two of its instructions after RequestYield: an embedder's
// turn, in the middle of a long script, to do what can't wait for it
// (its UI). f must not run JavaScript on rt. nil: none.
func (rt *Runtime) SetYield(f func()) { rt.yieldFn = f }

// RequestYield asks for the yield function to be called soon in the
// running script (at a function call or a loop's back edge; natives
// aren't interrupted). It may be called from any goroutine. With no
// script running, it's called when one next runs.
func (rt *Runtime) RequestYield() { atomic.OrUint32(&rt.interrupted, yieldBit) }

// MarkBuiltin says the functions of scripts compiled with this name
// are the host's built-ins: Function.prototype.toString gives them as
// native code, as for a browser's own functions written in JS.
func (rt *Runtime) MarkBuiltin(name string) {
	if rt.builtinFiles == nil {
		rt.builtinFiles = map[string]bool{}
	}
	rt.builtinFiles[name] = true
}

// SetThrowHook has f told of every exception thrown, caught or not, as
// it's thrown (for tracing). f must not call into rt. nil stops it.
func (rt *Runtime) SetThrowHook(f func(v value.Value)) { rt.throwHook = f }

// ClearInterrupt lets scripts run again after an interrupt.
func (rt *Runtime) ClearInterrupt() { atomic.AndUint32(&rt.interrupted, yieldBit|profBit) }

// ---- the global lexical environment (compiler.Globals)

func (rt *Runtime) Lexical(name atom.Atom) (int, bool) {
	c, ok := rt.glexNames[name]
	return c, ok
}

func (rt *Runtime) CanDeclareLexical(name atom.Atom) error {
	if _, ok := rt.glexNames[name]; ok {
		return fmt.Errorf("Identifier '%s' has already been declared", rt.Atoms.Name(name))
	}
	if p, ok := rt.Global.GetOwnProperty(name); ok && p.Flags&object.Configurable == 0 {
		return fmt.Errorf("Identifier '%s' has already been declared", rt.Atoms.Name(name))
	}
	return nil
}

func (rt *Runtime) DeclareLexical(name atom.Atom, isConst bool) (int, error) {
	if err := rt.CanDeclareLexical(name); err != nil {
		return 0, err
	}
	rt.glex = append(rt.glex, value.Hole)
	rt.glexConst = append(rt.glexConst, isConst)
	rt.glexNames[name] = len(rt.glex) - 1
	return len(rt.glex) - 1, nil
}

// ---- running code

// Error is an uncaught JS exception, as a Go error.
type Error struct {
	Value       value.Value
	msg         string
	uncatchable bool // an interrupt
	at          []StackFrame
	src         thrownAt
}

// Interrupted reports whether the script was stopped by Interrupt.
func (e *Error) Interrupted() bool { return e.uncatchable }

// At is where an interrupted script was (nil for other errors).
func (e *Error) At() []StackFrame { return e.at }

func (e *Error) Error() string { return e.msg }

// Thrown is where an uncaught exception was thrown: its script's name and
// the line and column ("" and 0s if that's not known, or code eval made).
func (e *Error) Thrown() (file string, line, col int) { return e.src.place() }

// ThrownBy is Thrown for th, just out of a run.
func (rt *Runtime) ThrownBy(th *Throw) func() (file string, line, col int) {
	if rt.thrown.th != th {
		return nil
	}
	src := rt.thrown
	return src.place
}

func (t thrownAt) place() (file string, line, col int) {
	if t.th != nil && t.th.From != nil {
		if file, line, col = t.th.From(); line > 0 {
			return
		}
	}
	f := t.f
	if f == nil || f.File == nil {
		return "", 0, 0
	}
	if f.File.Origin() == "" {
		file = f.File.Name()
	}
	p := f.Position(int(t.pc))
	return file, p.Line, p.Column
}

// thrownAt is where a throw was: the code and its pc, in the innermost
// frame that isn't a builtin script's.
type thrownAt struct {
	th *Throw
	f  *compiler.Func
	pc int32
}

// placeThrow notes where th, new, is thrown.
func (rt *Runtime) placeThrow(th *Throw) {
	rt.thrown = thrownAt{th: th}
	for i := len(rt.frames) - 1; i >= 0; i-- {
		fr := &rt.frames[i]
		if fr.f.File != nil && rt.builtinFiles[fr.f.File.Name()] {
			continue
		}
		rt.thrown.f, rt.thrown.pc = fr.f, fr.pc-1
		if len(fr.f.Rethrows) > 0 && slices.Contains(fr.f.Rethrows, fr.pc-1) && rt.caught.th != nil && rt.caught.th.Value == th.Value {
			rt.thrown.f, rt.thrown.pc = rt.caught.f, rt.caught.pc
		}
		return
	}
}

// errorOf is th as a Go error.
func (rt *Runtime) errorOf(th *Throw) error {
	if th.uncatchable {
		return &Error{Value: th.Value, msg: "interrupted", uncatchable: true, at: th.at}
	}
	var src thrownAt
	if rt.thrown.th == th {
		src = rt.thrown
	}
	return &Error{Value: th.Value, msg: rt.uncaughtText(th.Value), src: src}
}

// uncaughtText is v as an uncaught exception's message: an error's
// "Name: message", or v as a string.
func (rt *Runtime) uncaughtText(v value.Value) string {
	if s, th := rt.ToString(v); th == nil {
		return s.String()
	}
	if isObject(v) {
		return "[object]"
	}
	return rt.describe(v)
}

// describe is v for an error message. It runs no script code (an
// object's toString isn't called: that would be observable).
func (rt *Runtime) describe(v value.Value) string {
	if o := object.Of(v); o != nil {
		switch {
		case fnOf(o) != nil:
			return "function"
		case o.IsArray():
			return "[object Array]"
		}
		return "[object Object]"
	}
	if sym := atom.SymbolOf(v); sym != nil {
		if sym.Description != nil {
			return "Symbol(" + sym.Description.String() + ")"
		}
		return "Symbol()"
	}
	if s := atom.StringOf(v); s != nil {
		return s.String()
	}
	if s, th := rt.ToString(v); th == nil {
		return s.String()
	}
	return "?"
}

// Compile compiles a script for this runtime.
func (rt *Runtime) Compile(name, src string) (*compiler.Func, error) {
	f, err := compiler.CompileScript(rt.Atoms, rt, name, src, false)
	if err == nil {
		rt.tagRealm(f)
	}
	return f, err
}

// CompileParsed is Compile for a script parsed already.
func (rt *Runtime) CompileParsed(p *compiler.Parsed) (*compiler.Func, error) {
	f, err := p.Compile(rt.Atoms, rt)
	if err == nil {
		rt.tagRealm(f)
	}
	return f, err
}

// CompileHandler is Compile for the script making an event handler
// attribute's function (compiler.CompileHandler).
func (rt *Runtime) CompileHandler(name, src string) (*compiler.Func, error) {
	f, err := compiler.CompileHandler(rt.Atoms, rt, name, src)
	if err == nil {
		rt.tagRealm(f)
	}
	return f, err
}

// RunScript compiles and runs a script, returning its completion value.
func (rt *Runtime) RunScript(name, src string) (value.Value, error) {
	f, err := rt.Compile(name, src)
	if err != nil {
		return value.Undefined, err
	}
	return rt.Run(f)
}

// Run runs a compiled script.
func (rt *Runtime) Run(f *compiler.Func) (value.Value, error) {
	fn := rt.newClosure(f, nil)
	v, th := rt.Call(fn.Value(), rt.Global.Value(), nil)
	if th == nil && len(rt.frames) == 0 {
		th = rt.runJobs()
	}
	if th != nil {
		return value.Undefined, rt.errorOf(th)
	}
	return v, nil
}

// Call calls f with this and args.
func (rt *Runtime) Call(f, this value.Value, args []value.Value) (value.Value, *Throw) {
	fn := fnOfValue(f)
	if fn == nil {
		return value.Undefined, rt.typeError("%s is not a function", rt.shownAt(f))
	}
	return rt.callFn(fn, this, args)
}

// CallErr is Call with a thrown exception as an error.
func (rt *Runtime) CallErr(f, this value.Value, args ...value.Value) (value.Value, error) {
	v, th := rt.Call(f, this, args)
	if th != nil {
		return value.Undefined, rt.errorOf(th)
	}
	return v, nil
}

func (rt *Runtime) callFn(fn *Function, this value.Value, args []value.Value) (value.Value, *Throw) {
	switch {
	case fn.code != nil:
		if fn.code.Realm != rt.realmID {
			return rt.callIn(fn.code.Realm, fn, this, args)
		}
		entry := len(rt.frames)
		if th := rt.enter(fn, this, args, rt.stackTop(), -1, 0); th != nil {
			return value.Undefined, th
		}
		return rt.run(entry)
	case fn.nativeFn() != nil:
		if fn.alt.realm != rt.realmID && fn.alt.realm != anyRealm {
			return rt.callIn(fn.alt.realm, fn, this, args)
		}
		if rt.nativeDepth++; rt.nativeDepth > maxFrames {
			rt.nativeDepth--
			return value.Undefined, rt.stackOverflow()
		}
		rt.natives = append(rt.natives, nativeAt{fn: fn, this: this, frames: int32(len(rt.frames))})
		v, th := fn.alt.native(rt, this, args)
		rt.popNative()
		rt.nativeDepth--
		return v, th
	case fn.boundFn() != nil:
		b := fn.alt.bound
		return rt.callFn(b.target, b.this, append(b.args[:len(b.args):len(b.args)], args...))
	}
	return value.Undefined, rt.typeError("not a function")
}

// Construct is new f(...args), with newTarget (nil: f).
func (rt *Runtime) Construct(f value.Value, args []value.Value, newTarget *object.Object) (value.Value, *Throw) {
	fn := fnOfValue(f)
	if fn == nil || !fn.IsConstructor() {
		return value.Undefined, rt.typeError("%s is not a constructor", rt.typeName(f))
	}
	if newTarget == nil {
		newTarget = &fn.Object
	}
	return rt.construct(fn, args, newTarget)
}

func (rt *Runtime) construct(fn *Function, args []value.Value, newTarget *object.Object) (value.Value, *Throw) {
	switch {
	case fn.code != nil:
		if fn.code.Realm != rt.realmID {
			return rt.constructIn(fn.code.Realm, fn, args, newTarget)
		}
		this := newTarget.Value()
		if fn.code.Class != 2 {
			o, th := rt.ordinaryCreateFromConstructor(newTarget, rt.ObjectProto)
			if th != nil {
				return value.Undefined, th
			}
			this = o.Value()
		}
		entry := len(rt.frames)
		rt.newTarget = newTarget
		if th := rt.enter(fn, this, args, rt.stackTop(), -1, frConstruct); th != nil {
			return value.Undefined, th
		}
		return rt.run(entry)
	case fn.ctorFn() != nil:
		if fn.alt.realm != rt.realmID && fn.alt.realm != anyRealm {
			return rt.constructIn(fn.alt.realm, fn, args, newTarget)
		}
		if rt.nativeDepth++; rt.nativeDepth > maxFrames {
			rt.nativeDepth--
			return value.Undefined, rt.stackOverflow()
		}
		rt.natives = append(rt.natives, nativeAt{fn: fn, frames: int32(len(rt.frames)), isNew: true})
		v, th := fn.alt.ctor(rt, args, newTarget)
		rt.popNative()
		rt.nativeDepth--
		return v, th
	case fn.boundFn() != nil:
		b := fn.alt.bound
		if newTarget == &fn.Object {
			newTarget = &b.target.Object
		}
		return rt.construct(b.target, append(b.args[:len(b.args):len(b.args)], args...), newTarget)
	}
	return value.Undefined, rt.typeError("not a constructor")
}

// ordinaryCreateFromConstructor is a new object whose prototype is
// newTarget.prototype (or def's, if that isn't an object).
func (rt *Runtime) ordinaryCreateFromConstructor(newTarget *object.Object, def *object.Object) (*object.Object, *Throw) {
	p, th := rt.protoFromConstructor(newTarget, def)
	if th != nil {
		return nil, th
	}
	if p == rt.ObjectProto {
		return object.New(rt.Realm, p), nil
	}
	return object.NewSized(rt.Realm, p), nil
}

func (rt *Runtime) protoFromConstructor(newTarget *object.Object, def *object.Object) (*object.Object, *Throw) {
	pv, th := rt.getProp(newTarget.Value(), newTarget, rt.atoms.prototype)
	if th != nil {
		return nil, th
	}
	if p := object.Of(pv); p != nil {
		return p, nil
	}
	r, th := rt.functionRealm(newTarget)
	if th != nil {
		return nil, th
	}
	return rt.intrinsicIn(def, r), nil
}

// stackTop is where a new frame's registers go: above the top frame's.
func (rt *Runtime) stackTop() int {
	if n := len(rt.frames); n > 0 {
		top := &rt.frames[n-1]
		return int(top.base) + top.f.NRegs
	}
	return 0
}

// enter pushes a frame for fn, its registers at base.
func (rt *Runtime) enter(fn *Function, this value.Value, args []value.Value, base int, ret int32, flags uint8) *Throw {
	if len(rt.frames) >= maxFrames {
		return rt.stackOverflow()
	}
	if atomic.LoadUint32(&rt.interrupted) != 0 && rt.interruptNow() {
		return &Throw{Value: atom.New("interrupted").Value(), uncatchable: true}
	}
	f := fn.code
	if f.Realm != rt.realmID {
		return rt.enterRealm(fn, this, args, base, ret, flags)
	}
	if fn.alt != nil && fn.alt.idl != nil {
		if th := fn.alt.idl.check(rt, this, len(args), flags&frConstruct != 0); th != nil {
			return th
		}
	}
	if fn.Branded() && !object.IsPlatform(this) {
		return rt.typeError("Illegal invocation")
	}
	if f.Class != 0 {
		if flags&frConstruct == 0 {
			return rt.typeError("Class constructor %s cannot be invoked without 'new'", f.Name)
		}
		if f.Class == 2 {
			flags |= frDerived
		}
	}
	if len(f.ICs) < f.NICs {
		f.ICs = make([]object.IC, f.NICs)
	}
	need := base + f.NRegs
	var nargs int32
	if f.UsesArgs {
		nargs = int32(len(args))
		need += len(args)
	}
	if need > len(rt.stack) {
		rt.growStack(need)
	}
	if nargs > 0 {
		copy(rt.stack[base:], args)
		base += len(args)
	}
	regs := rt.stack[base:need:need]
	// (loops, not copy and clear: few values, and no bulk write barriers)
	n := min(len(args), f.NParams)
	for i := 0; i < n; i++ {
		regs[i] = args[i]
	}
	for i := n; i < len(regs); i++ {
		regs[i] = value.Undefined
	}
	if flags&frConstruct != 0 {
		if f.NewTarget > 0 {
			nt := rt.newTarget
			if nt == nil {
				nt = &fn.Object
			}
			regs[f.NewTarget-1] = nt.Value()
		}
		rt.newTarget = nil
	}
	if !f.Strict && !f.Arrow && !isObject(this) {
		this = rt.sloppyThis(this)
	}
	ctx := fn.ctx
	if f.NCap > 0 {
		ctx = newContext(ctx, f.NCap)
		for _, cp := range f.CapParams {
			ctx.vals[cp[1]] = regs[cp[0]]
		}
		if f.CapThis >= 0 {
			ctx.vals[f.CapThis] = this
			if flags&frDerived != 0 {
				ctx.vals[f.CapThis] = value.Hole // (till super())
			}
		}
	}
	i := len(rt.frames)
	if i == cap(rt.frames) {
		rt.frames = append(rt.frames, frame{})
	} else {
		rt.frames = rt.frames[:i+1]
	}
	fr := &rt.frames[i]
	fr.fn, fr.f, fr.this, fr.ctx = fn, f, this, ctx
	fr.pc, fr.base, fr.nargs, fr.ret, fr.depth, fr.flags = 0, int32(base), nargs, ret, 0, flags
	return nil
}

func (rt *Runtime) growStack(need int) {
	s := make([]value.Value, max(2*len(rt.stack), need+need/2))
	copy(s, rt.stack)
	rt.stack = s
}

func isObject(v value.Value) bool { return v.HeapKind() == value.KindObject }

// sloppyThis is a sloppy-mode function's this for this: the global
// object for null and undefined, an object for a primitive.
func (rt *Runtime) sloppyThis(this value.Value) value.Value {
	if this.IsNullish() {
		return rt.Global.Value()
	}
	o, _ := rt.ToObject(this)
	return o.Value()
}

// unwind finds the handler for a throw from the top frame (at its
// pc-1), popping frames that have none, down to entry. It's false if
// none has one: the frames above entry are gone.
func (rt *Runtime) unwind(th *Throw, entry int) bool {
	if rt.thrown.th != th {
		rt.placeThrow(th)
	}
	if rt.throwHook != nil && !th.told && !th.uncatchable {
		th.told = true
		rt.throwHook(th.Value)
	}
	for len(rt.frames) > entry {
		fr := &rt.frames[len(rt.frames)-1]
		at := fr.pc - 1
		if !th.uncatchable {
			for _, h := range fr.f.Handlers {
				if at >= h.Start && at < h.End {
					rt.stack[int(fr.base)+int(h.Reg)] = th.Value
					fr.pc = h.Target
					rt.caught, rt.thrown = rt.thrown, thrownAt{}
					for ; int32(fr.depth) > h.Depth; fr.depth-- {
						fr.ctx = fr.ctx.parent
					}
					return true
				}
			}
		}
		rt.frames = rt.frames[:len(rt.frames)-1]
	}
	return false
}

// newClosure makes a function object for f closing over ctx.
func (rt *Runtime) newClosure(f *compiler.Func, ctx *Context) *Function {
	fn := &Function{code: f, ctx: ctx}
	name := f.Name
	if name == nil {
		name = atom.Empty
	}
	if f.Async && f.Generator {
		proto := object.New(rt.Realm, rt.asyncGenProto)
		fn.InitWithShape(rt.agFnShape, []value.Value{value.Int(int32(f.Length)), name.Value(), proto.Value()})
	} else if f.Async {
		fn.InitWithShape(rt.asyncFnShape, []value.Value{value.Int(int32(f.Length)), name.Value()})
	} else if f.Generator {
		// (its prototype: the prototype of its generators)
		proto := object.New(rt.Realm, rt.generatorProto)
		fn.InitWithShape(rt.genFnShape, []value.Value{value.Int(int32(f.Length)), name.Value(), proto.Value()})
	} else if f.Arrow || f.Method || f.Script {
		fn.InitWithShape(rt.fnShape, []value.Value{value.Int(int32(f.Length)), name.Value()})
	} else {
		// (fn.Value is its address and kind: fine before it's made, the
		// kind set)
		fn.Header.Kind = value.KindObject
		proto := &object.Object{}
		proto.InitWithShape(rt.protoShape, []value.Value{fn.Value()})
		fn.InitWithShape(rt.ctorShape, []value.Value{value.Int(int32(f.Length)), name.Value(), proto.Value()})
	}
	fn.SetCallable()
	return fn
}

// NewNative makes a native function object.
func (rt *Runtime) NewNative(name string, length int, fn Native) *Function {
	f := &Function{alt: &fnAlt{native: fn, realm: rt.realmID, ref: rt.cur}}
	f.InitWithShape(rt.fnShape, []value.Value{value.Int(int32(length)), atom.New(name).Value()})
	f.SetCallable()
	return f
}

// IsBuiltinFunction says whether v is a function a builtin script
// (MarkBuiltin) defines.
func (rt *Runtime) IsBuiltinFunction(v value.Value) bool {
	f := fnOfValue(v)
	return f != nil && f.code != nil && f.code.File != nil && rt.builtinFiles[f.code.File.Name()]
}

// NativizeBuiltins makes the functions the builtin scripts (MarkBuiltin)
// put on interfaces' prototypes, and as their statics, as a browser's
// natives are: not constructors, with no prototype property. (Pages
// test for it, telling an API that's patched from a real one.) It's for
// once they've run.
func (rt *Runtime) NativizeBuiltins() {
	g := rt.Global
	if g == nil {
		return
	}
	proto := rt.atoms.prototype
	nativize := func(v value.Value) {
		f := fnOfValue(v)
		if f == nil || f.code == nil || f.code.Class != 0 || f.code.File == nil || !rt.builtinFiles[f.code.File.Name()] {
			return
		}
		f.SetNoConstruct()
		if p, ok := f.GetOwnProperty(proto); ok && p.Flags&object.IsAccessor == 0 {
			f.DefineOwnProperty(proto, object.Property{Value: p.Value, Flags: object.Configurable})
			f.Delete(proto)
		}
	}
	ours := rt.IsBuiltinFunction
	named := map[*Function]string{} // attributes' functions, as they've been named
	// members nativizes o's functions; with idl (a web API's interface,
	// not the language's), its attributes and operations (named by
	// strings, not symbols, nor "_" private) are enumerable, as WebIDL's
	// are (a class's methods and accessors aren't, as written).
	members := func(o *object.Object, skip atom.Atom, idl bool, iface string) {
		// (an interface's attributes refuse what isn't a platform object, its
		// prototype too. The window's take none at all; an attribute that's
		// a promise gives a rejected one: those see to it themselves)
		brand := idl && skip == rt.atoms.constructor && iface != "Window" && !strings.HasSuffix(iface, "GlobalScope")
		if brand {
			o.SetPlatform()
		}
		for _, k := range o.OwnKeys() {
			if k == skip {
				continue
			}
			p, ok := o.GetOwnProperty(k)
			if !ok {
				continue
			}
			mine := false
			if p.Flags&object.IsAccessor != 0 {
				nativize(p.Getter)
				nativize(p.Setter)
				if idl && !rt.Atoms.IsSymbol(k) {
					get := rt.nameAttr(p.Getter, "get "+rt.Atoms.Name(k).String(), named)
					set := rt.nameAttr(p.Setter, "set "+rt.Atoms.Name(k).String(), named)
					if get != p.Getter || set != p.Setter {
						p.Getter, p.Setter = get, set
						o.DefineOwnProperty(k, p)
					}
				}
				if brand && !promiseAttrs[rt.Atoms.Name(k).String()] {
					for _, v := range [2]value.Value{p.Getter, p.Setter} {
						if f := fnOfValue(v); f != nil && ours(v) {
							f.SetBranded()
						} else if f != nil && f.alt != nil && f.alt.api && f.alt.native != nil && (iface == "Screen" || iface == "History") {
							// (single objects', which don't look at their
							// receiver, being made for the one)
							n := f.alt.native
							f.alt.native = func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
								if !object.IsPlatform(this) {
									return value.Undefined, rt.typeError("Illegal invocation")
								}
								return n(rt, this, args)
							}
						}
					}
				}
				mine = ours(p.Getter) || ours(p.Setter)
			} else {
				nativize(p.Value)
				if f := fnOfValue(p.Value); idl && f != nil && (ours(p.Value) || f.alt != nil && f.alt.api) && !rt.Atoms.IsSymbol(k) {
					if n := rt.Atoms.Name(k).String(); !strings.HasPrefix(n, "_") {
						if v := rt.nameAttr(p.Value, n, named); v != p.Value {
							p.Value = v
							o.DefineOwnProperty(k, p)
						}
					}
				}
				mine = ours(p.Value)
			}
			if !mine && idl {
				for _, v := range [2]value.Value{p.Getter, p.Value} {
					if f := fnOfValue(v); f != nil && f.alt != nil && f.alt.api {
						mine = true
					}
				}
			}
			switch {
			case idl && p.Flags&(object.Enumerable|object.Configurable) == object.Enumerable|object.Configurable && rt.Atoms.IsSymbol(k):
				p.Flags &^= object.Enumerable
				o.DefineOwnProperty(k, p)
			case !mine:
			case idl && p.Flags&object.Enumerable == 0 && !rt.Atoms.IsSymbol(k):
				if n := rt.Atoms.Name(k); n != nil && !strings.HasPrefix(n.String(), "_") {
					p.Flags |= object.Enumerable
					o.DefineOwnProperty(k, p)
				}
			case !idl && p.Flags&object.Enumerable != 0:
				// (the language's: its built-ins' members aren't)
				p.Flags &^= object.Enumerable
				o.DefineOwnProperty(k, p)
			}
		}
	}
	for _, k := range g.OwnKeys() {
		p, ok := g.GetOwnProperty(k)
		if !ok || p.Flags&object.IsAccessor != 0 {
			continue
		}
		f := fnOfValue(p.Value)
		if f == nil {
			if ns := object.Of(p.Value); ns != nil && !ns.IsProxy() && ns != g && !ns.Lazy() {
				// (a lazy one, Temporal, has only the engine's own)
				if n := rt.Atoms.Name(k); n != nil && n.String() != "" && n.String()[0] >= 'A' && n.String()[0] <= 'Z' {
					// (a namespace, Intl: its interfaces, and its functions)
					for _, k := range ns.OwnKeys() {
						if p, ok := ns.GetOwnProperty(k); ok && p.Flags&object.IsAccessor == 0 {
							if f := fnOfValue(p.Value); f != nil {
								// (WebAssembly's interfaces are WebIDL's, bar its
								// errors, which are the language's)
								idl := n.String() == "WebAssembly" && !strings.HasSuffix(rt.Atoms.Name(k).String(), "Error")
								if pp, ok := f.GetOwnProperty(proto); ok && pp.Flags&object.IsAccessor == 0 && object.Of(pp.Value) != nil {
									members(object.Of(pp.Value), rt.atoms.constructor, idl, rt.Atoms.Name(k).String())
									members(&f.Object, proto, idl, "")
								} else {
									nativize(p.Value)
								}
							}
						}
					}
				}
			}
			continue
		}
		pp, ok := f.GetOwnProperty(proto)
		if po := object.Of(pp.Value); ok && pp.Flags&object.IsAccessor == 0 && po != nil && len(po.OwnKeys()) > 1 {
			// (an interface: its members, and its statics; a web API's if
			// a builtin script or the host made it)
			// (before the page's scripts, a constructor in JS is a builtin
			// script's: a class's default one has no file of its own)
			idl := f.code != nil || (f.alt != nil && (f.alt.api || f.alt.class))
			members(po, rt.atoms.constructor, idl, rt.Atoms.Name(k).String())
			members(&f.Object, proto, idl, "")
			if idl {
				f.DefineOwnProperty(proto, object.Property{Value: pp.Value})
				if c, ok := po.GetOwnProperty(rt.atoms.constructor); ok && c.Flags&(object.Enumerable|object.IsAccessor) == object.Enumerable {
					c.Flags &^= object.Enumerable
					po.DefineOwnProperty(rt.atoms.constructor, c)
				}
			}
		} else if n := rt.Atoms.Name(k); n != nil && n.String() != "" && n.String()[0] >= 'a' && n.String()[0] <= 'z' {
			nativize(p.Value) // (a global function: fetch, say)
			if ours(p.Value) && p.Flags&object.Enumerable == 0 {
				p.Flags |= object.Enumerable
				g.DefineOwnProperty(k, p)
			}
		}
	}
	// The global object's a window (or a worker's scope).
	g.SetWindow()
	rt.windowAttrs(g, named)
}

// FixGlobalProto has neither the global object nor what it inherits from
// (EventTarget's prototype, too) change prototypes.
func (rt *Runtime) FixGlobalProto() {
	for o := rt.Global; o != nil && o != rt.ObjectProto && !o.IsProxy(); o = o.Proto() {
		o.FixProto()
	}
}

// nameAttr is v, an attribute's getter or setter (the host's or a
// builtin script's), named as WebIDL does, however it was written: a
// clone of it, if it's another attribute's too.
func (rt *Runtime) nameAttr(v value.Value, name string, named map[*Function]string) value.Value {
	f := fnOfValue(v)
	if f == nil || !rt.IsBuiltinFunction(v) && (f.alt == nil || !f.alt.api) {
		return v
	}
	if was, ok := named[f]; ok && was != name {
		if o := rt.CloneFunction(&f.Object); o != nil {
			f = fnOf(o)
		}
	}
	named[f] = name
	if set := strings.HasPrefix(name, "set "); set || strings.HasPrefix(name, "get ") {
		n := value.Int(0)
		if set {
			n = value.Int(1)
		}
		if p, ok := f.GetOwnProperty(rt.atoms.length); ok && !p.IsAccessor() && p.Value != n {
			f.DefineOwnProperty(rt.atoms.length, object.Property{Value: n, Flags: object.Configurable})
		}
	}
	if p, ok := f.GetOwnProperty(rt.atoms.name); !ok || p.Value.Kind() != value.KindString || atom.StringOf(p.Value).String() != name {
		f.DefineOwnProperty(rt.atoms.name, object.Property{Value: atom.New(name).Value(), Flags: object.Configurable})
	}
	return f.Value()
}

// promiseAttrs are the attributes of web APIs' that are promises.
var promiseAttrs = map[string]bool{"finished": true, "ready": true, "loaded": true, "closed": true, "completed": true,
	"committed": true, "updateCallbackDone": true, "opened": true, "draining": true, "lost": true, "userChoice": true}

// TakeAnyReceiver has f, a native attribute of the window's, called
// whatever its receiver.
func (f *Function) TakeAnyReceiver() {
	if f.alt != nil {
		f.alt.anyRecv = true
	}
}

// MarkAPI marks a native the host's (a web API's), whose frames errors'
// stacks leave out, as browsers' do.
func (f *Function) MarkAPI() {
	if f.alt != nil {
		f.alt.api = true
	}
}

// NewNativeCtor makes a native constructor, with its prototype
// property proto.
func (rt *Runtime) NewNativeCtor(name string, length int, call Native, ctor NativeCtor, proto *object.Object) *Function {
	f := &Function{alt: &fnAlt{native: call, ctor: ctor, realm: rt.realmID, ref: rt.cur}}
	f.InitWithShape(rt.fnShape, []value.Value{value.Int(int32(length)), atom.New(name).Value()})
	f.SetCallable()
	if proto != nil {
		rt.ctorProtos = append(rt.ctorProtos, proto)
		f.DefineOwnProperty(rt.atoms.prototype, object.Property{Value: proto.Value()})
		proto.DefineOwnProperty(rt.atoms.constructor, object.Property{Value: f.Value(), Flags: object.Writable | object.Configurable})
	}
	return f
}

// TypeError is a TypeError to throw, for natives.
func (rt *Runtime) TypeError(format string, args ...any) *Throw { return rt.typeError(format, args...) }
