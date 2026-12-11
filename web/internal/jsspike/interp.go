package jsspike

import (
	"fmt"
	"math"
	"strconv"
	"sync/atomic"
)

// Context holds a function's captured variables.
type Context struct {
	parent *Context
	vals   []Value
	inl    [2]Value
}

func newContext(parent *Context, n int) *Context {
	c := &Context{parent: parent}
	if n <= len(c.inl) {
		c.vals = c.inl[:n]
	} else {
		c.vals = make([]Value, n)
	}
	return c
}

type frame struct {
	fn        *Object
	f         *Func
	this      Value
	ctx       *Context
	pc        int32
	base      int32
	nargs     int32 // (a function that uses arguments: them, below its registers)
	ret       int32 // the caller's register for the result (-1: none)
	depth     int16 // block contexts pushed
	construct bool
}

// maxFrames is how deep JS calls go before a RangeError.
const maxFrames = 10000

type Runtime struct {
	stack       []Value
	frames      []frame
	epoch       uint32
	interrupted uint32
	backEdges   uint32

	nullRoot, objRoot, fnRoot, arrRoot, errRoot, argsRoot *Shape
	objProto, fnProto, arrProto, errProto                 *Object
	callFn, applyFn                                       *Object
	globals                                               map[string]Value
}

func New() *Runtime {
	rt := &Runtime{stack: make([]Value, 1<<12), globals: map[string]Value{}}
	rt.nullRoot = &Shape{}
	rt.objProto = &Object{kind: hObject, shape: rt.nullRoot}
	rt.objProto.slots = rt.objProto.inline[:0]
	rt.objRoot = rt.rootFor(rt.objProto)
	rt.fnProto = rt.newObject(rt.objRoot)
	rt.fnRoot = rt.rootFor(rt.fnProto)
	rt.arrProto = rt.newObject(rt.objRoot)
	// (arrays' own root: Object.create(Array.prototype) isn't one)
	rt.arrRoot = &Shape{proto: rt.arrProto}
	rt.arrProto.proto = true
	rt.argsRoot = &Shape{proto: rt.objProto}
	rt.errProto = rt.newObject(rt.objRoot)
	rt.errRoot = rt.rootFor(rt.errProto)

	rt.callFn = rt.native(func(rt *Runtime, this Value, args []Value) (Value, *Throw) {
		f := this.Object()
		if f == nil || !f.isFn {
			return Undefined, rt.typeError("call of a non-function")
		}
		t := Undefined
		if len(args) > 0 {
			t, args = args[0], args[1:]
		}
		return rt.Call(f, t, args...)
	})
	rt.hide(rt.fnProto, "call", ObjectValue(rt.callFn))

	object := rt.native(nil)
	rt.hide(object, "create", ObjectValue(rt.native(func(rt *Runtime, this Value, args []Value) (Value, *Throw) {
		var p *Object
		if len(args) > 0 {
			p = args[0].Object()
		}
		return ObjectValue(rt.newObject(rt.rootFor(p))), nil
	})))
	rt.globals["Object"] = ObjectValue(object)
	rt.hide(rt.arrProto, "push", ObjectValue(rt.native(func(rt *Runtime, this Value, args []Value) (Value, *Throw) {
		a := this.Object()
		if a == nil || !a.array {
			return Undefined, rt.typeError("push of a non-array")
		}
		a.elems = append(a.elems, args...)
		return Int(int32(len(a.elems))), nil
	})))
	rt.globals["Array"] = ObjectValue(rt.native(func(rt *Runtime, this Value, args []Value) (Value, *Throw) {
		if len(args) == 1 && args[0].isInt() {
			if args[0].int() < 0 {
				return Undefined, rt.newError(rt.errProto, "Invalid array length")
			}
			return ObjectValue(rt.newArray(make([]Value, args[0].int()))), nil
		}
		return ObjectValue(rt.newArray(append([]Value(nil), args...))), nil
	}))
	errCtor := rt.native(func(rt *Runtime, this Value, args []Value) (Value, *Throw) {
		msg := ""
		if len(args) > 0 {
			msg = toKey(args[0])
		}
		return rt.newError(rt.errProto, msg).Value, nil
	})
	rt.hide(errCtor, "prototype", ObjectValue(rt.errProto))
	rt.hide(rt.errProto, "constructor", ObjectValue(errCtor))
	rt.globals["Error"] = ObjectValue(errCtor)

	rt.applyFn = rt.native(func(rt *Runtime, this Value, args []Value) (Value, *Throw) {
		f := this.Object()
		if f == nil || !f.isFn {
			return Undefined, rt.typeError("apply of a non-function")
		}
		t := Undefined
		var list []Value
		if len(args) > 0 {
			t = args[0]
		}
		if len(args) > 1 && args[1].ref != nil && args[1].ref != pNull {
			a := args[1].Object()
			if a == nil || !a.array {
				return Undefined, rt.typeError("apply's arguments aren't an array")
			}
			list = a.elems
		}
		return rt.Call(f, t, list...)
	})
	rt.hide(rt.fnProto, "apply", ObjectValue(rt.applyFn))
	rt.callFn.retarget, rt.applyFn.retarget = true, true
	rt.hide(rt.fnProto, "bind", ObjectValue(rt.native(func(rt *Runtime, this Value, args []Value) (Value, *Throw) {
		f := this.Object()
		if f == nil || !f.isFn {
			return Undefined, rt.typeError("bind of a non-function")
		}
		t := Undefined
		var pre []Value
		if len(args) > 0 {
			t, pre = args[0], append([]Value(nil), args[1:]...)
		}
		return ObjectValue(rt.native(func(rt *Runtime, _ Value, args []Value) (Value, *Throw) {
			return rt.Call(f, t, append(pre[:len(pre):len(pre)], args...)...)
		})), nil
	})))
	rt.hide(rt.objProto, "hasOwnProperty", ObjectValue(rt.native(func(rt *Runtime, this Value, args []Value) (Value, *Throw) {
		o := this.Object()
		if o == nil {
			return Undefined, rt.typeError("hasOwnProperty of a non-object")
		}
		k := Undefined
		if len(args) > 0 {
			k = args[0]
		}
		if o.array && k.ref == pInt {
			return Bool(k.int() >= 0 && int(k.int()) < len(o.elems)), nil
		}
		ks := toKey(k)
		return Bool(o.shape.lookup(ks) >= 0 || (o.isFn && o.fn != nil && ks == "prototype")), nil
	})))
	rt.hide(object, "keys", ObjectValue(rt.native(func(rt *Runtime, this Value, args []Value) (Value, *Throw) {
		var o *Object
		if len(args) > 0 {
			o = args[0].Object()
		}
		if o == nil {
			return Undefined, rt.typeError("keys of a non-object")
		}
		return ObjectValue(rt.newArray(ownKeys(o, nil, nil))), nil
	})))
	m := rt.newObject(rt.objRoot)
	rt.hide(m, "max", ObjectValue(rt.native(func(rt *Runtime, this Value, args []Value) (Value, *Throw) {
		r := math.Inf(-1)
		for _, a := range args {
			f := a.ToFloat()
			if math.IsNaN(f) {
				return Float(f), nil
			}
			if f > r || (f == 0 && r == 0 && !math.Signbit(f)) {
				r = f
			}
		}
		return Num(r), nil
	})))
	rt.globals["Math"] = ObjectValue(m)
	return rt
}

