package interp

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// A generator's states.
const (
	genStart   uint8 = iota // made, not started
	genYield                // suspended at a yield
	genRunning              // running
	genDone                 // finished
)

// generator is a generator object's state: its frame, saved while it's
// suspended.
type generator struct {
	fn      *Function
	state   uint8
	raw     bool          // what it yielded is an iterator result already (yield*)
	saved   []value.Value // its kept arguments, then its registers
	nargs   int32
	pc      int32
	ctx     *Context
	depth   int16
	this    value.Value
	sent    value.Value // what it's resumed with
	mode    int32       // how: 0 next, 1 throw, 2 return
	promise *capability // an async function's
	kind    uint8       // how it last suspended: 0 a yield, 1 a raw yield (yield*), 2 an await
	async   bool        // an async generator
	queue   []agRequest // (an async generator's) its next, throw and return calls, in order
}

func genOf(v value.Value) *generator {
	if o := object.Of(v); o != nil {
		if g, ok := o.Host().(*generator); ok {
			return g
		}
	}
	return nil
}

// save keeps fr's state in g, to resume at pc.
func (rt *Runtime) save(g *generator, fr *frame, pc int32) {
	lo, hi := int(fr.base-fr.nargs), int(fr.base)+fr.f.NRegs
	if cap(g.saved) >= hi-lo {
		g.saved = g.saved[:hi-lo]
	} else {
		g.saved = make([]value.Value, hi-lo)
	}
	copy(g.saved, rt.stack[lo:hi])
	g.nargs, g.pc, g.ctx, g.depth, g.this = fr.nargs, pc, fr.ctx, fr.depth, fr.this
}

// genInit is OpGenInit: the generator, suspended at its start (after
// the OpRet that returns it), in register r.
func (rt *Runtime) genInit(fr *frame, r int32) value.Value {
	proto := rt.generatorProto
	if fr.f.Async {
		proto = rt.asyncGenProto
	}
	if p, ok := fr.fn.Get(rt.atoms.prototype); ok && isObject(p) && object.AccessorOf(p) == nil {
		proto = object.Of(p)
	}
	o := object.New(rt.Realm, proto)
	g := &generator{fn: fr.fn, state: genStart, async: fr.f.Async}
	o.SetHost(g)
	rt.stack[int(fr.base)+int(r)] = o.Value()
	rt.save(g, fr, fr.pc+int32(compiler.OpRet.Len()))
	return o.Value()
}

// genSuspend is OpYield: the frame saved, to resume after the OpRet
// that yields.
func (rt *Runtime) genSuspend(fr *frame, gv value.Value, kind uint8) {
	g := genOf(gv)
	g.state, g.raw, g.kind = genYield, kind == 1, kind
	rt.save(g, fr, fr.pc+int32(compiler.OpRet.Len()))
}

// resume is a generator's next, throw (mode 1) or return (2) with v.
func (rt *Runtime) resume(this value.Value, mode int32, v value.Value) (value.Value, *Throw) {
	g := genOf(this)
	if g == nil {
		return value.Undefined, rt.typeError("Method [Generator].prototype.%s called on incompatible receiver %s", [...]string{"next", "throw", "return"}[mode], rt.shown(this))
	}
	switch g.state {
	case genRunning:
		return value.Undefined, rt.typeError("Generator is already running")
	case genStart:
		if mode != 0 {
			g.state, g.saved = genDone, nil
		}
	}
	if g.state == genDone {
		switch mode {
		case 1:
			return value.Undefined, &Throw{Value: v}
		case 2:
			return rt.iterResult(v, true).Value(), nil
		}
		return rt.iterResult(value.Undefined, true).Value(), nil
	}
	r, yielded, th := rt.runGen(g, mode, v)
	switch {
	case th != nil:
		return value.Undefined, th
	case !yielded:
		return rt.iterResult(r, true).Value(), nil
	case g.raw:
		return r, nil
	}
	return rt.iterResult(r, false).Value(), nil
}

