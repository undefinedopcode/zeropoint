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
	pc        int
	base      int
	this      Value
	ctx       *Context
	ret       int32 // the caller's register for the result
	construct bool
}

type Runtime struct {
	stack       []Value
	frames      []frame
	epoch       uint32
	interrupted uint32
	backEdges   uint32

	nullRoot, objRoot, fnRoot, arrRoot *Shape
	objProto, fnProto, arrProto        *Object
	callFn                             *Object
	globals                            map[string]Value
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
	rt.arrRoot = rt.rootFor(rt.arrProto)

	rt.callFn = rt.native(func(rt *Runtime, this Value, args []Value) Value {
		f := this.Object()
		if f == nil {
			panic(fmt.Errorf("call of a non-function"))
		}
		t := Undefined
		if len(args) > 0 {
			t, args = args[0], args[1:]
		}
		return rt.Call(f, t, args...)
	})
	rt.set(rt.fnProto, "call", ObjectValue(rt.callFn))

	object := rt.native(nil)
	rt.set(object, "create", ObjectValue(rt.native(func(rt *Runtime, this Value, args []Value) Value {
		return ObjectValue(rt.newObject(rt.rootFor(args[0].Object())))
	})))
	rt.globals["Object"] = ObjectValue(object)
	rt.globals["Array"] = ObjectValue(rt.native(func(rt *Runtime, this Value, args []Value) Value {
		if len(args) == 1 && args[0].isInt() {
			return ObjectValue(rt.newArray(make([]Value, args[0].int())))
		}
		return ObjectValue(rt.newArray(append([]Value(nil), args...)))
	}))
	return rt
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

// Run runs a compiled program.
func (rt *Runtime) Run(f *Func) (Value, error) {
	o := rt.newObject(rt.fnRoot)
	o.isFn, o.fn = true, f
	return rt.CallErr(o, Undefined)
}

// CallErr is Call with its panics (unsupported things) returned.
func (rt *Runtime) CallErr(f *Object, this Value, args ...Value) (v Value, err error) {
	n := len(rt.frames)
	defer func() {
		if r := recover(); r != nil {
			rt.frames = rt.frames[:n]
			err = fmt.Errorf("%v", r)
		}
	}()
	return rt.Call(f, this, args...), nil
}

// Call calls f: a JS function runs in the interpreter's loop till it
// returns.
func (rt *Runtime) Call(f *Object, this Value, args ...Value) Value {
	if f.native != nil {
		return f.native(rt, this, args)
	}
	if f.fn == nil {
		panic(fmt.Errorf("not a function"))
	}
	entry := len(rt.frames)
	base := 0
	if entry > 0 {
		top := &rt.frames[entry-1]
		base = top.base + top.f.nregs
	}
	rt.enter(f, this, args, base, -1, false)
	return rt.run(entry)
}

// enter pushes a frame for f, its registers at base.
func (rt *Runtime) enter(fo *Object, this Value, args []Value, base int, ret int32, construct bool) {
	f := fo.fn
	need := base + f.nregs
	if need > len(rt.stack) {
		s := make([]Value, 2*need)
		copy(s, rt.stack)
		rt.stack = s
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
	rt.frames = append(rt.frames, frame{fn: fo, f: f, base: base, this: this, ctx: ctx, ret: ret, construct: construct})
}

func (rt *Runtime) Interrupt() { atomic.StoreUint32(&rt.interrupted, 1) }

func (rt *Runtime) run(entry int) Value {
outer:
	for {
		fr := &rt.frames[len(rt.frames)-1]
		f := fr.f
		code := f.code
		consts := f.consts
		base := fr.base
		regs := rt.stack[base : base+f.nregs : base+f.nregs]
		ctx := fr.ctx
		pc := fr.pc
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
					panic(fmt.Errorf("%s is not defined", f.names[in.c]))
				}
				regs[in.a] = v
			case opSetG:
				rt.globals[f.names[in.c]] = ld(in.b)
			case opGetP:
				o := ld(in.b).Object()
				if o == nil {
					panic(fmt.Errorf("property %s of a non-object", f.names[in.c]))
				}
				ic := &f.ics[in.d]
				s := o.shape
				for i := range ic.e {
					e := &ic.e[i]
					if e.shape == s {
						if e.holder == nil {
							regs[in.a] = o.slots[e.idx]
							goto next
						}
						if e.epoch == rt.epoch {
							regs[in.a] = e.holder.slots[e.idx]
							goto next
						}
						break
					}
				}
				regs[in.a] = rt.getMiss(o, f.names[in.c], ic)
			case opSetP:
				o := ld(in.b).Object()
				if o == nil {
					panic(fmt.Errorf("property %s of a non-object", f.names[in.c]))
				}
				v := ld(in.a)
				ic := &f.ics[in.d]
				s := o.shape
				for i := range ic.e {
					e := &ic.e[i]
					if e.shape == s {
						if e.to == nil {
							o.slots[e.idx] = v
						} else {
							o.shape = e.to
							o.slots = append(o.slots, v)
						}
						goto next
					}
				}
				rt.setMiss(o, f.names[in.c], v, ic)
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
				regs[in.a] = rt.getElem(o, k)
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
				rt.setElem(o, k, v)
			case opCall, opNew:
				callee := regs[in.b].Object()
				if callee == nil {
					panic(fmt.Errorf("not a function"))
				}
				args := regs[in.c : in.c+in.d]
				this := regs[in.c-1]
				if in.op == opNew {
					if callee.fn == nil {
						fr.pc = pc
						rt.stack[base+int(in.a)] = callee.native(rt, Undefined, args)
						continue outer
					}
					this = ObjectValue(rt.newObject(rt.rootFor(rt.fnPrototype(callee))))
				} else if callee == rt.callFn {
					// (f.call(t, …): f, called at once)
					if t := this.Object(); t != nil && t.fn != nil {
						callee, this = t, Undefined
						if len(args) > 0 {
							this, args = args[0], args[1:]
						}
					}
				}
				fr.pc = pc
				if callee.fn != nil {
					rt.enter(callee, this, args, base+f.nregs, in.a, in.op == opNew)
				} else {
					rt.stack[base+int(in.a)] = callee.native(rt, this, args)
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
					return v
				}
				c := &rt.frames[len(rt.frames)-1]
				rt.stack[c.base+int(ret)] = v
				continue outer
			case opClosure:
				o := rt.newObject(rt.fnRoot)
				o.isFn, o.fn, o.ctx = true, f.inner[in.b], ctx
				regs[in.a] = ObjectValue(o)
			case opObjLit:
				site := &f.objSites[in.b]
				if site.shape == nil {
					s := rt.objRoot
					for _, k := range site.keys {
						s = s.with(k)
					}
					site.shape = s
				}
				var o *Object
				if n := len(site.keys); n <= 4 {
					o = rt.newObject(site.shape)
				} else {
					o = &Object{kind: hObject, shape: site.shape, slots: make([]Value, n)}
				}
				copy(o.slots, regs[in.c:in.c+in.d])
				regs[in.a] = ObjectValue(o)
			case opArrLit:
				regs[in.a] = ObjectValue(rt.newArray(append([]Value(nil), regs[in.c:in.c+in.d]...)))
			case opThis:
				regs[in.a] = fr.this
			default:
				panic(fmt.Errorf("bad op %d", in.op))
			}
		next:
		}
	}
}