func (rt *Runtime) hide(o *Object, k string, v Value) { rt.defineFlags(o, k, v, flagHidden) }

// newArgs is an arguments object (unmapped: its elements aren't the
// parameters).
func (rt *Runtime) newArgs(args []Value) *Object {
	o := rt.newObject(rt.argsRoot)
	o.array, o.elems = true, append([]Value(nil), args...)
	return o
}

func (rt *Runtime) native(fn nativeFn) *Object {
	o := rt.newObject(rt.fnRoot)
	o.isFn, o.native = true, fn
	return o
}

func (rt *Runtime) newArray(elems []Value) *Object {
	o := rt.newObject(rt.arrRoot)
	o.array, o.elems = true, elems
	return o
}

// newError is a thrown error object (TypeError and the rest are all
// Errors here) with message msg.
func (rt *Runtime) newError(proto *Object, msg string) *Throw {
	e := rt.newObject(rt.rootFor(proto))
	rt.hide(e, "message", StringValue(msg))
	return &Throw{Value: ObjectValue(e)}
}

func (rt *Runtime) typeError(msg string) *Throw { return rt.newError(rt.errProto, "TypeError: "+msg) }

// Run runs a compiled program.
func (rt *Runtime) Run(f *Func) (Value, error) {
	o := rt.newObject(rt.fnRoot)
	o.isFn, o.fn = true, f
	return rt.CallErr(o, Undefined)
}

