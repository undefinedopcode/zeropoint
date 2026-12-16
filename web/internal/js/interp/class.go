package interp

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// makeClass is OpClass: the constructor F (into a) and its prototype
// (into a+1), F's parent the class it extends (or Function.prototype).
func (rt *Runtime) makeClass(fr *frame, a int32, ops []uint32, ld func(uint32) value.Value) (value.Value, int32, *Throw) {
	protoParent, ctorParent := rt.ObjectProto, rt.FunctionProto
	derived := ops[2] == 1
	if derived {
		h := ld(ops[1])
		if h.IsNull() {
			protoParent = nil
		} else {
			hf := fnOfValue(h)
			if hf == nil || !hf.IsConstructor() {
				return value.Hole, -1, rt.typeError("Class extends value %s is not a constructor or null", rt.describe(h))
			}
			pp, th := rt.Get(h, rt.atoms.prototype)
			if th != nil {
				return value.Hole, -1, th
			}
			if !isObject(pp) && !pp.IsNull() {
				return value.Hole, -1, rt.typeError("Class extends value does not have valid prototype property %s", rt.describe(pp))
			}
			protoParent, ctorParent = object.Of(pp), &hf.Object
		}
	}
	proto := object.New(rt.Realm, protoParent)
	name := ld(ops[3])
	var F *Function
	length := 0
	if i := int32(ops[0]); i >= 0 {
		code := fr.f.Inner[i]
		F = &Function{code: code, ctx: fr.ctx}
		length = code.Length
	} else {
		F = &Function{}
		F.alt = &fnAlt{realm: rt.realmID, ref: rt.cur, src: rt.classSource(fr, ops), class: true, native: func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
			return value.Undefined, rt.typeError("Class constructor %s cannot be invoked without 'new'", atom.StringOf(name))
		}}
		if derived {
			// constructor(...args) { super(...args) }
			F.alt.ctor = func(rt *Runtime, args []value.Value, newTarget *object.Object) (value.Value, *Throw) {
				pf := fnOf(F.Proto())
				if pf == nil || !pf.IsConstructor() {
					return value.Undefined, rt.typeError("Super constructor is not a constructor")
				}
				v, th := rt.construct(pf, args, newTarget)
				if th == nil {
					th = rt.initFields(F, v)
				}
				return v, th
			}
		} else {
			F.alt.ctor = func(rt *Runtime, _ []value.Value, newTarget *object.Object) (value.Value, *Throw) {
				o, th := rt.ordinaryCreateFromConstructor(newTarget, rt.ObjectProto)
				if th != nil {
					return value.Undefined, th
				}
				return o.Value(), rt.initFields(F, o.Value())
			}
		}
	}
	sh := rt.Realm.RootShape(ctorParent).WithProperty(rt.atoms.length, object.Configurable).WithProperty(rt.atoms.name, object.Configurable).WithProperty(rt.atoms.prototype, 0)
	F.InitWithShape(sh, []value.Value{value.Int(int32(length)), name, proto.Value()})
	F.SetCallable()
	proto.DefineOwnProperty(rt.atoms.constructor, object.Property{Value: F.Value(), Flags: object.Writable | object.Configurable})
	c := &rt.frames[len(rt.frames)-1]
	rt.stack[int(c.base)+int(a)+1] = proto.Value()
	return F.Value(), -1, nil
}

// superCall is super(args) in a derived class's constructor: the parent
// constructs this, with the same new.target.
func (rt *Runtime) superCall(fr *frame, args []value.Value) (value.Value, int32, *Throw) {
	pf := fnOf(fr.fn.Proto())
	if pf == nil || !pf.IsConstructor() {
		return value.Hole, -1, rt.typeError("Super constructor %s of anonymous class is not a constructor", rt.describe(fr.fn.Proto().Value()))
	}
	newTarget := object.Of(fr.this)
	idx := len(rt.frames) - 1
	this, th := rt.construct(pf, append([]value.Value(nil), args...), newTarget)
	if th != nil {
		return value.Hole, -1, th
	}
	fr = &rt.frames[idx]
	if fr.flags&frThisBound != 0 {
		return value.Hole, -1, rt.referenceError("Super constructor may only be called once")
	}
	fr.this = this
	fr.flags |= frThisBound
	return this, -1, nil
}

