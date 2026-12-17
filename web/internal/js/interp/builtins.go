package interp

import (
	"math"
	"math/rand/v2"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// The built-in objects this phase needs: the core of Object, Function,
// Array, String, Number, Boolean, Math and the errors. (Phase 3 moves
// them to their own package and does the rest.)

func arg(args []value.Value, i int) value.Value {
	if i < len(args) {
		return args[i]
	}
	return value.Undefined
}

func (rt *Runtime) key(s string) atom.Atom { return rt.Atoms.InternString(s) }

// method defines a built-in method on o.
func (rt *Runtime) method(o *object.Object, name string, length int, fn Native) *Function {
	f := rt.NewNative(name, length, fn)
	o.DefineOwnProperty(rt.key(name), object.Property{Value: f.Value(), Flags: object.Writable | object.Configurable})
	return f
}

// hidden defines a writable, configurable, non-enumerable property.
func (rt *Runtime) hidden(o *object.Object, name string, v value.Value) {
	o.DefineOwnProperty(rt.key(name), object.Property{Value: v, Flags: object.Writable | object.Configurable})
}

// constant defines a read-only, non-enumerable, non-configurable one.
func (rt *Runtime) constant(o *object.Object, name string, v value.Value) {
	o.DefineOwnProperty(rt.key(name), object.Property{Value: v})
}

func (rt *Runtime) setup() {
	r := rt.Realm
	a := &rt.atoms
	rt.ObjectProto = object.New(r, nil)

	// Function.prototype is itself a function (that does nothing).
	fp := &Function{alt: &fnAlt{realm: rt.realmID, ref: rt.cur, native: func(*Runtime, value.Value, []value.Value) (value.Value, *Throw) { return value.Undefined, nil }}}
	s := r.RootShape(rt.ObjectProto).WithProperty(a.length, object.Configurable).WithProperty(a.name, object.Configurable)
	fp.InitWithShape(s, []value.Value{value.Int(0), atom.Empty.Value()})
	fp.SetCallable()
	rt.FunctionProto = &fp.Object
	rt.fnShape = r.RootShape(rt.FunctionProto).WithProperty(a.length, object.Configurable).WithProperty(a.name, object.Configurable)
	rt.ctorShape = rt.fnShape.WithProperty(a.prototype, object.Writable)
	rt.protoShape = r.RootShape(rt.ObjectProto).WithProperty(a.constructor, object.Writable|object.Configurable)

	rt.Global = object.New(r, rt.ObjectProto)
	g := rt.Global
	rt.hidden(g, "globalThis", g.Value())
	rt.constant(g, "undefined", value.Undefined)
	rt.constant(g, "NaN", value.Float(math.NaN()))
	rt.constant(g, "Infinity", value.Float(math.Inf(1)))

	rt.thrower = rt.NewNative("", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		if f := fnOfValue(this); f != nil && f.code != nil && !f.code.Strict && !f.code.Arrow && !f.code.Method && !f.code.Generator && !f.code.Async {
			// (Function.prototype's caller and arguments, on a sloppy
			// function: not kept, so undefined)
			return value.Undefined, nil
		}
		return value.Undefined, rt.typeError("'caller', 'callee', and 'arguments' properties may not be accessed on strict mode functions or the arguments objects for calls to them")
	})
	setIntegrity(&rt.thrower.Object, true) // (%ThrowTypeError% is frozen)
	rt.thrower.PreventExtensions()

	rt.setupSymbols()
	rt.setupObject()
	rt.setupFunction()
	rt.setupArray()
	rt.setupString()
	rt.setupSymbol()
	rt.setupHasInstance()
	rt.setupIterators()
	rt.setupGenerators()
	rt.setupAnnexBAccessors()
	rt.setupMapSet()
	rt.setupIteratorHelpers()
	rt.setupBigInt()
	rt.setupWeakRefs()
	rt.setupTypedArrays()
	rt.setupReflect()
	rt.setupProxy()
	rt.setupRegExp()
	rt.setupDate()
	rt.setupPromise()
	rt.setupAsyncGenerators()
	rt.setupNumber()
	rt.setupBoolean()
	rt.setupErrors()
	rt.setupMath()
	rt.setupJSON()
	rt.setupGlobals()
	rt.shareParsers()
	rt.setupURI()
}

func (rt *Runtime) ctorGlobal(name string, length int, call Native, ctor NativeCtor, proto *object.Object) *Function {
	f := rt.NewNativeCtor(name, length, call, ctor, proto)
	rt.hidden(rt.Global, name, f.Value())
	return f
}

// ---- Object