// CallErr is Call with an uncaught exception, or a panic (something not
// done here), as an error.
func (rt *Runtime) CallErr(f *Object, this Value, args ...Value) (v Value, err error) {
	n := len(rt.frames)
	defer func() {
		if r := recover(); r != nil {
			rt.frames = rt.frames[:n]
			err = fmt.Errorf("%v", r)
		}
	}()
	v, th := rt.Call(f, this, args...)
	if th != nil {
		msg := "uncaught exception"
		if o := th.Value.Object(); o != nil {
			if m, _ := rt.get(o, "message"); !m.IsUndefined() {
				msg += ": " + toKey(m)
			}
		}
		return Undefined, fmt.Errorf("%s", msg)
	}
	return v, nil
}

// Call calls f: a JS function runs in the interpreter's loop till it
// returns or throws.
func (rt *Runtime) Call(f *Object, this Value, args ...Value) (Value, *Throw) {
	if f.native != nil {
		return f.native(rt, this, args)
	}
	if f.fn == nil {
		return Undefined, rt.typeError("not a function")
	}
	entry := len(rt.frames)
	base := 0
	if entry > 0 {
		top := &rt.frames[entry-1]
		base = int(top.base) + top.f.nregs
	}
	if th := rt.enter(f, this, args, base, -1, false); th != nil {
		return Undefined, th
	}
	return rt.run(entry)
}

// enter pushes a frame for f, its registers at base.
func (rt *Runtime) enter(fo *Object, this Value, args []Value, base int, ret int32, construct bool) *Throw {
	if len(rt.frames) >= maxFrames {
		return rt.newError(rt.errProto, "RangeError: Maximum call stack size exceeded")
	}
	f := fo.fn
	need := base + f.nregs
	var nargs int32
	if f.usesArgs {
		nargs = int32(len(args))
		need += len(args)
	}
	if need > len(rt.stack) {
		s := make([]Value, 2*need)
		copy(s, rt.stack)
		rt.stack = s
	}
	if nargs > 0 {
		// (copied, not kept: a slice kept would make each caller's
		// arguments escape to the heap)
		copy(rt.stack[base:], args)
		base += len(args)
	}
	regs := rt.stack[base:need:need]
	n := copy(regs[:f.nparams], args)
	clear(regs[n:])
	ctx := fo.ctx
	if f.ncap > 0 {
		ctx = newContext(ctx, f.ncap)
		for _, cp := range f.capParams {
			ctx.vals[cp[1]] = regs[cp[0]]
		}
	}
	rt.frames = append(rt.frames, frame{fn: fo, f: f, base: int32(base), this: this, ctx: ctx, nargs: nargs, ret: ret, construct: construct})
	return nil
}

func (rt *Runtime) Interrupt() { atomic.StoreUint32(&rt.interrupted, 1) }

// unwind finds the handler for a throw from the top frame (at its pc-1),
// popping frames that have none, down to entry. It's false if none
// had one: the frames above entry are gone.
func (rt *Runtime) unwind(v Value, entry int) bool {
	for len(rt.frames) > entry {
		fr := &rt.frames[len(rt.frames)-1]
		at := fr.pc - 1
		for _, h := range fr.f.handlers {
			if at >= h.start && at < h.end {
				rt.stack[int(fr.base)+int(h.reg)] = v
				fr.pc = h.target
				for ; int32(fr.depth) > h.depth; fr.depth-- {
					fr.ctx = fr.ctx.parent
				}
				return true
			}
		}
		rt.frames = rt.frames[:len(rt.frames)-1]
	}
	return false
}

