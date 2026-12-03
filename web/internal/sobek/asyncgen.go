package sobek

import "github.com/undefinedopcode/zeropoint/web/internal/sobek/unistring"

// Async generators (zeropoint): async function*, as a generator whose
// awaits suspend it until a promise settles, driven by a queue of
// next/throw/return requests, each answered by a promise. The compiler
// emits `yield await v` for `yield v` and `return await v` for
// `return v` in them; the rest is the generator machinery's.

const classAsyncGenerator = "AsyncGenerator"
const classAsyncGeneratorFunction = "AsyncGeneratorFunction"

type asyncGeneratorFuncObject struct {
	baseJsFuncObject
}

type asyncGeneratorMethodFuncObject struct {
	methodFuncObject
}

type asyncGenState uint8

const (
	asyncGenSuspendedStart asyncGenState = iota
	asyncGenSuspendedYield
	asyncGenExecuting
	asyncGenAwaitingReturn
	asyncGenCompleted
)

type asyncGenKind uint8

const (
	asyncGenNext asyncGenKind = iota
	asyncGenThrow
	asyncGenReturn
)

type asyncGenRequest struct {
	kind  asyncGenKind
	value Value
	pcap  *promiseCapability
}

type asyncGeneratorObject struct {
	baseObject
	gen       generator
	state     asyncGenState
	yieldRes  bool // suspended at a yield whose result is used
	queue     []*asyncGenRequest
	delegated *iteratorRecord // in a yield*
}

func (r *Runtime) newAsyncGeneratorFunc(name unistring.String, length int, strict bool) (f *asyncGeneratorFuncObject) {
	f = &asyncGeneratorFuncObject{}
	r.initBaseJsFunction(&f.baseJsFuncObject, strict)
	f.class = classFunction
	f.prototype = r.getAsyncGeneratorFunctionPrototype()
	f.val.self = f
	f.init(name, intToValue(int64(length)))
	f._putProp("prototype", r.newBaseObject(r.getAsyncGeneratorPrototype(), classObject).val, true, false, false)
	return
}

func (r *Runtime) newAsyncGeneratorMethod(name unistring.String, length int, strict bool) (f *asyncGeneratorMethodFuncObject) {
	f = &asyncGeneratorMethodFuncObject{}
	r.initBaseJsFunction(&f.baseJsFuncObject, strict)
	f.prototype = r.getAsyncGeneratorFunctionPrototype()
	f.val.self = f
	f.init(name, intToValue(int64(length)))
	f._putProp("prototype", r.newBaseObject(r.getAsyncGeneratorPrototype(), classObject).val, true, false, false)
	return
}

type newAsyncGeneratorFunc struct {
	newFunc
}

func (n *newAsyncGeneratorFunc) exec(vm *vm) {
	obj := vm.r.newAsyncGeneratorFunc(n.name, n.length, n.strict)
	obj.prg = n.prg
	obj.stash = vm.stash
	obj.privEnv = vm.privEnv
	obj.src = n.source
	vm.push(obj.val)
	vm.pc++
}

type newAsyncGeneratorMethod struct {
	newMethod
}

func (n *newAsyncGeneratorMethod) exec(vm *vm) {
	obj := vm.r.newAsyncGeneratorMethod(n.name, n.length, n.strict)
	n._exec(vm, &obj.methodFuncObject)
}

func (f *baseJsFuncObject) asyncGeneratorCall(vmCall func(*vm, int), nArgs int) Value {
	o := &Object{runtime: f.val.runtime}
	g := &asyncGeneratorObject{
		baseObject: baseObject{
			class:      classObject,
			val:        o,
			extensible: true,
		},
	}
	o.self = g
	g.init(vmCall, nArgs)
	g.prototype = o.runtime.getPrototypeFromCtor(f.val, nil, o.runtime.getAsyncGeneratorPrototype())
	return o
}

func (f *asyncGeneratorFuncObject) vmCall(vm *vm, nArgs int) {
	vm.push(f.asyncGeneratorCall(f.baseJsFuncObject.vmCall, nArgs))
	vm.pc++
}

func (f *asyncGeneratorFuncObject) Call(call FunctionCall) Value {
	f.prepareForVmCall(call)
	return f.asyncGeneratorCall(f.baseJsFuncObject.vmCall, len(call.Arguments))
}

func (f *asyncGeneratorFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *asyncGeneratorFuncObject) export(*objectExportCtx) interface{} {
	return f.Call
}