func (rt *Runtime) setupObject() {
	op := rt.ObjectProto
	ctor := rt.ctorGlobal("Object", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		v := arg(args, 0)
		if v.IsNullish() {
			return rt.NewObject().Value(), nil
		}
		o, th := rt.ToObject(v)
		return o.Value(), th
	}, func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
		v := arg(args, 0)
		if v.IsNullish() || nt != nil && nt != rt.objectCtor {
			// (a subclass's super(): the argument is ignored)
			o, th := rt.ordinaryCreateFromConstructor(nt, rt.ObjectProto)
			if th != nil {
				return value.Undefined, th
			}
			return o.Value(), nil
		}
		o, th := rt.ToObject(v)
		return o.Value(), th
	}, op)
	c := &ctor.Object
	rt.objectCtor = c

	rt.method(op, "hasOwnProperty", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		key, th := rt.ToPropertyKey(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		o, th := rt.ToObject(this)
		if th != nil {
			return value.Undefined, th
		}
		_, ok, th := rt.getOwnProperty(o, key)
		return value.Bool(ok), th
	})
	rt.method(op, "isPrototypeOf", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		v := object.Of(arg(args, 0))
		if v == nil {
			return value.Bool(false), nil
		}
		o, th := rt.ToObject(this)
		if th != nil {
			return value.Undefined, th
		}
		for p := v; ; {
			if p, th = rt.getPrototypeOf(p); th != nil || p == nil {
				return value.False, th
			}
			if p == o {
				return value.Bool(true), nil
			}
		}
	})
	rt.method(op, "propertyIsEnumerable", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		key, th := rt.ToPropertyKey(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		o, th := rt.ToObject(this)
		if th != nil {
			return value.Undefined, th
		}
		p, ok, th := rt.getOwnProperty(o, key)
		return value.Bool(ok && p.Flags&object.Enumerable != 0), th
	})
	rt.objToString = rt.method(op, "toString", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		return rt.objectToString(this)
	})
	rt.method(op, "toLocaleString", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		m, th := rt.Get(this, rt.atoms.toString)
		if th != nil {
			return value.Undefined, th
		}
		return rt.Call(m, this, nil)
	})
	rt.method(op, "valueOf", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		o, th := rt.ToObject(this)
		if th != nil {
			return value.Undefined, th
		}
		return o.Value(), nil
	})

	rt.method(c, "getPrototypeOf", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		o, th := rt.ToObject(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		p, th := rt.getPrototypeOf(o)
		if th != nil || p == nil {
			return value.Null, th
		}
		return p.Value(), nil
	})
	rt.method(c, "setPrototypeOf", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		v, pv := arg(args, 0), arg(args, 1)
		if v.IsNullish() {
			return value.Undefined, rt.typeError("Object.setPrototypeOf called on null or undefined")
		}
		p := object.Of(pv)
		if p == nil && !pv.IsNull() {
			return value.Undefined, rt.typeError("Object prototype may only be an Object or null: %s", rt.shown(pv))
		}
		o := object.Of(v)
		if o == nil {
			return v, nil
		}
		ok, th := rt.setPrototypeOf(o, p)
		if th == nil && !ok {
			th = rt.protoRefused(o, p)
		}
		return v, th
	})
	rt.method(c, "create", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		pv := arg(args, 0)
		p := object.Of(pv)
		if p == nil && !pv.IsNull() {
			return value.Undefined, rt.typeError("Object prototype may only be an Object or null: %s", rt.shown(pv))
		}
		o := object.New(rt.Realm, p)
		if props := arg(args, 1); !props.IsUndefined() {
			if th := rt.defineProperties(o, props); th != nil {
				return value.Undefined, th
			}
		}
		return o.Value(), nil
	})
	rt.method(c, "defineProperty", 3, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		o := object.Of(arg(args, 0))
		if o == nil {
			return value.Undefined, rt.typeError("Object.defineProperty called on non-object")
		}
		key, th := rt.ToPropertyKey(arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		d, th := rt.toPropertyDescriptor(arg(args, 2))
		if th != nil {
			return value.Undefined, th
		}
		if th := rt.definePropertyOrThrow(o, key, d); th != nil {
			return value.Undefined, th
		}
		return o.Value(), nil
	})
	rt.method(c, "defineProperties", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		o := object.Of(arg(args, 0))
		if o == nil {
			return value.Undefined, rt.typeError("Object.defineProperties called on non-object")
		}
		return o.Value(), rt.defineProperties(o, arg(args, 1))
	})
	rt.method(c, "getOwnPropertyDescriptor", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		o, th := rt.ToObject(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		key, th := rt.ToPropertyKey(arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		p, ok, th := rt.getOwnProperty(o, key)
		if th != nil || !ok {
			return value.Undefined, th
		}
		return rt.fromPropertyDescriptor(p).Value(), nil
	})
	rt.method(c, "getOwnPropertyNames", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		o, th := rt.ToObject(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		own, th := rt.ownKeys(o)
		if th != nil {
			return value.Undefined, th
		}
		var keys []value.Value
		for _, k := range own {
			if !rt.Atoms.IsSymbol(k) {
				keys = append(keys, rt.keyValue(k))
			}
		}
		return rt.NewArray(keys).Value(), nil
	})
	rt.method(c, "keys", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		o, th := rt.ToObject(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		own, th := rt.ownKeys(o)
		if th != nil {
			return value.Undefined, th
		}
		var keys []value.Value
		for _, k := range own {
			if rt.Atoms.IsSymbol(k) {
				continue
			}
			p, ok, th := rt.getOwnProperty(o, k)
			if th != nil {
				return value.Undefined, th
			}
			if ok && p.Flags&object.Enumerable != 0 {
				keys = append(keys, rt.keyValue(k))
			}
		}
		return rt.NewArray(keys).Value(), nil
	})
	rt.setupObjectMore(c)
	integrity := func(name string, frozen, test bool) {
		rt.method(c, name, 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
			o := object.Of(arg(args, 0))
			if test {
				if o == nil {
					return value.Bool(true), nil
				}
				ok, th := rt.testIntegrityLevel(o, frozen)
				return value.Bool(ok), th
			}
			if o == nil {
				return arg(args, 0), nil
			}
			ok, th := rt.setIntegrityLevel(o, frozen)
			if th == nil && !ok {
				th = rt.typeError("Cannot %s", name)
			}
			return o.Value(), th
		})
	}
	integrity("freeze", true, false)
	integrity("seal", false, false)
	integrity("isFrozen", true, true)
	integrity("isSealed", false, true)
	rt.method(c, "preventExtensions", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		if o := object.Of(arg(args, 0)); o != nil {
			ok, th := rt.preventExtensions(o)
			if th == nil && !ok {
				th = rt.typeError("Cannot prevent extensions")
			}
			if th != nil {
				return value.Undefined, th
			}
		}
		return arg(args, 0), nil
	})
	rt.method(c, "isExtensible", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		o := object.Of(arg(args, 0))
		if o == nil {
			return value.Bool(false), nil
		}
		ok, th := rt.isExtensible(o)
		return value.Bool(ok), th
	})
}

// setIntegrityLevel is SetIntegrityLevel(o, sealed or frozen).
func (rt *Runtime) setIntegrityLevel(o *object.Object, frozen bool) (bool, *Throw) {
	if !o.IsProxy() && o.Class() != rt.taClass {
		setIntegrity(o, frozen)
		return true, nil
	}
	ok, th := rt.preventExtensions(o)
	if th != nil || !ok {
		return false, th
	}
	keys, th := rt.ownKeys(o)
	if th != nil {
		return false, th
	}
	for _, k := range keys {
		d := descriptor{has: hasConfigurable}
		if frozen {
			p, ok, th := rt.getOwnProperty(o, k)
			if th != nil {
				return false, th
			}
			if !ok {
				continue
			}
			if !p.IsAccessor() {
				d.has |= hasWritable
			}
		}
		if th := rt.definePropertyOrThrow(o, k, d); th != nil {
			return false, th
		}
	}
	return true, nil
}

// testIntegrityLevel is TestIntegrityLevel(o, sealed or frozen).
func (rt *Runtime) testIntegrityLevel(o *object.Object, frozen bool) (bool, *Throw) {
	ext, th := rt.isExtensible(o)
	if th != nil || ext {
		return false, th
	}
	keys, th := rt.ownKeys(o)
	if th != nil {
		return false, th
	}
	for _, k := range keys {
		p, ok, th := rt.getOwnProperty(o, k)
		if th != nil {
			return false, th
		}
		if ok && (p.Flags&object.Configurable != 0 || frozen && !p.IsAccessor() && p.Flags&object.Writable != 0) {
			return false, nil
		}
	}
	return true, nil
}