// runGen runs g's frame, resumed with mode and v, till it yields (true)
// or returns.
func (rt *Runtime) runGen(g *generator, mode int32, v value.Value) (value.Value, bool, *Throw) {
	if len(rt.frames) >= maxFrames {
		return value.Undefined, false, rt.stackOverflow()
	}
	f := g.fn.code
	base := rt.stackTop()
	if need := base + len(g.saved); need > len(rt.stack) {
		rt.growStack(need)
	}
	copy(rt.stack[base:], g.saved)
	entry := len(rt.frames)
	rt.frames = append(rt.frames, frame{fn: g.fn, f: f, this: g.this, ctx: g.ctx, pc: g.pc,
		base: int32(base) + g.nargs, nargs: g.nargs, ret: -1, depth: g.depth})
	g.sent, g.mode, g.state = v, mode, genRunning
	var r value.Value
	var th *Throw
	if f.Realm != rt.realmID {
		prev := rt.switchRealm(f.Realm)
		r, th = rt.run(entry)
		rt.switchRealm(prev)
	} else {
		r, th = rt.run(entry)
	}
	if th != nil {
		g.state, g.saved = genDone, nil
		return value.Undefined, false, th
	}
	if g.state == genRunning {
		// (it returned)
		g.state, g.saved = genDone, nil
		return r, false, nil
	}
	return r, true, nil
}

// asyncInit is OpAsyncInit: an async function's call. Its frame is
// saved (to resume after the OpRet next) and run till it awaits; the
// result is its promise.
func (rt *Runtime) asyncInit(fr *frame, r int32) value.Value {
	o := object.New(rt.Realm, nil)
	g := &generator{fn: fr.fn, state: genStart}
	o.SetHost(g)
	rt.stack[int(fr.base)+int(r)] = o.Value()
	rt.save(g, fr, fr.pc+int32(compiler.OpRet.Len()))
	po, pp := rt.newPromise(rt.promiseProto)
	g.promise = &capability{promise: po.Value(), o: po, p: pp}
	i := len(rt.frames) - 1 // (fr's: the stack may move as the body runs)
	if i >= 0 && &rt.frames[i] == fr {
		fr.flags |= frAsyncInit
		defer func() { rt.frames[i].flags &^= frAsyncInit }()
	}
	rt.asyncStep(g, 0, value.Undefined)
	return po.Value()
}

// asyncStep resumes async function g with mode and v: till it awaits
// (resumed by the awaited promise's settling) or settles its promise.
func (rt *Runtime) asyncStep(g *generator, mode int32, v value.Value) {
	if id := g.fn.code.Realm; id != rt.realmID {
		defer rt.switchRealm(rt.switchRealm(id)) // (what it awaits is its realm's promise)
	}
	if len(rt.frames) == 0 {
		old := rt.asyncBottom
		rt.asyncBottom = g
		defer func() { rt.asyncBottom = old }()
	}
	for {
		r, awaiting, th := rt.runGen(g, mode, v)
		switch {
		case th != nil:
			if th.uncatchable {
				rt.pendingThrow = th
			}
			rt.capReject(g.promise, th.Value)
			return
		case !awaiting:
			rt.capResolve(g.promise, r)
			return
		}
		p, th := rt.promiseResolve(rt.promiseCtor.Value(), r)
		if th != nil {
			mode, v = 1, th.Value
			continue
		}
		po, pp := object.Of(p), promiseOf(p)
		rt.performThen(po, pp, value.Undefined, value.Undefined, nil, func(rt *Runtime, x value.Value, rejected bool) {
			if rejected {
				rt.asyncStep(g, 1, x)
			} else {
				rt.asyncStep(g, 0, x)
			}
		})
		if n := len(pp.reactions); n > 0 {
			pp.reactions[n-1].awaiter = g
		}
		return
	}
}