func (rt *Runtime) run(entry int) (Value, *Throw) {
	var th *Throw
outer:
	for {
		fr := &rt.frames[len(rt.frames)-1]
		f := fr.f
		code := f.code
		consts := f.consts
		base := int(fr.base)
		regs := rt.stack[base : base+f.nregs : base+f.nregs]
		ctx := fr.ctx
		pc := int(fr.pc)
		ld := func(x int32) Value {
			if x >= 0 {
				return regs[x]
			}
			return consts[-1-x]
		}
		for {
			in := &code[pc]
			pc++
			switch in.op {
			case opMov:
				regs[in.a] = ld(in.b)
			case opAdd:
				a, b := ld(in.b), ld(in.c)
				if a.ref == pInt && b.ref == pInt {
					s := int64(a.int()) + int64(b.int())
					if s == int64(int32(s)) {
						regs[in.a] = Int(int32(s))
						continue
					}
					regs[in.a] = Float(float64(s))
					continue
				}
				regs[in.a] = rt.add(a, b)
			case opSub:
				a, b := ld(in.b), ld(in.c)
				if a.ref == pInt && b.ref == pInt {
					s := int64(a.int()) - int64(b.int())
					if s == int64(int32(s)) {
						regs[in.a] = Int(int32(s))
						continue
					}
					regs[in.a] = Float(float64(s))
					continue
				}
				regs[in.a] = Float(a.ToFloat() - b.ToFloat())
			case opMul:
				a, b := ld(in.b), ld(in.c)
				if a.ref == pInt && b.ref == pInt {
					s := int64(a.int()) * int64(b.int())
					if s == int64(int32(s)) && (s != 0 || (a.int() >= 0 && b.int() >= 0)) {
						regs[in.a] = Int(int32(s))
						continue
					}
				}
				regs[in.a] = Float(a.ToFloat() * b.ToFloat())
			case opDiv:
				regs[in.a] = Num(ld(in.b).ToFloat() / ld(in.c).ToFloat())
			case opMod:
				a, b := ld(in.b), ld(in.c)
				if a.ref == pInt && b.ref == pInt && a.int() >= 0 && b.int() > 0 {
					regs[in.a] = Int(a.int() % b.int())
					continue
				}
				regs[in.a] = Num(math.Mod(a.ToFloat(), b.ToFloat()))
			case opAnd:
				regs[in.a] = Int(ld(in.b).toInt32() & ld(in.c).toInt32())
			case opOr:
				regs[in.a] = Int(ld(in.b).toInt32() | ld(in.c).toInt32())
			case opXor:
				regs[in.a] = Int(ld(in.b).toInt32() ^ ld(in.c).toInt32())
			case opShl:
				regs[in.a] = Int(ld(in.b).toInt32() << (uint32(ld(in.c).toInt32()) & 31))
			case opSar:
				regs[in.a] = Int(ld(in.b).toInt32() >> (uint32(ld(in.c).toInt32()) & 31))
			case opShr:
				u := uint32(ld(in.b).toInt32()) >> (uint32(ld(in.c).toInt32()) & 31)
				regs[in.a] = Num(float64(u))
			case opLt, opLe, opGt, opGe:
				regs[in.a] = Bool(compare(in.op, ld(in.b), ld(in.c)))
			case opSeq:
				regs[in.a] = Bool(strictEquals(ld(in.b), ld(in.c)))
			case opSne:
				regs[in.a] = Bool(!strictEquals(ld(in.b), ld(in.c)))
			case opNot:
				regs[in.a] = Bool(!ld(in.b).truthy())
			case opNeg:
				v := ld(in.b)
				if v.ref == pInt && v.int() != 0 && v.int() != math.MinInt32 {
					regs[in.a] = Int(-v.int())
					continue
				}
				regs[in.a] = Float(-v.ToFloat())
			case opBnot:
				regs[in.a] = Int(^ld(in.b).toInt32())
			case opJmp:
				pc = int(in.a)
			case opLoop:
				pc = int(in.a)
				if rt.backEdges++; rt.backEdges&1023 == 0 && atomic.LoadUint32(&rt.interrupted) != 0 {
					panic(fmt.Errorf("interrupted"))
				}
			case opJf:
				if !ld(in.b).truthy() {
					pc = int(in.a)
				}
			case opJt:
				if ld(in.b).truthy() {
					pc = int(in.a)
				}
			case opJnlt, opJnle, opJngt, opJnge:
				a, b := ld(in.b), ld(in.c)
				var t bool
				if a.ref == pInt && b.ref == pInt {
					x, y := a.int(), b.int()
					switch in.op {
					case opJnlt:
						t = x < y
					case opJnle:
						t = x <= y
					case opJngt:
						t = x > y
					default:
						t = x >= y
					}
				} else {
					t = compare(in.op-opJnlt+opLt, a, b)
				}
				if !t {
					pc = int(in.a)
				}
			case opJnseq:
				if !strictEquals(ld(in.b), ld(in.c)) {
					pc = int(in.a)
				}
			case opJnsne:
				if strictEquals(ld(in.b), ld(in.c)) {
					pc = int(in.a)
				}
			case opGetCtx:
				c := ctx
				for d := in.d; d > 0; d-- {
					c = c.parent
				}
				regs[in.a] = c.vals[in.c]
			case opSetCtx:
				c := ctx
				for d := in.d; d > 0; d-- {
					c = c.parent
				}
				c.vals[in.c] = ld(in.b)
			case opGetG:
				v, ok := rt.globals[f.names[in.c]]
				if !ok {
					th = rt.newError(rt.errProto, "ReferenceError: "+f.names[in.c]+" is not defined")
					goto throw
				}
				regs[in.a] = v
			case opSetG:
				rt.globals[f.names[in.c]] = ld(in.b)
			case opGetP:
				o := ld(in.b).Object()
				if o == nil {
					th = rt.typeError("cannot read " + f.names[in.c] + " of a non-object")
					goto throw
				}
				ic := &f.ics[in.d]
				s := o.shape
				for i := range ic.e {
					e := &ic.e[i]
					if e.shape != s {
						continue
					}
					if e.holder == nil && !e.acc {
						regs[in.a] = o.slots[e.idx]
						goto next
					}
					if e.idx < 0 { // (an array's length)
						regs[in.a] = Int(int32(len(o.elems)))
						goto next
					}
					if e.holder != nil && e.epoch != rt.epoch {
						break
					}
					h := o
					if e.holder != nil {
						h = e.holder
					}
					if !e.acc {
						regs[in.a] = h.slots[e.idx]
						goto next
					}
					// A getter: called here, its frame's result to a.
					g := accessorOf(h.slots[e.idx]).get
					if g == nil {
						regs[in.a] = Undefined
						goto next
					}
					fr.pc = int32(pc)
					if g.fn == nil {
						v, t := g.native(rt, ObjectValue(o), nil)
						if t != nil {
							th = t
							goto throw
						}
						rt.stack[base+int(in.a)] = v
					} else if t := rt.enter(g, ObjectValue(o), nil, base+f.nregs, in.a, false); t != nil {
						th = t
						goto throw
					}
					continue outer
				}
				if v, redo, slow := rt.getMiss(o, f.names[in.c], ic); redo {
					pc-- // (an accessor, cached: again, to call it)
				} else if slow {
					fr.pc = int32(pc)
					v, t := rt.get(o, f.names[in.c])
					if t != nil {
						th = t
						goto throw
					}
					rt.stack[base+int(in.a)] = v
					continue outer
				} else {
					regs[in.a] = v
				}
			case opSetP:
				o := ld(in.b).Object()
				if o == nil {
					th = rt.typeError("cannot set " + f.names[in.c] + " of a non-object")
					goto throw
				}
				v := ld(in.a)
				ic := &f.ics[in.d]
				s := o.shape
				for i := range ic.e {
					e := &ic.e[i]
					if e.shape != s {
						continue
					}
					if e.to == nil && e.holder == nil && !e.acc {
						o.slots[e.idx] = v
						goto next
					}
					if e.epoch != rt.epoch && (e.to != nil || e.holder != nil) {
						break // (a setter may have come on its chain)
					}
					if e.to != nil {
						o.shape = e.to
						o.slots = append(o.slots, v)
						goto next
					}
					h := o
					if e.holder != nil {
						h = e.holder
					}
					sf := accessorOf(h.slots[e.idx]).set
					if sf == nil {
						goto next
					}
					fr.pc = int32(pc)
					if sf.fn == nil {
						if _, t := sf.native(rt, ObjectValue(o), []Value{v}); t != nil {
							th = t
							goto throw
						}
					} else if t := rt.enter(sf, ObjectValue(o), []Value{v}, base+f.nregs, -1, false); t != nil {
						th = t
						goto throw
					}
					continue outer
				}
				switch rt.setMiss(o, f.names[in.c], v, ic) {
				case missDone:
					continue
				case missRedo:
					pc--
					continue
				}
				fr.pc = int32(pc)
				if t := rt.set(o, f.names[in.c], v); t != nil {
					th = t
					goto throw
				}
				continue outer
			case opGetE:
				o := ld(in.b).Object()
				k := ld(in.c)
				if o != nil && o.array && k.ref == pInt {
					if i := k.int(); i >= 0 && int(i) < len(o.elems) {
						regs[in.a] = o.elems[i]
					} else {
						regs[in.a] = Undefined
					}
					continue
				}
				fr.pc = int32(pc)
				v, t := rt.getElem(o, k)
				if t != nil {
					th = t
					goto throw
				}
				rt.stack[base+int(in.a)] = v
				continue outer
			case opSetE:
				o := ld(in.b).Object()
				k := ld(in.c)
				v := ld(in.a)
				if o != nil && o.array && k.ref == pInt {
					if i := k.int(); i >= 0 && int(i) < len(o.elems) {
						o.elems[i] = v
						continue
					}
				}
				fr.pc = int32(pc)
				if t := rt.setElem(o, k, v); t != nil {
					th = t
					goto throw
				}
				continue outer
			case opCall, opNew:
				callee := regs[in.b].Object()
				if callee == nil || !callee.isFn {
					th = rt.typeError("not a function")
					goto throw
				}
				args := regs[in.c : in.c+in.d]
				this := regs[in.c-1]
				if in.op == opNew {
					if callee.fn == nil {
						fr.pc = int32(pc)
						v, t := callee.native(rt, Undefined, args)
						if t != nil {
							th = t
							goto throw
						}
						rt.stack[base+int(in.a)] = v
						continue outer
					}
					this = ObjectValue(rt.newObject(rt.rootFor(rt.fnPrototype(callee))))
				} else if callee.retarget {
					// (f.call(t, …) or f.apply(t, array): f, called at once)
					callee, this, args = rt.applyTarget(callee, this, args)
				}
				fr.pc = int32(pc)
				if callee.fn != nil {
					if t := rt.enter(callee, this, args, base+f.nregs, in.a, in.op == opNew); t != nil {
						th = t
						goto throw
					}
				} else {
					v, t := callee.native(rt, this, args)
					if t != nil {
						th = t
						goto throw
					}
					rt.stack[base+int(in.a)] = v
				}
				continue outer
			case opRet:
				v := ld(in.b)
				if fr.construct && v.Object() == nil {
					v = fr.this
				}
				ret := fr.ret
				rt.frames = rt.frames[:len(rt.frames)-1]
				if len(rt.frames) == entry {
					return v, nil
				}
				if ret >= 0 {
					c := &rt.frames[len(rt.frames)-1]
					rt.stack[int(c.base)+int(ret)] = v
				}
				continue outer
			case opThrow:
				th = &Throw{Value: ld(in.b)}
				goto throw
			case opInstanceOf:
				r, t := rt.instanceOf(ld(in.b), ld(in.c))
				if t != nil {
					th = t
					goto throw
				}
				regs[in.a] = Bool(r)
			case opClosure:
				o := rt.newObject(rt.fnRoot)
				o.isFn, o.fn, o.ctx = true, f.inner[in.b], ctx
				regs[in.a] = ObjectValue(o)
			case opObjLit:
				regs[in.a] = ObjectValue(rt.objLit(&f.objSites[in.b], regs[in.c:in.c+in.d]))
			case opArrLit:
				regs[in.a] = ObjectValue(rt.newArray(append([]Value(nil), regs[in.c:in.c+in.d]...)))
			case opThis:
				regs[in.a] = fr.this
			default:
				// (the rare ones: out of this loop's function, to keep it lean)
				fr.pc = int32(pc)
				t, reenter := rt.rareOp(fr, in, regs)
				if t != nil {
					th = t
					goto throw
				}
				if reenter {
					continue outer
				}
			}
		next:
		}
	throw:
		// th thrown at pc-1: to its handler, or out of run.
		fr.pc = int32(pc)
		if !rt.unwind(th.Value, entry) {
			return Undefined, th
		}
	}
}