// setProto is o.[[SetPrototypeOf]](p), refusing a cycle.
func (rt *Runtime) setProto(o, p *object.Object) bool {
	if o == rt.ObjectProto {
		return o.Proto() == p // (an immutable prototype)
	}
	for q := p; q != nil && !q.IsProxy(); q = q.Proto() {
		if q == o {
			return false
		}
	}
	return o.SetProto(p)
}

func setIntegrity(o *object.Object, frozen bool) {
	o.PreventExtensions()
	for _, k := range o.OwnKeys() {
		p, ok := o.GetOwnProperty(k)
		if !ok {
			continue
		}
		p.Flags &^= object.Configurable
		if frozen && !p.IsAccessor() {
			p.Flags &^= object.Writable
		}
		o.DefineOwnProperty(k, p)
	}
}

func testIntegrity(o *object.Object, frozen bool) bool {
	if o.Extensible() {
		return false
	}
	for _, k := range o.OwnKeys() {
		p, ok := o.GetOwnProperty(k)
		if !ok {
			continue
		}
		if p.Flags&object.Configurable != 0 || frozen && !p.IsAccessor() && p.Flags&object.Writable != 0 {
			return false
		}
	}
	return true
}

// objectToString is Object.prototype.toString: [object Tag], Tag from
// Symbol.toStringTag if it's a string, else from what v is.
func (rt *Runtime) objectToString(v value.Value) (value.Value, *Throw) {
	isArr, th := rt.isArray(v)
	if th != nil {
		return value.Undefined, th
	}
	tag := rt.classOf(v)
	if isArr {
		tag = "Array"
	}
	if !v.IsNullish() {
		t, th := rt.Get(v, rt.sym.toStringTag.Atom())
		if th != nil {
			return value.Undefined, th
		}
		if s := atom.StringOf(t); s != nil {
			return atom.Concat(atom.Concat(atom.New("[object "), s), atom.New("]")).Value(), nil
		}
	}
	return atom.New("[object " + tag + "]").Value(), nil
}

// classOf is the builtin tag Object.prototype.toString shows for v.
func (rt *Runtime) classOf(v value.Value) string {
	switch v.Kind() {
	case value.KindUndefined:
		return "Undefined"
	case value.KindNull:
		return "Null"
	}
	o, _ := rt.ToObject(v)
	switch {
	case o.IsArray():
		return "Array"
	case fnOf(o) != nil:
		return "Function"
	}
	switch h := o.Host().(type) {
	case *primitiveBox:
		switch h.v.Kind() {
		case value.KindString:
			return "String"
		case value.KindBool:
			return "Boolean"
		case value.KindInt, value.KindFloat:
			return "Number"
		}
	case argumentsTag, *mappedArgs:
		return "Arguments"
	case *errorTag:
		return "Error"
	case *regexpData:
		return "RegExp"
	case *dateData:
		return "Date"
	}
	return "Object"
}

// descriptor is a property descriptor with its fields' presence, as
// ToPropertyDescriptor makes one.
type descriptor struct {
	object.Property
	has uint8 // which fields are present
}

const (
	hasValue uint8 = 1 << iota
	hasWritable
	hasGet
	hasSet
	hasEnumerable
	hasConfigurable
)

func (rt *Runtime) toPropertyDescriptor(v value.Value) (descriptor, *Throw) {
	o := object.Of(v)
	if o == nil {
		return descriptor{}, rt.typeError("Property description must be an object: %s", rt.shown(v))
	}
	var d descriptor
	d.Getter, d.Setter = value.Undefined, value.Undefined
	field := func(name string, bit uint8) (value.Value, bool, *Throw) {
		k := rt.key(name)
		if has, th := rt.hasProperty(o, k); th != nil || !has {
			return value.Undefined, false, th
		}
		x, th := rt.getProp(v, o, k)
		if th != nil {
			return value.Undefined, false, th
		}
		d.has |= bit
		return x, true, nil
	}
	flag := func(name string, bit uint8, f object.Flags) *Throw {
		x, ok, th := field(name, bit)
		if ok && truthy(x) {
			d.Flags |= f
		}
		return th
	}
	if th := flag("enumerable", hasEnumerable, object.Enumerable); th != nil {
		return d, th
	}
	if th := flag("configurable", hasConfigurable, object.Configurable); th != nil {
		return d, th
	}
	if x, ok, th := field("value", hasValue); th != nil {
		return d, th
	} else if ok {
		d.Value = x
	}
	if th := flag("writable", hasWritable, object.Writable); th != nil {
		return d, th
	}
	for _, gs := range []struct {
		name, what string
		bit        uint8
		dst        *value.Value
	}{{"get", "Getter", hasGet, &d.Getter}, {"set", "Setter", hasSet, &d.Setter}} {
		x, ok, th := field(gs.name, gs.bit)
		if th != nil {
			return d, th
		}
		if ok {
			if !x.IsUndefined() && fnOfValue(x) == nil {
				return d, rt.typeError("%s must be a function: %s", gs.what, rt.shown(x))
			}
			*gs.dst = x
		}
	}
	if d.has&(hasGet|hasSet) != 0 {
		if d.has&(hasValue|hasWritable) != 0 {
			return d, rt.typeError("Invalid property descriptor. Cannot both specify accessors and a value or writable attribute, %s", rt.shown(v))
		}
		d.Flags |= object.IsAccessor
	}
	return d, nil
}

func (rt *Runtime) fromPropertyDescriptor(p object.Property) *object.Object {
	o := rt.NewObject()
	set := func(name string, v value.Value) {
		o.DefineOwnProperty(rt.key(name), object.Property{Value: v, Flags: object.Default})
	}
	if p.IsAccessor() {
		set("get", p.Getter)
		set("set", p.Setter)
	} else {
		set("value", p.Value)
		set("writable", value.Bool(p.Flags&object.Writable != 0))
	}
	set("enumerable", value.Bool(p.Flags&object.Enumerable != 0))
	set("configurable", value.Bool(p.Flags&object.Configurable != 0))
	return o
}

