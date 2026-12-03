package sobek

// WeakRef and FinalizationRegistry (zeropoint). A WeakRef holds its
// target by a Go weak pointer, so the target goes once nothing else
// holds it and the Go GC runs; deref keeps what it returns until the
// current job ends (Runtime.leave). A FinalizationRegistry's callbacks
// come by runtime.AddCleanup, through the host's scheduler
// (SetFinalizationScheduler), which must run them on the Runtime's
// goroutine: without one they never come, as the spec allows.

import (
	"runtime"
	"weak"
)

// weakTarget is an object or unregistered symbol, held weakly.
type weakTarget struct {
	obj weak.Pointer[Object]
	sym weak.Pointer[Symbol]
}

func (t weakTarget) value() Value {
	if o := t.obj.Value(); o != nil {
		return o
	}
	if s := t.sym.Value(); s != nil {
		return s
	}
	return nil
}

// canBeHeldWeakly is CanBeHeldWeakly: an object, or a symbol that isn't
// registered (Symbol.for).
func (r *Runtime) canBeHeldWeakly(v Value) bool {
	switch v := v.(type) {
	case *Object:
		return true
	case *Symbol:
		return !r.isRegisteredSymbol(v)
	}
	return false
}

func makeWeakTarget(v Value) weakTarget {
	switch v := v.(type) {
	case *Object:
		return weakTarget{obj: weak.Make(v)}
	case *Symbol:
		return weakTarget{sym: weak.Make(v)}
	}
	return weakTarget{}
}

// keepDuringJob is AddToKeptObjects: v stays until the job ends.
func (r *Runtime) keepDuringJob(v Value) {
	r.keptObjects = append(r.keptObjects, v)
}

// SetFinalizationScheduler sets how FinalizationRegistry callbacks run:
// schedule is called on another goroutine with a job to run on the
// Runtime's goroutine, as a task; the job returns what the callback
// threw.
func (r *Runtime) SetFinalizationScheduler(schedule func(job func() error)) {
	r.finSchedule.Store(&schedule)
}

// --------------------------------------------------------- WeakRef --

type weakRefObject struct {
	baseObject
	target weakTarget
}

func (r *Runtime) builtin_newWeakRef(args []Value, newTarget *Object) *Object {
	if newTarget == nil {
		panic(r.needNew("WeakRef"))
	}
	target := arg0(args)
	if !r.canBeHeldWeakly(target) {
		panic(r.NewTypeError("WeakRef: invalid target"))
	}
	proto := r.getPrototypeFromCtor(newTarget, r.global.WeakRef, r.global.WeakRefPrototype)
	o := &Object{runtime: r}
	wr := &weakRefObject{target: makeWeakTarget(target)}
	wr.class = classObject
	wr.val = o
	wr.extensible = true
	o.self = wr
	wr.prototype = proto
	wr.init()
	r.keepDuringJob(target)
	return o
}

func arg0(args []Value) Value {
	if len(args) > 0 {
		return args[0]
	}
	return _undefined
}

func (r *Runtime) weakRefProto_deref(call FunctionCall) Value {
	wr, ok := r.toObject(call.This).self.(*weakRefObject)
	if !ok {
		panic(r.NewTypeError("Method WeakRef.prototype.deref called on incompatible receiver %s", r.objectproto_toString(FunctionCall{This: call.This})))
	}
	v := wr.target.value()
	if v == nil {
		return _undefined
	}
	r.keepDuringJob(v)
	return v
}

func (r *Runtime) getWeakRefPrototype() *Object {
	ret := r.global.WeakRefPrototype
	if ret == nil {
		ret = &Object{runtime: r}
		r.global.WeakRefPrototype = ret
		o := newBaseObjectObj(ret, r.global.ObjectPrototype, classObject)
		ret.self = o
		o._putProp("constructor", r.getWeakRef(), true, false, true)
		o._putProp("deref", r.newNativeFunc(r.weakRefProto_deref, "deref", 0), true, false, true)
		o._putSym(SymToStringTag, valueProp(asciiString("WeakRef"), false, false, true))
	}
	return ret
}

func (r *Runtime) getWeakRef() *Object {
	ret := r.global.WeakRef
	if ret == nil {
		ret = &Object{runtime: r}
		r.global.WeakRef = ret
		ret.self = r.newNativeConstructOnly(ret, r.builtin_newWeakRef, r.getWeakRefPrototype(), "WeakRef", 1)
	}
	return ret
}

// --------------------------------------------- FinalizationRegistry --

type finRegObject struct {
	baseObject
	callback func(FunctionCall) Value
	cells    map[*finCell]struct{}
}

// A finCell is one registration. The cleanup holds it, not its target.
type finCell struct {
	reg     weak.Pointer[Object] // the registry: none, no callback
	held    Value
	token   weakTarget
	hasTok  bool
	cleanup runtime.Cleanup
}