// delegate is a yield* step: the inner iterator's result for mode and
// v, or (done) its value and a jump.
func (rt *Runtime) delegate(it, next value.Value, mode int32, v value.Value, done int32) (value.Value, int32, *Throw) {
	var r value.Value
	var th *Throw
	switch mode {
	case 0:
		r, th = rt.Call(next, it, []value.Value{v})
	case 1:
		var m value.Value
		if m, th = rt.getMethod(it, "throw"); th != nil {
			return value.Hole, -1, th
		}
		if m.IsUndefined() {
			if th := rt.iterClose(it, false); th != nil {
				return value.Hole, -1, th
			}
			return value.Hole, -1, rt.typeError("The iterator does not provide a 'throw' method")
		}
		r, th = rt.Call(m, it, []value.Value{v})
	case 2:
		var m value.Value
		if m, th = rt.getMethod(it, "return"); th != nil {
			return value.Hole, -1, th
		}
		if m.IsUndefined() {
			return v, done, nil
		}
		r, th = rt.Call(m, it, []value.Value{v})
	}
	if th != nil {
		return value.Hole, -1, th
	}
	if !isObject(r) {
		return value.Hole, -1, rt.typeError("Iterator result %s is not an object", rt.describe(r))
	}
	d, th := rt.Get(r, rt.key("done"))
	if th != nil {
		return value.Hole, -1, th
	}
	if truthy(d) {
		val, th := rt.Get(r, rt.key("value"))
		if th != nil {
			return value.Hole, -1, th
		}
		return val, done, nil
	}
	return r, -1, nil
}

// getMethod is GetMethod(v, name): undefined for null or undefined, a
// TypeError for a non-function.
func (rt *Runtime) getMethod(v value.Value, name string) (value.Value, *Throw) {
	m, th := rt.Get(v, rt.key(name))
	if th != nil {
		return value.Undefined, th
	}
	if m.IsNullish() {
		return value.Undefined, nil
	}
	if fnOfValue(m) == nil {
		return value.Undefined, rt.typeError("%s is not a function", rt.shownAt(m))
	}
	return m, nil
}

func (rt *Runtime) setupGenerators() {
	// %GeneratorFunction.prototype% and %GeneratorPrototype%
	gfp := object.New(rt.Realm, rt.FunctionProto)
	gp := object.New(rt.Realm, rt.IteratorProto)
	rt.genFnProto, rt.generatorProto = gfp, gp
	gfp.DefineOwnProperty(rt.atoms.prototype, object.Property{Value: gp.Value(), Flags: object.Configurable})
	gp.DefineOwnProperty(rt.atoms.constructor, object.Property{Value: gfp.Value(), Flags: object.Configurable})
	rt.tag(gfp, "GeneratorFunction")
	rt.tag(gp, "Generator")
	rt.method(gp, "next", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		return rt.resume(this, 0, arg(args, 0))
	})
	rt.method(gp, "throw", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		return rt.resume(this, 1, arg(args, 0))
	})
	rt.method(gp, "return", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		return rt.resume(this, 2, arg(args, 0))
	})
	gf := rt.NewNativeCtor("GeneratorFunction", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		return rt.newFunction(args, 1, nil)
	}, func(rt *Runtime, args []value.Value, newTarget *object.Object) (value.Value, *Throw) {
		return rt.newFunction(args, 1, newTarget)
	}, nil)
	gf.SetProto(&rt.functionCtor.Object)
	gf.DefineOwnProperty(rt.atoms.prototype, object.Property{Value: gfp.Value()})
	gfp.DefineOwnProperty(rt.atoms.constructor, object.Property{Value: gf.Value(), Flags: object.Configurable})
	rt.genFnShape = rt.Realm.RootShape(gfp).WithProperty(rt.atoms.length, object.Configurable).WithProperty(rt.atoms.name, object.Configurable).WithProperty(rt.atoms.prototype, object.Writable)
}