// definePropertyOrThrow is ValidateAndApplyPropertyDescriptor for
// ordinary objects (and arrays' length), then the define.
func (rt *Runtime) definePropertyOrThrow(o *object.Object, key atom.Atom, d descriptor) *Throw {
	_, exists := o.GetOwnProperty(key)
	ok, th := rt.defineOwn(o, key, d)
	switch {
	case th != nil:
		return th
	case ok:
		return nil
	case !exists && !o.Extensible():
		return rt.typeError("Cannot define property %s, object is not extensible", rt.Atoms.Name(key))
	}
	return rt.typeError("Cannot redefine property: %s", rt.Atoms.Name(key))
}

// defineOwn is [[DefineOwnProperty]] for ordinary objects (and arrays'
// length): false if it isn't allowed.
func (rt *Runtime) defineOwn(o *object.Object, key atom.Atom, d descriptor) (bool, *Throw) {
	ok, th := rt.defineOwnNow(o, key, d)
	if th == nil && !ok {
		th = rt.takeHostThrow() // (a host object's, if it threw)
	}
	return ok, th
}

func (rt *Runtime) defineOwnNow(o *object.Object, key atom.Atom, d descriptor) (bool, *Throw) {
	if pd := proxyOf(o); pd != nil {
		return rt.proxyDefine(pd, key, d)
	}
	if o.Class() == rt.taClass {
		if idx, ok := rt.numericKey(key); ok {
			return rt.taDefine(o, idx, d)
		}
	}
	if o.IsArray() && key == rt.atoms.length {
		return rt.defineArrayLength(o, d) // (ArraySetLength: it converts first)
	}
	cur, exists := o.GetOwnProperty(key)
	fail := func() (bool, *Throw) { return false, nil }
	if !exists {
		if !o.Extensible() {
			return fail()
		}
		p := d.Property
		if !p.IsAccessor() && d.has&hasValue == 0 {
			p.Value = value.Undefined
		}
		if o.IsArray() && key == rt.atoms.length {
			return rt.defineArrayLength(o, d)
		}
		if !o.DefineOwnProperty(key, p) {
			return fail()
		}
		return true, nil
	}
	// Merge d into cur, checking what a non-configurable property allows.
	nw := cur
	if d.has&hasEnumerable != 0 {
		nw.Flags = nw.Flags&^object.Enumerable | d.Flags&object.Enumerable
	}
	if d.has&hasConfigurable != 0 {
		nw.Flags = nw.Flags&^object.Configurable | d.Flags&object.Configurable
	}
	isAcc, isData := d.has&(hasGet|hasSet) != 0, d.has&(hasValue|hasWritable) != 0
	if isAcc && !cur.IsAccessor() {
		nw.Flags = nw.Flags&^object.Writable | object.IsAccessor
		nw.Value, nw.Getter, nw.Setter = value.Undefined, value.Undefined, value.Undefined
	} else if isData && cur.IsAccessor() {
		nw.Flags &^= object.IsAccessor
		nw.Getter, nw.Setter, nw.Value = value.Undefined, value.Undefined, value.Undefined
	}
	if d.has&hasGet != 0 {
		nw.Getter = d.Getter
	}
	if d.has&hasSet != 0 {
		nw.Setter = d.Setter
	}
	if d.has&hasValue != 0 {
		nw.Value = d.Value
	}
	if d.has&hasWritable != 0 {
		nw.Flags = nw.Flags&^object.Writable | d.Flags&object.Writable
	}
	if cur.Flags&object.Configurable == 0 {
		if nw.Flags&object.Configurable != 0 || nw.Flags&object.Enumerable != cur.Flags&object.Enumerable {
			return fail()
		}
		if cur.IsAccessor() != nw.IsAccessor() {
			return fail()
		}
		if cur.IsAccessor() {
			if !atom.SameValue(cur.Getter, nw.Getter) || !atom.SameValue(cur.Setter, nw.Setter) {
				return fail()
			}
		} else if cur.Flags&object.Writable == 0 {
			if nw.Flags&object.Writable != 0 || !atom.SameValue(cur.Value, nw.Value) {
				return fail()
			}
		}
	}
	if !o.DefineOwnProperty(key, nw) {
		return fail()
	}
	return true, nil
}

func (rt *Runtime) defineArrayLength(o *object.Object, d descriptor) (bool, *Throw) {
	n := o.Length()
	if d.has&hasValue != 0 {
		// (ToUint32 and ToNumber: two conversions, as the spec has it)
		f, th := rt.toFloat(d.Value)
		if th != nil {
			return false, th
		}
		l := value.ToUint32(f)
		if f, th = rt.toFloat(d.Value); th != nil {
			return false, th
		}
		if float64(l) != f {
			return false, rt.rangeError("Invalid array length")
		}
		n = l
	}
	cur, _ := o.GetOwnProperty(rt.atoms.length)
	if d.has&(hasGet|hasSet) != 0 || d.Flags&(object.Configurable|object.Enumerable) != 0 {
		return false, nil
	}
	if cur.Flags&object.Writable == 0 && (n != o.Length() || d.has&hasWritable != 0 && d.Flags&object.Writable != 0) {
		return false, nil
	}
	p := object.Property{Value: value.Number(float64(n)), Flags: cur.Flags & object.Writable}
	if d.has&hasWritable != 0 {
		p.Flags = d.Flags & object.Writable
	}
	if !o.DefineOwnProperty(rt.atoms.length, p) {
		return false, nil
	}
	return true, nil
}

func (rt *Runtime) defineProperties(o *object.Object, props value.Value) *Throw {
	po, th := rt.ToObject(props)
	if th != nil {
		return th
	}
	type kd struct {
		k atom.Atom
		d descriptor
	}
	var list []kd
	keys, th := rt.ownKeys(po)
	if th != nil {
		return th
	}
	for _, k := range keys {
		p, ok, th := rt.getOwnProperty(po, k)
		if th != nil {
			return th
		}
		if !ok || p.Flags&object.Enumerable == 0 {
			continue
		}
		dv, th := rt.getProp(props, po, k)
		if th != nil {
			return th
		}
		d, th := rt.toPropertyDescriptor(dv)
		if th != nil {
			return th
		}
		list = append(list, kd{k, d})
	}
	for _, x := range list {
		if th := rt.definePropertyOrThrow(o, x.k, x.d); th != nil {
			return th
		}
	}
	return nil
}

// ---- Function