// superCallArrow is super(args) in an arrow in derived constructor
// ctor, whose new.target is nt: its frame's this is bound.
func (rt *Runtime) superCallArrow(ctor *Function, nt *object.Object, args []value.Value) (value.Value, int32, *Throw) {
	pf := fnOf(ctor.Proto())
	if pf == nil || !pf.IsConstructor() {
		return value.Hole, -1, rt.typeError("Super constructor %s of anonymous class is not a constructor", rt.describe(ctor.Proto().Value()))
	}
	this, th := rt.construct(pf, args, nt)
	if th != nil {
		return value.Hole, -1, th
	}
	for i := len(rt.frames) - 1; i >= 0; i-- {
		if fr := &rt.frames[i]; fr.fn == ctor && fr.flags&frDerived != 0 {
			if fr.flags&frThisBound != 0 {
				break
			}
			fr.this = this
			fr.flags |= frThisBound
			if th := rt.initFields(ctor, this); th != nil {
				return value.Hole, -1, th
			}
			return this, -1, nil
		}
	}
	return value.Hole, -1, rt.referenceError("Super constructor may only be called once")
}

// setWithReceiver is OrdinarySet: o[key] = v with receiver as setters'
// this and as the object a data property is set on; a failure throws
// in strict code.
func (rt *Runtime) setWithReceiver(o *object.Object, key atom.Atom, v, receiver value.Value, strict bool) *Throw {
	ok, th := rt.ordinarySet(o, key, v, receiver)
	if th == nil && !ok && strict {
		return rt.typeError("Cannot assign to read only property '%s' of %s", rt.Atoms.Name(key), rt.typeName(receiver))
	}
	return th
}

// ordinarySet is OrdinarySet (o nil: no prototype): false if it isn't
// allowed.
func (rt *Runtime) ordinarySet(o *object.Object, key atom.Atom, v, receiver value.Value) (bool, *Throw) {
	for p := o; p != nil; p = p.Proto() {
		if p.IsProxy() {
			return rt.proxySet(p, key, v, receiver)
		}
		if p.Class() == rt.taClass {
			if _, ok := rt.numericKey(key); ok {
				return rt.taSet(p, key, v, receiver)
			}
		}
		prop, ok := p.GetOwnProperty(key)
		if !ok {
			continue
		}
		if prop.IsAccessor() {
			if prop.Setter.IsUndefined() {
				return false, nil
			}
			_, th := rt.Call(prop.Setter, receiver, []value.Value{v})
			return th == nil, th
		}
		if prop.Flags&object.Writable == 0 {
			return false, nil
		}
		break
	}
	return rt.setOnReceiver(key, v, receiver)
}

// setOnReceiver is the end of OrdinarySet once a writable data property
// (or none) is found: receiver[key] = v as a data property.
func (rt *Runtime) setOnReceiver(key atom.Atom, v, receiver value.Value) (bool, *Throw) {
	ro := object.Of(receiver)
	if ro == nil {
		return false, nil
	}
	prop, ok, th := rt.getOwnProperty(ro, key)
	if th != nil {
		return false, th
	}
	if ok {
		if prop.IsAccessor() || prop.Flags&object.Writable == 0 {
			return false, nil
		}
		return rt.defineOwn(ro, key, descriptor{Property: object.Property{Value: v}, has: hasValue})
	}
	if ro.IsProxy() {
		return rt.defineOwn(ro, key, descriptor{Property: object.Property{Value: v, Flags: object.Default}, has: hasValue | hasWritable | hasEnumerable | hasConfigurable})
	}
	if !ro.Extensible() {
		return false, nil
	}
	return createDataProperty(ro, key, v), nil
}