func (r *Runtime) builtin_newFinalizationRegistry(args []Value, newTarget *Object) *Object {
	if newTarget == nil {
		panic(r.needNew("FinalizationRegistry"))
	}
	cb, ok := arg0(args).(*Object)
	var fn func(FunctionCall) Value
	if ok {
		fn, ok = cb.self.assertCallable()
	}
	if !ok {
		panic(r.NewTypeError("FinalizationRegistry: cleanup must be callable"))
	}
	proto := r.getPrototypeFromCtor(newTarget, r.global.FinalizationRegistry, r.global.FinalizationRegistryPrototype)
	o := &Object{runtime: r}
	fr := &finRegObject{callback: fn, cells: map[*finCell]struct{}{}}
	fr.class = classObject
	fr.val = o
	fr.extensible = true
	o.self = fr
	fr.prototype = proto
	fr.init()
	return o
}

func (r *Runtime) thisFinReg(call FunctionCall, method string) *finRegObject {
	fr, ok := r.toObject(call.This).self.(*finRegObject)
	if !ok {
		panic(r.NewTypeError("Method FinalizationRegistry.prototype.%s called on incompatible receiver %s", method, r.objectproto_toString(FunctionCall{This: call.This})))
	}
	return fr
}

func (r *Runtime) finRegProto_register(call FunctionCall) Value {
	fr := r.thisFinReg(call, "register")
	target, held, token := call.Argument(0), call.Argument(1), call.Argument(2)
	if !r.canBeHeldWeakly(target) {
		panic(r.NewTypeError("FinalizationRegistry.prototype.register: invalid target"))
	}
	if target.SameAs(held) {
		panic(r.NewTypeError("FinalizationRegistry.prototype.register: target and holdings must not be same"))
	}
	if token != _undefined && !r.canBeHeldWeakly(token) {
		panic(r.NewTypeError("FinalizationRegistry.prototype.register: invalid unregister token"))
	}
	cell := &finCell{reg: weak.Make(fr.val), held: held}
	if token != _undefined {
		cell.token, cell.hasTok = makeWeakTarget(token), true
	}
	fr.cells[cell] = struct{}{}
	fin := func(c *finCell) {
		sched := r.finSchedule.Load()
		if sched == nil || c.reg.Value() == nil {
			return
		}
		(*sched)(func() error { return r.runWrapped(func() { r.finalize(c) }) })
	}
	switch t := target.(type) {
	case *Object:
		cell.cleanup = runtime.AddCleanup(t, fin, cell)
	case *Symbol:
		cell.cleanup = runtime.AddCleanup(t, fin, cell)
	}
	return _undefined
}

// finalize runs a cell's callback, on the Runtime's goroutine.
func (r *Runtime) finalize(c *finCell) {
	reg := c.reg.Value()
	if reg == nil {
		return
	}
	fr, ok := reg.self.(*finRegObject)
	if !ok {
		return
	}
	if _, live := fr.cells[c]; !live {
		return // unregistered meanwhile
	}
	delete(fr.cells, c)
	fr.callback(FunctionCall{This: _undefined, Arguments: []Value{c.held}})
}

func (r *Runtime) finRegProto_unregister(call FunctionCall) Value {
	fr := r.thisFinReg(call, "unregister")
	token := call.Argument(0)
	if !r.canBeHeldWeakly(token) {
		panic(r.NewTypeError("FinalizationRegistry.prototype.unregister: invalid unregister token"))
	}
	removed := false
	for c := range fr.cells {
		if c.hasTok {
			if v := c.token.value(); v != nil && v.SameAs(token) {
				c.cleanup.Stop()
				delete(fr.cells, c)
				removed = true
			}
		}
	}
	return boolValue(removed)
}

func (r *Runtime) getFinalizationRegistryPrototype() *Object {
	ret := r.global.FinalizationRegistryPrototype
	if ret == nil {
		ret = &Object{runtime: r}
		r.global.FinalizationRegistryPrototype = ret
		o := newBaseObjectObj(ret, r.global.ObjectPrototype, classObject)
		ret.self = o
		o._putProp("constructor", r.getFinalizationRegistry(), true, false, true)
		o._putProp("register", r.newNativeFunc(r.finRegProto_register, "register", 2), true, false, true)
		o._putProp("unregister", r.newNativeFunc(r.finRegProto_unregister, "unregister", 1), true, false, true)
		o._putSym(SymToStringTag, valueProp(asciiString("FinalizationRegistry"), false, false, true))
	}
	return ret
}

func (r *Runtime) getFinalizationRegistry() *Object {
	ret := r.global.FinalizationRegistry
	if ret == nil {
		ret = &Object{runtime: r}
		r.global.FinalizationRegistry = ret
		ret.self = r.newNativeConstructOnly(ret, r.builtin_newFinalizationRegistry, r.getFinalizationRegistryPrototype(), "FinalizationRegistry", 1)
	}
	return ret
}