func (f *asyncGeneratorFuncObject) assertConstructor() func(args []Value, newTarget *Object) *Object {
	return nil
}

func (f *asyncGeneratorMethodFuncObject) vmCall(vm *vm, nArgs int) {
	vm.push(f.asyncGeneratorCall(f.methodFuncObject.vmCall, nArgs))
	vm.pc++
}

func (f *asyncGeneratorMethodFuncObject) Call(call FunctionCall) Value {
	f.prepareForVmCall(call)
	return f.asyncGeneratorCall(f.methodFuncObject.vmCall, len(call.Arguments))
}

func (f *asyncGeneratorMethodFuncObject) assertCallable() (func(FunctionCall) Value, bool) {
	return f.Call, true
}

func (f *asyncGeneratorMethodFuncObject) export(*objectExportCtx) interface{} {
	return f.Call
}

// init runs the function's parameters (their errors throw now, as a
// generator's do) up to the start of its body.
func (g *asyncGeneratorObject) init(vmCall func(*vm, int), nArgs int) {
	g.baseObject.init()
	vm := g.val.runtime.vm
	g.gen.vm = vm
	g.gen.enter()
	vmCall(vm, nArgs)
	_, _, ex := g.gen.step()
	vm.popTryFrame()
	if ex != nil {
		panic(ex)
	}
	g.state = asyncGenSuspendedStart
	vm.popCtx()
}

// enqueue is next(), throw() or return(): a promise of its result.
func (g *asyncGeneratorObject) enqueue(kind asyncGenKind, v Value) Value {
	r := g.val.runtime
	pcap := r.newPromiseCapability(r.getPromise())
	g.queue = append(g.queue, &asyncGenRequest{kind: kind, value: v, pcap: pcap})
	if g.state != asyncGenExecuting && g.state != asyncGenAwaitingReturn {
		g.resumeNext()
	}
	return pcap.promise
}

func (g *asyncGeneratorObject) settle(v Value, done bool, ex Value) {
	req := g.queue[0]
	g.queue = g.queue[1:]
	if ex != nil {
		req.pcap.reject(ex)
	} else {
		req.pcap.resolve(g.val.runtime.createIterResultObject(v, done))
	}
}

// await calls onFul or onRej when v (a promise or not) settles.
func (g *asyncGeneratorObject) await(v Value, onFul, onRej func(Value)) {
	r := g.val.runtime
	var promise *Object
	if ex := r.vm.try(func() { promise = r.promiseResolve(r.getPromise(), v) }); ex != nil {
		onRej(ex.val)
		return
	}
	promise.self.(*Promise).addReactions(&promiseReaction{
		typ:     promiseReactionFulfill,
		handler: &jobCallback{callback: func(call FunctionCall) Value { onFul(call.Argument(0)); return _undefined }},
	}, &promiseReaction{
		typ:     promiseReactionReject,
		handler: &jobCallback{callback: func(call FunctionCall) Value { onRej(call.Argument(0)); return _undefined }},
	})
}

// resumeNext answers the queue's requests until one has the generator
// run (and wait).
func (g *asyncGeneratorObject) resumeNext() {
	for len(g.queue) > 0 && g.state != asyncGenExecuting && g.state != asyncGenAwaitingReturn {
		req := g.queue[0]
		if req.kind != asyncGenNext {
			if g.state == asyncGenSuspendedStart {
				g.state = asyncGenCompleted
			}
			if g.state == asyncGenCompleted {
				if req.kind == asyncGenThrow {
					g.settle(nil, false, req.value)
					continue
				}
				g.state = asyncGenAwaitingReturn
				g.await(req.value, func(v Value) {
					g.state = asyncGenCompleted
					g.settle(v, true, nil)
					g.resumeNext()
				}, func(e Value) {
					g.state = asyncGenCompleted
					g.settle(nil, false, e)
					g.resumeNext()
				})
				return
			}
		} else if g.state == asyncGenCompleted {
			g.settle(_undefined, true, nil)
			continue
		}
		// Suspended at the start or a yield: run it.
		started := g.state == asyncGenSuspendedStart
		g.state = asyncGenExecuting
		if g.delegated != nil {
			if req.kind == asyncGenReturn {
				// A return at the yield* awaits its value there first.
				g.await(req.value, func(v Value) { g.delegate(asyncGenReturn, v) }, func(e Value) { g.delegate(asyncGenThrow, e) })
				return
			}
			g.delegate(req.kind, req.value)
			return
		}
		switch req.kind {
		case asyncGenNext:
			var v Value
			if !started && g.yieldRes {
				v = req.value
			}
			g.handle(g.gen.next(v))
		case asyncGenThrow:
			g.handle(g.gen.nextThrow(req.value))
		case asyncGenReturn:
			// A return at a yield awaits its value there.
			g.await(req.value, g.doReturn, func(e Value) { g.handle(g.gen.nextThrow(e)) })
		}
		return
	}
}