func (rt *Runtime) getMiss(o *Object, k string, ic *propIC) Value {
	if o.isFn && k == "prototype" && o.fn != nil {
		rt.fnPrototype(o)
	}
	for p := o; p != nil; p = p.shape.proto {
		if i := p.shape.lookup(k); i >= 0 {
			e := icEntry{shape: o.shape, idx: int32(i)}
			if p != o {
				e.holder, e.epoch = p, rt.epoch
			}
			ic.add(e)
			return p.slots[i]
		}
	}
	return Undefined
}

func (rt *Runtime) setMiss(o *Object, k string, v Value, ic *propIC) {
	s := o.shape
	if i := s.lookup(k); i >= 0 {
		ic.add(icEntry{shape: s, idx: int32(i)})
		o.slots[i] = v
		return
	}
	if o.proto || o.isFn {
		rt.set(o, k, v)
		return
	}
	t := s.with(k)
	ic.add(icEntry{shape: s, to: t, idx: int32(len(s.keys))})
	o.shape = t
	o.addSlot(v)
}

func (rt *Runtime) getElem(o *Object, k Value) Value {
	if o == nil {
		panic(fmt.Errorf("element of a non-object"))
	}
	if o.array && (k.ref == pInt || k.ref == pFloat) {
		f := k.ToFloat()
		if i := int(f); float64(i) == f && i >= 0 && i < len(o.elems) {
			return o.elems[i]
		}
		return Undefined
	}
	return rt.get(o, toKey(k))
}

func (rt *Runtime) setElem(o *Object, k Value, v Value) {
	if o == nil {
		panic(fmt.Errorf("element of a non-object"))
	}
	if o.array && (k.ref == pInt || k.ref == pFloat) {
		f := k.ToFloat()
		if i := int(f); float64(i) == f && i >= 0 && i < 1<<26 {
			if i >= len(o.elems) {
				o.elems = append(o.elems, make([]Value, i+1-len(o.elems))...)
			}
			o.elems[i] = v
			return
		}
	}
	rt.set(o, toKey(k), v)
}

func toKey(k Value) string {
	switch k.ref {
	case pInt:
		return strconv.Itoa(int(k.int()))
	case pFloat:
		return strconv.FormatFloat(k.float(), 'g', -1, 64)
	}
	if k.isHeap() && *(*uint8)(k.ref) == hString {
		return (*String)(k.ref).s
	}
	panic(unsupported("property key"))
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