// applyTarget is f.call(t, …)'s or f.apply(t, array)'s f, t and
// arguments, for the call to call f at once (or callee, this and args,
// as they are).
func (rt *Runtime) applyTarget(callee *Object, this Value, args []Value) (*Object, Value, []Value) {
	t := this.Object()
	if t == nil || t.fn == nil {
		return callee, this, args
	}
	orig := this
	this = Undefined
	if len(args) > 0 {
		this = args[0]
	}
	if callee == rt.callFn {
		if len(args) > 0 {
			args = args[1:]
		}
		return t, this, args
	}
	var l []Value
	if len(args) > 1 && args[1].ref != nil && args[1].ref != pNull {
		a := args[1].Object()
		if a == nil || !a.array {
			return callee, orig, args
		}
		l = a.elems
	}
	return t, this, l
}

// rareOp does the instructions kept out of run's loop. reenter: the
// frame's state changed (a frame pushed, or its context).
func (rt *Runtime) rareOp(fr *frame, in *instr, regs []Value) (th *Throw, reenter bool) {
	f := fr.f
	ld := func(x int32) Value {
		if x >= 0 {
			return regs[x]
		}
		return f.consts[-1-x]
	}
	fargs := rt.stack[fr.base-fr.nargs : fr.base]
	switch in.op {
	case opPushCtx:
		fr.ctx = newContext(fr.ctx, int(in.a))
		fr.depth++
		return nil, true
	case opPopCtx:
		fr.ctx = fr.ctx.parent
		fr.depth--
		return nil, true
	case opCopyCtx:
		c := newContext(fr.ctx.parent, len(fr.ctx.vals))
		copy(c.vals, fr.ctx.vals)
		fr.ctx = c
		return nil, true
	case opArgs:
		regs[in.a] = ObjectValue(rt.newArgs(fargs))
	case opArgsLen:
		regs[in.a] = Int(int32(len(fargs)))
	case opArgsGet:
		k := ld(in.b)
		if f := k.ToFloat(); f >= 0 && f < float64(len(fargs)) && f == math.Trunc(f) {
			regs[in.a] = fargs[int(f)]
		} else {
			regs[in.a] = Undefined
		}
	case opDelP, opDelE:
		o := ld(in.b).Object()
		if o == nil {
			return rt.typeError("delete of a non-object's property"), false
		}
		if in.op == opDelP {
			rt.deleteProp(o, f.names[in.c])
		} else if k := ld(in.c); o.array && k.ref == pInt {
			// (no holes here: undefined)
			if i := k.int(); i >= 0 && int(i) < len(o.elems) {
				o.elems[i] = Undefined
			}
		} else {
			rt.deleteProp(o, toKey(k))
		}
		regs[in.a] = True
	case opForInKeys:
		var keys []Value
		if o := ld(in.b).Object(); o != nil {
			seen := map[string]bool{}
			for p := o; p != nil; p = p.shape.proto {
				keys = ownKeys(p, keys, seen)
			}
		}
		regs[in.a] = ObjectValue(rt.newArray(keys))
	case opSuper:
		if fr.fn.home == nil {
			panic(fmt.Errorf("super outside a method"))
		}
		if p := fr.fn.home.shape.proto; p != nil {
			regs[in.a] = ObjectValue(p)
		} else {
			regs[in.a] = Null
		}
	case opSuperCall:
		// The parent constructor, on this (made by new with the new
		// target's prototype already: the parent doesn't make it).
		parent := fr.fn.shape.proto
		if parent == nil || parent.fn == nil {
			return rt.typeError("super constructor is not a JS class"), false
		}
		regs[in.a] = fr.this
		return rt.enter(parent, fr.this, regs[in.c:in.c+in.d], int(fr.base)+f.nregs, -1, false), true
	case opExtend:
		k := regs[in.a].Object()
		var p *Object
		if in.b >= 0 {
			p = regs[in.b].Object()
		} else {
			p = f.consts[-1-in.b].Object()
		}
		if p == nil || !p.isFn {
			return rt.typeError("class extends a non-constructor"), false
		}
		// k's [[Prototype]] is p (statics inherited), and k.prototype's
		// is p.prototype.
		if len(k.shape.keys) != 0 {
			panic(fmt.Errorf("extend of a function with properties"))
		}
		k.shape = rt.rootFor(p)
		kp := rt.newObject(rt.rootFor(rt.fnPrototype(p)))
		rt.hide(kp, "constructor", ObjectValue(k))
		rt.hide(k, "prototype", ObjectValue(kp))
	case opMethod:
		m := regs[in.a].Object()
		h := regs[in.b].Object()
		m.home = h
		if in.d == 0 {
			rt.defineFlags(h, f.names[in.c], ObjectValue(m), flagHidden)
		} else {
			rt.defineAccessor(h, f.names[in.c], m, in.d, flagHidden)
		}
	default:
		panic(fmt.Errorf("bad op %d", in.op))
	}
	return nil, false
}