// derivedRet is OpDerivedRet: what a derived class's constructor
// returning v gives. An error pops the frame: it's thrown in the
// caller, at its new.
func (rt *Runtime) derivedRet(fr *frame, v value.Value) (value.Value, int32, *Throw) {
	if isObject(v) {
		return v, -1, nil
	}
	v, th := rt.derivedResult(fr, v)
	if th != nil {
		rt.frames = rt.frames[:len(rt.frames)-1]
		return value.Hole, -1, th
	}
	return v, -1, nil
}

func (rt *Runtime) derivedResult(fr *frame, v value.Value) (value.Value, *Throw) {
	if !v.IsUndefined() {
		return value.Undefined, rt.typeError("Derived constructors may only return object or undefined")
	}
	if fr.flags&frThisBound == 0 {
		return value.Undefined, rt.referenceError("Must call super constructor in derived class before accessing 'this' or returning from derived constructor")
	}
	return fr.this, nil
}

// superGet is super[key] in a method: from its home object's prototype,
// with this as the receiver.
func (rt *Runtime) superGet(fr *frame, key atom.Atom) (value.Value, int32, *Throw) {
	if fr.flags&frDerived != 0 && fr.flags&frThisBound == 0 {
		return value.Hole, -1, rt.referenceError("Must call super constructor in derived class before accessing 'this' or returning from derived constructor")
	}
	return rt.superGetThis(fr, key, fr.this)
}

// homeOf is the home object of fr's function (nil: none).
func (rt *Runtime) homeOf(fr *frame) *object.Object {
	if fr.fn.alt != nil && fr.fn.alt.home != nil {
		return fr.fn.alt.home
	}
	if fr.f.Class != 0 {
		// (a constructor's home is its prototype)
		if p, ok := fr.fn.Get(rt.atoms.prototype); ok {
			return object.Of(p)
		}
	}
	return nil
}

// superGetThis is super[key] with receiver this.
func (rt *Runtime) superGetThis(fr *frame, key atom.Atom, this value.Value) (value.Value, int32, *Throw) {
	p, th := rt.superBase(fr)
	if th != nil {
		return value.Hole, -1, th
	}
	v, th := rt.getProp(this, p, key)
	return v, -1, th
}

// superBase is GetSuperBase, as GetValue and PutValue need it: an
// object.
func (rt *Runtime) superBase(fr *frame) (*object.Object, *Throw) {
	home := rt.homeOf(fr)
	if home == nil {
		return nil, rt.typeError("'super' keyword unexpected here")
	}
	p := home.Proto()
	if p == nil {
		return nil, rt.typeError("Cannot read properties of null (super)")
	}
	return p, nil
}

// superGetKey is super[kv] with this: the base is found before the key
// is converted (which may change it). Its key is also returned.
func (rt *Runtime) superGetKey(fr *frame, kv, this value.Value) (value.Value, atom.Atom, *Throw) {
	p, th := rt.superBase(fr)
	if th != nil {
		return value.Hole, 0, th
	}
	k, th := rt.ToPropertyKey(kv)
	if th != nil {
		return value.Hole, 0, th
	}
	v, th := rt.getProp(this, p, k)
	return v, k, th
}

// newThis is the this new callee starts with: a new object, or for a
// derived class's constructor new.target (till super() makes this).
func (rt *Runtime) newThis(callee *Function) (value.Value, *Throw) {
	if callee.code.Class == 2 {
		return callee.Value(), nil
	}
	o, th := rt.ordinaryCreateFromConstructor(&callee.Object, rt.ObjectProto)
	if th != nil {
		return value.Undefined, th
	}
	return o.Value(), nil
}

// classSource is a class's source text, from OpClass's operands: none
// for the engine's own (built-in) code, as for its functions.
func (rt *Runtime) classSource(fr *frame, ops []uint32) string {
	c := fr.f
	start, end := int(int32(ops[4])), int(int32(ops[5]))
	if c == nil || c.Source == nil || start < 0 || end <= start || end > len(*c.Source) {
		return ""
	}
	if c.File != nil && rt.builtinFiles[c.File.Name()] {
		return ""
	}
	return (*c.Source)[start:end]
}