func (rt *Runtime) setupFunction() {
	fp := rt.FunctionProto
	rt.functionCtor = rt.ctorGlobal("Function", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		return rt.newFunction(args, 0, nil)
	}, func(rt *Runtime, args []value.Value, newTarget *object.Object) (value.Value, *Throw) {
		return rt.newFunction(args, 0, newTarget)
	}, fp)
	fcall := rt.method(fp, "call", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		if fnOfValue(this) == nil {
			return value.Undefined, rt.typeError("Function.prototype.call was called on %s, which is %s and not a function", rt.shown(this), rt.aType(this))
		}
		t := arg(args, 0)
		if len(args) > 0 {
			args = args[1:]
		}
		return rt.Call(this, t, args)
	})
	fcall.alt.hidden = true
	fapply := rt.method(fp, "apply", 2, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		if fnOfValue(this) == nil {
			return value.Undefined, rt.typeError("Function.prototype.apply was called on %s, which is %s and not a function", rt.shown(this), rt.aType(this))
		}
		list, th := rt.listFromArrayLike(arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		return rt.Call(this, arg(args, 0), list)
	})
	fapply.alt.hidden = true
	rt.method(fp, "bind", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		target := fnOfValue(this)
		if target == nil {
			return value.Undefined, rt.typeError("Bind must be called on a function")
		}
		var pre []value.Value
		if len(args) > 1 {
			pre = append(pre, args[1:]...)
		}
		f := &Function{alt: &fnAlt{bound: &bound{target: target, this: arg(args, 0), args: pre}}}
		f.Init(rt.Realm, target.Proto())
		f.SetCallable()
		n := 0.0
		if hasOwn(&target.Object, rt.atoms.length) {
			l, th := rt.getProp(this, &target.Object, rt.atoms.length)
			if th != nil {
				return value.Undefined, th
			}
			if l.IsNumber() {
				lf := l.Float64()
				switch {
				case math.IsInf(lf, 1):
					n = lf
				case math.IsInf(lf, -1) || math.IsNaN(lf):
				default:
					n = math.Max(0, math.Trunc(lf)-float64(len(pre)))
				}
			}
		}
		f.DefineOwnProperty(rt.atoms.length, object.Property{Value: value.Number(n), Flags: object.Configurable})
		nv, th := rt.getProp(this, &target.Object, rt.atoms.name)
		if th != nil {
			return value.Undefined, th
		}
		name := atom.StringOf(nv)
		if name == nil {
			name = atom.Empty
		}
		f.DefineOwnProperty(rt.atoms.name, object.Property{Value: atom.Concat(atom.New("bound "), name).Value(), Flags: object.Configurable})
		return f.Value(), nil
	})
	rt.method(fp, "toString", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		f := fnOfValue(this)
		if f == nil {
			return value.Undefined, rt.typeError("Function.prototype.toString requires that 'this' be a Function")
		}
		if c := f.code; c != nil && c.Source != nil && c.SourceEnd > c.SourceStart && (c.File == nil || !rt.builtinFiles[c.File.Name()]) {
			return atom.New((*c.Source)[c.SourceStart:c.SourceEnd]).Value(), nil
		}
		if f.alt != nil && f.alt.src != "" {
			return atom.New(f.alt.src).Value(), nil
		}
		name := ""
		if nv, _ := f.Get(rt.atoms.name); atom.StringOf(nv) != nil {
			name = atom.StringOf(nv).String()
		}
		return atom.New("function " + name + "() { [native code] }").Value(), nil
	})
	fp.DefineOwnProperty(rt.atoms.caller, object.Property{Getter: rt.thrower.Value(), Setter: rt.thrower.Value(), Flags: object.IsAccessor | object.Configurable})
	fp.DefineOwnProperty(rt.atoms.arguments, object.Property{Getter: rt.thrower.Value(), Setter: rt.thrower.Value(), Flags: object.IsAccessor | object.Configurable})
}

func hasOwn(o *object.Object, k atom.Atom) bool {
	_, ok := o.GetOwnProperty(k)
	return ok
}

// newFunction is Function(p1, ..., body) (kind 1: GeneratorFunction's,
// 2: AsyncFunction's), its prototype from newTarget's.
func (rt *Runtime) newFunction(args []value.Value, kind int, newTarget *object.Object) (value.Value, *Throw) {
	var params []string
	body := ""
	for i, a := range args {
		s, th := rt.ToString(a)
		if th != nil {
			return value.Undefined, th
		}
		if i == len(args)-1 {
			body = s.String()
		} else {
			params = append(params, s.String())
		}
	}
	kw, def := "function", rt.FunctionProto
	switch kind {
	case 1:
		kw, def = "function*", rt.genFnProto
	case 2:
		kw, def = "async function", rt.asyncFnProto
	case 3:
		kw, def = "async function*", rt.agFnProto
	}
	src := "(" + kw + " anonymous(" + strings.Join(params, ",") + "\n) {\n" + body + "\n})"
	if th := rt.canCompile(src); th != nil {
		return value.Undefined, th
	}
	origin := rt.evalOrigin()
	f, err := rt.Compile("Function", src)
	if err != nil {
		return value.Undefined, rt.compileError(err)
	}
	if f.File != nil {
		f.File.SetOrigin(origin)
	}
	v, th := rt.callFn(rt.newClosure(f, nil), rt.Global.Value(), nil)
	if th != nil || newTarget == nil {
		return v, th
	}
	p, th := rt.protoFromConstructor(newTarget, def)
	if th != nil {
		return value.Undefined, th
	}
	if fo := object.Of(v); fo.Proto() != p {
		fo.SetProto(p)
	}
	return v, nil
}

// listFromArrayLike is CreateListFromArrayLike (null and undefined: an
// empty list).
func (rt *Runtime) listFromArrayLike(v value.Value) ([]value.Value, *Throw) {
	if v.IsNullish() {
		return nil, nil
	}
	o := object.Of(v)
	if o == nil {
		return nil, rt.typeError("CreateListFromArrayLike called on non-object")
	}
	n, th := rt.lengthOf(v, o)
	if th != nil {
		return nil, th
	}
	list := make([]value.Value, n)
	for i := range list {
		x, th := rt.getIndex(v, o, uint32(i))
		if th != nil {
			return nil, th
		}
		list[i] = x
	}
	return list, nil
}

// lengthOf is LengthOfArrayLike.
func (rt *Runtime) lengthOf(v value.Value, o *object.Object) (int, *Throw) {
	if o.IsArray() {
		return int(o.Length()), nil
	}
	l, th := rt.getProp(v, o, rt.atoms.length)
	if th != nil {
		return 0, th
	}
	f, th := rt.toFloat(l)
	if th != nil {
		return 0, th
	}
	if math.IsNaN(f) || f <= 0 {
		return 0, nil
	}
	return int(math.Min(math.Trunc(f), 1<<53-1)), nil
}