func (rt *Runtime) objLit(site *objSite, vals []Value) *Object {
	if site.shape == nil {
		s := rt.objRoot
		for i, k := range site.keys {
			if site.slot[i] == len(s.keys) {
				s = s.withKind(k, site.kinds[i] != 0)
			}
		}
		site.shape = s
	}
	var o *Object
	if n := len(site.shape.keys); n <= 4 {
		o = rt.newObject(site.shape)
	} else {
		o = &Object{kind: hObject, shape: site.shape, slots: make([]Value, n)}
	}
	if site.shape.flags == nil {
		copy(o.slots, vals)
		return o
	}
	for i, v := range vals {
		j := site.slot[i]
		switch site.kinds[i] {
		case 0:
			o.slots[j] = v
		default:
			var acc *Accessor
			if o.slots[j].ref == nil {
				acc = &Accessor{kind: hAccessor}
				o.slots[j] = acc.value()
			} else {
				acc = accessorOf(o.slots[j])
			}
			if site.kinds[i] == 1 {
				acc.get = v.Object()
			} else {
				acc.set = v.Object()
			}
		}
	}
	return o
}

// getMiss caches where o's k is, if it's anywhere, and is its value (a
// data property's; redo: an accessor's, for the cache to call; slow:
// not cached, o a dictionary, for get to do).
func (rt *Runtime) getMiss(o *Object, k string, ic *propIC) (v Value, redo, slow bool) {
	if o.shape.dict {
		return Undefined, false, true
	}
	if o.array && k == "length" {
		ic.add(icEntry{shape: o.shape, idx: -1, acc: true})
		return Int(int32(len(o.elems))), false, false
	}
	p, i := rt.find(o, k)
	if p == nil {
		return Undefined, false, false
	}
	e := icEntry{shape: o.shape, idx: int32(i), acc: p.shape.isAcc(i)}
	if p != o {
		e.holder, e.epoch = p, rt.epoch
	}
	ic.add(e)
	if e.acc {
		return Undefined, true, false
	}
	return p.slots[i], false, false
}