// handle carries on from where the generator stopped: an await, a yield,
// a yield*, its end or an exception.
func (g *asyncGeneratorObject) handle(res Value, rt resultType, ex *Exception) {
	if ex != nil {
		g.delegated = nil
		g.state = asyncGenCompleted
		g.settle(nil, false, ex.val)
		g.resumeNext()
		return
	}
	switch rt {
	case resultAwait:
		g.await(res, func(v Value) { g.handle(g.gen.next(v)) }, func(e Value) { g.handle(g.gen.nextThrow(e)) })
	case resultYield, resultYieldRes:
		g.state = asyncGenSuspendedYield
		g.yieldRes = rt == resultYieldRes
		g.settle(res, false, nil)
		g.resumeNext()
	case resultYieldDelegate, resultYieldDelegateRes:
		g.yieldRes = rt == resultYieldDelegateRes
		r := g.val.runtime
		if ex := r.vm.try(func() { g.delegated = r.getAsyncIterator(res) }); ex != nil {
			g.delegated = nil
			g.handle(g.gen.nextThrow(ex.val))
			return
		}
		g.delegate(asyncGenNext, _undefined)
	default: // resultNormal: returned
		g.state = asyncGenCompleted
		g.settle(res, true, nil)
		g.resumeNext()
	}
}

// resumeValue is what the generator gets back at its yield (or yield*).
func (g *asyncGeneratorObject) resumeValue(v Value) Value {
	if g.yieldRes {
		return v
	}
	return nil
}

// doReturn returns from the generator at its yield with v, running its
// finally blocks (which may await or yield).
func (g *asyncGeneratorObject) doReturn(v Value) {
	g.gen.returning = v
	ctx := g.gen.enterNext()
	if !g.gen.enterNextFinallyFrame() {
		vm := g.gen.vm
		vm.popTryFrame()
		ex := vm.restoreStacks(g.gen.iterStackLen, g.gen.refStackLen)
		vm.callStack = vm.callStack[:len(vm.callStack)-1]
		vm.sp = vm.sb - 1
		vm.popCtx()
		g.gen.returning = nil
		g.state = asyncGenCompleted
		if ex != nil {
			g.settle(nil, false, ex.val)
		} else {
			g.settle(v, true, nil)
		}
		g.resumeNext()
		return
	}
	res, rt, ex := g.gen.step()
	g.gen.leaveNext(ctx)
	g.handle(res, rt, ex)
}

// delegate passes a request on to the iterator of a yield*.
func (g *asyncGeneratorObject) delegate(kind asyncGenKind, v Value) {
	r := g.val.runtime
	d := g.delegated
	var p Value
	ex := r.vm.try(func() {
		switch kind {
		case asyncGenNext:
			if d.next != nil {
				p = d.next(FunctionCall{This: d.iterator, Arguments: []Value{v}})
			} else {
				p = r.toCallable(d.iterator.self.getStr("next", nil))(FunctionCall{This: d.iterator, Arguments: []Value{v}})
			}
		case asyncGenThrow:
			m := toMethod(d.iterator.self.getStr("throw", nil))
			if m == nil {
				g.delegated = nil
				if rm := toMethod(d.iterator.self.getStr("return", nil)); rm != nil {
					rm(FunctionCall{This: d.iterator})
				}
				panic(r.NewTypeError("The iterator does not provide a 'throw' method"))
			}
			p = m(FunctionCall{This: d.iterator, Arguments: []Value{v}})
		case asyncGenReturn:
			m := toMethod(d.iterator.self.getStr("return", nil))
			if m == nil {
				p = nil
				return
			}
			p = m(FunctionCall{This: d.iterator, Arguments: []Value{v}})
		}
	})
	if ex != nil {
		g.delegated = nil
		g.handle(g.gen.nextThrow(ex.val))
		return
	}
	if p == nil { // return() with no return method: return from here.
		g.delegated = nil
		g.await(v, g.doReturn, func(e Value) { g.handle(g.gen.nextThrow(e)) })
		return
	}
	g.await(p, func(res Value) {
		o, ok := res.(*Object)
		if !ok {
			g.delegated = nil
			g.handle(g.gen.nextThrow(r.NewTypeError("Iterator result %s is not an object", res.String())))
			return
		}
		var done bool
		var value Value
		if ex := r.vm.try(func() { done = iteratorComplete(o); value = iteratorValue(o) }); ex != nil {
			g.delegated = nil
			g.handle(g.gen.nextThrow(ex.val))
			return
		}
		if !done {
			g.state = asyncGenSuspendedYield
			g.settle(value, false, nil)
			g.resumeNext()
			return
		}
		g.delegated = nil
		if kind == asyncGenReturn {
			g.doReturn(value)
			return
		}
		g.handle(g.gen.next(g.resumeValue(value)))
	}, func(e Value) {
		g.delegated = nil
		g.handle(g.gen.nextThrow(e))
	})
}