func (rt *Runtime) getIndex(v value.Value, o *object.Object, i uint32) (value.Value, *Throw) {
	if x, ok := o.GetIndex(i); ok && x.HeapKind() != value.KindAccessor {
		return x, nil
	}
	return rt.getProp(v, o, rt.Atoms.IndexAtom(i))
}

// ---- Number, Boolean

func (rt *Runtime) setupNumber() {
	rt.NumberProto = object.New(rt.Realm, rt.ObjectProto)
	rt.NumberProto.SetHost(&primitiveBox{value.Int(0)})
	np := rt.NumberProto
	toNum := func(rt *Runtime, args []value.Value) (value.Value, *Throw) {
		if len(args) == 0 {
			return value.Int(0), nil
		}
		n, th := rt.ToNumeric(args[0])
		if b := value.BigIntOf(n); b != nil {
			return value.Number(bigToFloat(b)), nil
		}
		return n, th
	}
	ctor := rt.ctorGlobal("Number", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		return toNum(rt, args)
	}, func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
		n, th := toNum(rt, args)
		if th != nil {
			return value.Undefined, th
		}
		p, th := rt.protoFromConstructor(nt, rt.NumberProto)
		if th != nil {
			return value.Undefined, th
		}
		return rt.newPrimitiveObject(p, n).Value(), nil
	}, np)
	c := &ctor.Object
	rt.constant(c, "MAX_VALUE", value.Float(math.MaxFloat64))
	rt.constant(c, "MIN_VALUE", value.Float(5e-324))
	rt.constant(c, "NaN", value.Float(math.NaN()))
	rt.constant(c, "POSITIVE_INFINITY", value.Float(math.Inf(1)))
	rt.constant(c, "NEGATIVE_INFINITY", value.Float(math.Inf(-1)))
	rt.constant(c, "MAX_SAFE_INTEGER", value.Float(1<<53-1))
	rt.constant(c, "MIN_SAFE_INTEGER", value.Float(-(1<<53 - 1)))
	rt.constant(c, "EPSILON", value.Float(math.Nextafter(1, 2)-1))
	thisNum := func(rt *Runtime, this value.Value, method string) (value.Value, *Throw) {
		if this.IsNumber() {
			return this, nil
		}
		if o := object.Of(this); o != nil {
			if v, ok := primitiveOf(o); ok && v.IsNumber() {
				return v, nil
			}
		}
		return value.Undefined, rt.typeError("Number.prototype.%s requires that 'this' be a Number", method)
	}
	rt.method(np, "valueOf", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		return thisNum(rt, this, "valueOf")
	})
	rt.method(np, "toString", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		n, th := thisNum(rt, this, "toString")
		if th != nil {
			return value.Undefined, th
		}
		radix := 10.0
		if r := arg(args, 0); !r.IsUndefined() {
			if radix, th = rt.toIntegerOrInfinity(r); th != nil {
				return value.Undefined, th
			}
			if radix < 2 || radix > 36 {
				return value.Undefined, rt.rangeError("toString() radix argument must be between 2 and 36")
			}
		}
		if radix == 10 {
			return rt.mustString(n), nil
		}
		return atom.FromLatin1(radixString(n.Float64(), int(radix))).Value(), nil
	})
	rt.method(c, "isInteger", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		v := arg(args, 0)
		f := v.Float64()
		return value.Bool(v.IsNumber() && !math.IsInf(f, 0) && f == math.Trunc(f)), nil
	})
	rt.method(c, "isNaN", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		v := arg(args, 0)
		return value.Bool(v.IsNumber() && math.IsNaN(v.Float64())), nil
	})
	rt.setupNumberMore(c, np, thisNum)
}

func (rt *Runtime) mustString(v value.Value) value.Value {
	s, _ := rt.ToString(v)
	return s.Value()
}

// toIntegerOrInfinity is ToIntegerOrInfinity.
func (rt *Runtime) toIntegerOrInfinity(v value.Value) (float64, *Throw) {
	f, th := rt.toFloat(v)
	if th != nil || math.IsNaN(f) {
		return 0, th
	}
	return math.Trunc(f) + 0, nil
}

// radixString is f in base radix.
func radixString(f float64, radix int) string {
	if math.IsNaN(f) {
		return "NaN"
	}
	if math.IsInf(f, 0) {
		if f > 0 {
			return "Infinity"
		}
		return "-Infinity"
	}
	neg := f < 0
	f = math.Abs(f)
	ip, fp := math.Modf(f)
	var b []byte
	if ip < 1<<63 {
		b = strconv.AppendUint(nil, uint64(ip), radix)
	} else {
		var digits []byte
		for ip >= 1 {
			d := math.Mod(ip, float64(radix))
			digits = append(digits, "0123456789abcdefghijklmnopqrstuvwxyz"[int(d)])
			ip = math.Floor(ip / float64(radix))
		}
		for i := len(digits) - 1; i >= 0; i-- {
			b = append(b, digits[i])
		}
	}
	if fp > 0 {
		b = append(b, '.')
		// (enough digits to tell the double apart, give or take)
		delta := math.Max(math.Nextafter(f, math.Inf(1))-f, 1e-300) / 2
		for i := 0; i < 1100 && fp >= delta; i++ {
			fp *= float64(radix)
			delta *= float64(radix)
			d := int(fp)
			fp -= float64(d)
			b = append(b, "0123456789abcdefghijklmnopqrstuvwxyz"[d])
		}
	}
	if neg {
		return "-" + string(b)
	}
	return string(b)
}

func (rt *Runtime) setupBoolean() {
	rt.BooleanProto = object.New(rt.Realm, rt.ObjectProto)
	rt.BooleanProto.SetHost(&primitiveBox{value.False})
	bp := rt.BooleanProto
	rt.ctorGlobal("Boolean", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		return value.Bool(truthy(arg(args, 0))), nil
	}, func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
		p, th := rt.protoFromConstructor(nt, rt.BooleanProto)
		if th != nil {
			return value.Undefined, th
		}
		return rt.newPrimitiveObject(p, value.Bool(truthy(arg(args, 0)))).Value(), nil
	}, bp)
	thisBool := func(rt *Runtime, this value.Value, method string) (value.Value, *Throw) {
		if this.IsBool() {
			return this, nil
		}
		if o := object.Of(this); o != nil {
			if v, ok := primitiveOf(o); ok && v.IsBool() {
				return v, nil
			}
		}
		return value.Undefined, rt.typeError("Boolean.prototype.%s requires that 'this' be a Boolean", method)
	}
	rt.method(bp, "valueOf", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		return thisBool(rt, this, "valueOf")
	})
	rt.method(bp, "toString", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		b, th := thisBool(rt, this, "toString")
		if th != nil {
			return value.Undefined, th
		}
		return rt.mustString(b), nil
	})
}