const (
	missSlow = iota // not cached: the slow way
	missDone        // cached and done
	missRedo        // cached (a setter): again, for the cache to call it
)

// setMiss caches how o.k = v is done: a slot of o's, a setter, or the
// slot added (no setter on o's chain); and does it, but for a setter.
func (rt *Runtime) setMiss(o *Object, k string, v Value, ic *propIC) int {
	s := o.shape
	if o.proto || o.isFn || s.dict {
		// (a prototype's adds bump the epoch, a dictionary's not cached)
		return missSlow
	}
	p, i := rt.find(o, k)
	switch {
	case p == o && !s.isAcc(i):
		ic.add(icEntry{shape: s, idx: int32(i)})
		o.slots[i] = v
		return missDone
	case p != nil && p.shape.isAcc(i):
		e := icEntry{shape: s, idx: int32(i), acc: true}
		if p != o {
			e.holder, e.epoch = p, rt.epoch
		}
		ic.add(e)
		return missRedo
	}
	if len(s.keys) >= dictAfter {
		return missSlow // (the add makes it a dictionary)
	}
	t := s.with(k)
	ic.add(icEntry{shape: s, to: t, idx: int32(len(s.keys)), epoch: rt.epoch})
	o.shape = t
	o.addSlot(v)
	return missDone
}