func (r *Runtime) asyncGenThis(call FunctionCall) *asyncGeneratorObject {
	if o, ok := call.This.(*Object); ok {
		if g, ok := o.self.(*asyncGeneratorObject); ok {
			return g
		}
	}
	return nil
}

func (r *Runtime) asyncGenMethod(kind asyncGenKind, name string) func(FunctionCall) Value {
	return func(call FunctionCall) Value {
		g := r.asyncGenThis(call)
		if g == nil {
			pcap := r.newPromiseCapability(r.getPromise())
			pcap.reject(r.NewTypeError("Method [AsyncGenerator].prototype.%s called on incompatible receiver", name))
			return pcap.promise
		}
		return g.enqueue(kind, call.Argument(0))
	}
}

func (r *Runtime) getAsyncIteratorPrototype() *Object {
	var o *Object
	if o = r.global.AsyncIteratorPrototype; o == nil {
		o = &Object{runtime: r}
		r.global.AsyncIteratorPrototype = o
		b := newBaseObjectObj(o, r.global.ObjectPrototype, classObject)
		o.self = b
		b._putSym(SymAsyncIterator, valueProp(r.newNativeFunc(func(call FunctionCall) Value { return call.This }, "[Symbol.asyncIterator]", 0), true, false, true))
	}
	return o
}

func (r *Runtime) getAsyncGeneratorPrototype() *Object {
	var o *Object
	if o = r.global.AsyncGeneratorPrototype; o == nil {
		o = &Object{runtime: r}
		r.global.AsyncGeneratorPrototype = o
		b := newBaseObjectObj(o, r.getAsyncIteratorPrototype(), classObject)
		o.self = b
		b._putProp("constructor", r.getAsyncGeneratorFunctionPrototype(), false, false, true)
		b._putProp("next", r.newNativeFunc(r.asyncGenMethod(asyncGenNext, "next"), "next", 1), true, false, true)
		b._putProp("return", r.newNativeFunc(r.asyncGenMethod(asyncGenReturn, "return"), "return", 1), true, false, true)
		b._putProp("throw", r.newNativeFunc(r.asyncGenMethod(asyncGenThrow, "throw"), "throw", 1), true, false, true)
		b._putSym(SymToStringTag, valueProp(asciiString(classAsyncGenerator), false, false, true))
	}
	return o
}

func (r *Runtime) getAsyncGeneratorFunctionPrototype() *Object {
	var o *Object
	if o = r.global.AsyncGeneratorFunctionPrototype; o == nil {
		o = &Object{runtime: r}
		r.global.AsyncGeneratorFunctionPrototype = o
		b := newBaseObjectObj(o, r.getFunctionPrototype(), classObject)
		o.self = b
		b._putProp("constructor", r.getAsyncGeneratorFunction(), false, false, true)
		b._putProp("prototype", r.getAsyncGeneratorPrototype(), false, false, true)
		b._putSym(SymToStringTag, valueProp(asciiString(classAsyncGeneratorFunction), false, false, true))
	}
	return o
}

func (r *Runtime) builtin_asyncGeneratorFunction(args []Value, proto *Object) *Object {
	return r.functionCtor(args, proto, true, true)
}

func (r *Runtime) getAsyncGeneratorFunction() *Object {
	var o *Object
	if o = r.global.AsyncGeneratorFunction; o == nil {
		o = &Object{runtime: r}
		r.global.AsyncGeneratorFunction = o
		o.self = r.newNativeFuncConstructObj(o, r.builtin_asyncGeneratorFunction, "AsyncGeneratorFunction", r.getAsyncGeneratorFunctionPrototype(), 1)
	}
	return o
}