// ---- errors

func (rt *Runtime) setupErrors() {
	rt.setupStack()
	ep := object.New(rt.Realm, rt.ObjectProto)
	rt.ErrorProto = ep
	mk := func(name string, proto, parentCtor *object.Object) *Function {
		rt.errorProtos[name] = proto
		ctor := func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
			o, th := rt.ordinaryCreateFromConstructor(nt, proto)
			if th != nil {
				return value.Undefined, th
			}
			rt.newErrorTag(o)
			if m := arg(args, 0); !m.IsUndefined() {
				s, th := rt.ToString(m)
				if th != nil {
					return value.Undefined, th
				}
				if len(rt.bindings) > 0 || len(rt.frames) > 0 && rt.frames[len(rt.frames)-1].f.File != nil && rt.builtinFiles[rt.frames[len(rt.frames)-1].f.File.Name()] {
					// (a binding's, made by the builtin scripts: what failed first)
					s = atom.New(rt.WithHostPrefix(s.String()))
				}
				o.DefineOwnProperty(rt.atoms.message, object.Property{Value: s.Value(), Flags: object.Writable | object.Configurable})
			}
			if th := rt.installErrorCause(o, arg(args, 1)); th != nil {
				return value.Undefined, th
			}
			return o.Value(), nil
		}
		var self *Function
		self = rt.ctorGlobal(name, 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
			return ctor(rt, args, &self.Object)
		}, ctor, proto)
		if parentCtor != nil {
			self.SetProto(parentCtor)
		}
		rt.hidden(proto, "name", atom.New(name).Value())
		rt.hidden(proto, "message", atom.Empty.Value())
		return self
	}
	errCtor := mk("Error", ep, nil)
	rt.errCtor = errCtor
	rt.setupCaptureStack(errCtor)
	rt.errToString = rt.method(ep, "toString", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		o := object.Of(this)
		if o == nil {
			return value.Undefined, rt.typeError("Method Error.prototype.toString called on incompatible receiver %s", rt.shown(this))
		}
		part := func(k atom.Atom, def string) (*atom.String, *Throw) {
			v, th := rt.getProp(this, o, k)
			if th != nil {
				return nil, th
			}
			if v.IsUndefined() {
				return atom.New(def), nil
			}
			return rt.ToString(v)
		}
		name, th := part(rt.atoms.name, "Error")
		if th != nil {
			return value.Undefined, th
		}
		msg, th := part(rt.atoms.message, "")
		if th != nil {
			return value.Undefined, th
		}
		switch {
		case name.Len() == 0:
			return msg.Value(), nil
		case msg.Len() == 0:
			return name.Value(), nil
		}
		return atom.Concat(atom.Concat(name, atom.New(": ")), msg).Value(), nil
	})
	for _, name := range []string{"TypeError", "RangeError", "ReferenceError", "SyntaxError", "EvalError", "URIError"} {
		mk(name, object.New(rt.Realm, ep), &errCtor.Object)
	}
	rt.setupAggregateError(errCtor)
	rt.method(&errCtor.Object, "isError", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		if o := object.Of(arg(args, 0)); o != nil {
			switch o.Host().(type) {
			case *errorTag:
				return value.Bool(true), nil
			}
		}
		return value.Bool(false), nil
	})
}

// ---- Math

func (rt *Runtime) setupMath() {
	m := rt.NewObject()
	rt.tag(m, "Math")
	rt.hidden(rt.Global, "Math", m.Value())
	for name, v := range map[string]float64{"PI": math.Pi, "E": math.E, "LN2": math.Ln2, "LN10": math.Ln10,
		"LOG2E": math.Log2E, "LOG10E": math.Log10E, "SQRT2": math.Sqrt2, "SQRT1_2": math.Sqrt2 / 2} {
		rt.constant(m, name, value.Float(v))
	}
	one := func(name string, fn func(float64) float64) {
		rt.method(m, name, 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
			if len(args) > 0 && args[0].IsNumber() {
				return value.Number(fn(args[0].Float64())), nil
			}
			x, th := rt.toFloat(arg(args, 0))
			if th != nil {
				return value.Undefined, th
			}
			return value.Number(fn(x)), nil
		})
	}
	one("abs", math.Abs)
	one("floor", math.Floor)
	one("ceil", math.Ceil)
	one("sqrt", math.Sqrt)
	one("sin", math.Sin)
	one("cos", math.Cos)
	one("tan", math.Tan)
	one("asin", math.Asin)
	one("acos", math.Acos)
	one("atan", math.Atan)
	one("exp", math.Exp)
	one("log", math.Log)
	one("log2", math.Log2)
	one("log10", math.Log10)
	one("trunc", math.Trunc)
	one("cbrt", math.Cbrt)
	one("sign", func(x float64) float64 {
		switch {
		case x > 0:
			return 1
		case x < 0:
			return -1
		}
		return x
	})
	one("round", func(x float64) float64 {
		if math.IsNaN(x) || math.IsInf(x, 0) || x == math.Trunc(x) {
			return x
		}
		if x < 0 && x >= -0.5 {
			return math.Copysign(0, -1)
		}
		r := math.Floor(x) // (not Floor(x+0.5): that rounds 0.49999999999999994 up)
		if x-r >= 0.5 {
			r++
		}
		return r
	})
	two := func(name string, fn func(x, y float64) float64) {
		rt.method(m, name, 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
			x, th := rt.toFloat(arg(args, 0))
			if th != nil {
				return value.Undefined, th
			}
			y, th := rt.toFloat(arg(args, 1))
			if th != nil {
				return value.Undefined, th
			}
			return value.Number(fn(x, y)), nil
		})
	}
	two("pow", func(x, y float64) float64 { return value.Exp(value.Float(x), value.Float(y)).Float64() })
	two("atan2", math.Atan2)
	rt.setupMathMore(m, one)
	minmax := func(name string, isMax bool) {
		rt.method(m, name, 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
			r := math.Inf(1)
			if isMax {
				r = math.Inf(-1)
			}
			nan := false
			for _, a := range args {
				x, th := rt.toFloat(a)
				if th != nil {
					return value.Undefined, th
				}
				switch {
				case math.IsNaN(x):
					nan = true
				case isMax && (x > r || x == 0 && r == 0 && !math.Signbit(x)):
					r = x
				case !isMax && (x < r || x == 0 && r == 0 && math.Signbit(x)):
					r = x
				}
			}
			if nan {
				return value.Float(math.NaN()), nil
			}
			return value.Number(r), nil
		})
	}
	minmax("max", true)
	minmax("min", false)
	seed := rand.Uint64() | 1 // (a page's own: never the same twice; xorshift needs it nonzero)
	rt.method(m, "random", 0, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
		seed ^= seed << 13
		seed ^= seed >> 7
		seed ^= seed << 17
		return value.Float(float64(seed>>11) / (1 << 53)), nil
	})
}