func (rt *Runtime) instanceOf(v, c Value) (bool, *Throw) {
	f := c.Object()
	if f == nil || !f.isFn {
		return false, rt.typeError("right side of instanceof is not callable")
	}
	pv, th := rt.get(f, "prototype")
	if th != nil {
		return false, th
	}
	p := pv.Object()
	o := v.Object()
	if o == nil {
		return false, nil
	}
	for q := o.shape.proto; q != nil; q = q.shape.proto {
		if q == p {
			return true, nil
		}
	}
	return false, nil
}

func (rt *Runtime) getElem(o *Object, k Value) (Value, *Throw) {
	if o == nil {
		return Undefined, rt.typeError("element of a non-object")
	}
	if o.array && (k.ref == pInt || k.ref == pFloat) {
		f := k.ToFloat()
		if i := int(f); float64(i) == f && i >= 0 && i < len(o.elems) {
			return o.elems[i], nil
		}
		return Undefined, nil
	}
	return rt.get(o, toKey(k))
}

func (rt *Runtime) setElem(o *Object, k Value, v Value) *Throw {
	if o == nil {
		return rt.typeError("element of a non-object")
	}
	if o.array && (k.ref == pInt || k.ref == pFloat) {
		f := k.ToFloat()
		if i := int(f); float64(i) == f && i >= 0 && i < 1<<26 {
			if i >= len(o.elems) {
				o.elems = append(o.elems, make([]Value, i+1-len(o.elems))...)
			}
			o.elems[i] = v
			return nil
		}
	}
	return rt.set(o, toKey(k), v)
}

func toKey(k Value) string {
	switch k.ref {
	case nil:
		return "undefined"
	case pNull:
		return "null"
	case pBool:
		if k.bits != 0 {
			return "true"
		}
		return "false"
	case pInt:
		return strconv.Itoa(int(k.int()))
	case pFloat:
		return strconv.FormatFloat(k.float(), 'g', -1, 64)
	}
	if s, ok := k.str(); ok {
		return s
	}
	return "[object Object]"
}

func (rt *Runtime) add(a, b Value) Value {
	as, aok := a.str()
	bs, bok := b.str()
	if aok || bok {
		if !aok {
			as = toKey(a)
		}
		if !bok {
			bs = toKey(b)
		}
		return StringValue(as + bs)
	}
	return Float(a.ToFloat() + b.ToFloat())
}

func (v Value) str() (string, bool) {
	if v.isHeap() && *(*uint8)(v.ref) == hString {
		return (*String)(v.ref).s, true
	}
	return "", false
}

func compare(op uint8, a, b Value) bool {
	x, y := a.ToFloat(), b.ToFloat()
	switch op {
	case opLt:
		return x < y
	case opLe:
		return x <= y
	case opGt:
		return x > y
	}
	return x >= y
}