// ---- global functions

func (rt *Runtime) setupGlobals() {
	g := rt.Global
	rt.evalFn = rt.method(g, "eval", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		return rt.eval(arg(args, 0), nil, nil, rt.Global.Value())
	})
	rt.method(g, "isNaN", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		x, th := rt.toFloat(arg(args, 0))
		return value.Bool(math.IsNaN(x)), th
	})
	rt.method(g, "isFinite", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		x, th := rt.toFloat(arg(args, 0))
		return value.Bool(!math.IsNaN(x) && !math.IsInf(x, 0)), th
	})
	rt.method(g, "parseFloat", 1, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		s, th := rt.ToString(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		return value.Number(parseFloatPrefix(value.TrimJSSpace(s.String()))), nil
	})
	rt.method(g, "parseInt", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		s, th := rt.ToString(arg(args, 0))
		if th != nil {
			return value.Undefined, th
		}
		r, th := rt.toFloat(arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		return value.Number(parseIntJS(value.TrimJSSpace(s.String()), int32(value.ToInt32(r)))), nil
	})
}

// parseFloatPrefix is parseFloat of an already trimmed string: the
// longest prefix that's a decimal literal.
func parseFloatPrefix(s string) float64 {
	if strings.HasPrefix(s, "Infinity") || strings.HasPrefix(s, "+Infinity") {
		return math.Inf(1)
	}
	if strings.HasPrefix(s, "-Infinity") {
		return math.Inf(-1)
	}
	end, digits := 0, false
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	for ; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
		digits, end = true, i+1
	}
	if i < len(s) && s[i] == '.' {
		i++
		for ; i < len(s) && s[i] >= '0' && s[i] <= '9'; i++ {
			digits, end = true, i+1
		}
		if digits && end < i {
			end = i
		}
	}
	if !digits {
		return math.NaN()
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		k := j
		for ; k < len(s) && s[k] >= '0' && s[k] <= '9'; k++ {
		}
		if k > j {
			end = k
		}
	}
	f, err := strconv.ParseFloat(strings.TrimSuffix(s[:end], "."), 64)
	if err != nil {
		if ne, ok := err.(*strconv.NumError); ok && ne.Err == strconv.ErrRange {
			return f
		}
		return math.NaN()
	}
	return f
}

func parseIntJS(s string, radix int32) float64 {
	neg := false
	if s != "" && (s[0] == '+' || s[0] == '-') {
		neg = s[0] == '-'
		s = s[1:]
	}
	strip := true
	if radix != 0 {
		if radix < 2 || radix > 36 {
			return math.NaN()
		}
		strip = radix == 16
	} else {
		radix = 10
	}
	if strip && len(s) >= 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		s, radix = s[2:], 16
	}
	r := 0.0
	n := 0
	for ; n < len(s); n++ {
		c := s[n]
		var d int32
		switch {
		case c >= '0' && c <= '9':
			d = int32(c - '0')
		case c >= 'a' && c <= 'z':
			d = int32(c-'a') + 10
		case c >= 'A' && c <= 'Z':
			d = int32(c-'A') + 10
		default:
			d = 99
		}
		if d >= radix {
			break
		}
		r = r*float64(radix) + float64(d)
	}
	if n == 0 {
		return math.NaN()
	}
	if radix == 10 && n > 15 {
		// (exactly, as the spec allows: the decimal digits parsed)
		if f, err := strconv.ParseFloat(s[:n], 64); err == nil {
			r = f
		}
	}
	if neg {
		return -r
	}
	return r
}

// setupAnnexBAccessors adds Object.prototype's __defineGetter__,
// __defineSetter__, __lookupGetter__ and __lookupSetter__.
func (rt *Runtime) setupAnnexBAccessors() {
	op := rt.ObjectProto
	for _, getter := range []bool{true, false} {
		getter := getter
		kind := map[bool]string{true: "Getter", false: "Setter"}[getter]
		rt.method(op, "__define"+kind+"__", 2, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			o, th := rt.ToObject(this)
			if th != nil {
				return value.Undefined, th
			}
			fn := arg(args, 1)
			if fnOfValue(fn) == nil {
				return value.Undefined, rt.typeError("Object.prototype.__define%s__: Expecting function", kind)
			}
			key, th := rt.ToPropertyKey(arg(args, 0))
			if th != nil {
				return value.Undefined, th
			}
			d := descriptor{Property: object.Property{Getter: value.Undefined, Setter: value.Undefined, Flags: object.IsAccessor | object.Enumerable | object.Configurable}, has: hasEnumerable | hasConfigurable}
			if getter {
				d.Getter, d.has = fn, d.has|hasGet
			} else {
				d.Setter, d.has = fn, d.has|hasSet
			}
			return value.Undefined, rt.definePropertyOrThrow(o, key, d)
		})
		rt.method(op, "__lookup"+kind+"__", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			o, th := rt.ToObject(this)
			if th != nil {
				return value.Undefined, th
			}
			key, th := rt.ToPropertyKey(arg(args, 0))
			if th != nil {
				return value.Undefined, th
			}
			for o != nil {
				p, ok, th := rt.getOwnProperty(o, key)
				if th != nil {
					return value.Undefined, th
				}
				if !ok {
					if o, th = rt.getPrototypeOf(o); th != nil {
						return value.Undefined, th
					}
					continue
				}
				switch {
				case !p.IsAccessor():
					return value.Undefined, nil
				case getter:
					return p.Getter, nil
				}
				return p.Setter, nil
			}
			return value.Undefined, nil
		})
	}
}

// setupHasInstance is Function.prototype[Symbol.hasInstance] (which
// instanceof checks for before OrdinaryHasInstance).
func (rt *Runtime) setupHasInstance() {
	f := rt.NewNative("[Symbol.hasInstance]", 1, func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
		b, th := rt.ordinaryHasInstance(this, arg(args, 0))
		return value.Bool(b), th
	})
	rt.FunctionProto.DefineOwnProperty(rt.sym.hasInstance.Atom(), object.Property{Value: f.Value()})
	rt.hasInstanceFn = f
}
