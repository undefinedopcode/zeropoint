package interp

import (
	"fmt"
	"strconv"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// ---- errors

func (rt *Runtime) newError(kind, msg string) *object.Object {
	proto := rt.errorProtos[kind]
	e := object.New(rt.Realm, proto)
	rt.newErrorTag(e)
	e.DefineOwnProperty(rt.atoms.message, object.Property{Value: atom.New(msg).Value(), Flags: object.Writable | object.Configurable})
	return e
}

func (rt *Runtime) throwError(kind, format string, args ...any) *Throw {
	return &Throw{Value: rt.newError(kind, fmt.Sprintf(format, args...)).Value()}
}

func (rt *Runtime) typeError(format string, args ...any) *Throw {
	return rt.throwError("TypeError", format, args...)
}

func (rt *Runtime) rangeError(format string, args ...any) *Throw {
	return rt.throwError("RangeError", format, args...)
}

// overflowKey marks a stack overflow's error, which a WebAssembly module
// can't catch (see StackOverflow).
var overflowKey = new(struct{ _ byte })

func (rt *Runtime) stackOverflow() *Throw {
	th := rt.rangeError("Maximum call stack size exceeded")
	if o := object.Of(th.Value); o != nil {
		o.SetSlot(overflowKey, true)
	}
	return th
}

// StackOverflow says whether v is the error of a stack overflow (and not
// one a script made).
func StackOverflow(v value.Value) bool {
	o := object.Of(v)
	return o != nil && o.SlotValue(overflowKey) != nil
}

func (rt *Runtime) referenceError(format string, args ...any) *Throw {
	return rt.throwError("ReferenceError", format, args...)
}

func (rt *Runtime) syntaxError(format string, args ...any) *Throw {
	return rt.throwError("SyntaxError", format, args...)
}

// typeName describes v for an error message.
func (rt *Runtime) typeName(v value.Value) string {
	switch v.Kind() {
	case value.KindUndefined:
		return "undefined"
	case value.KindNull:
		return "null"
	case value.KindString:
		return strconv.Quote(atom.StringOf(v).String())
	case value.KindObject:
		if fnOfValue(v) != nil {
			return "function"
		}
		return "object"
	case value.KindSymbol:
		return "Symbol()"
	}
	s, _ := rt.ToString(v)
	return s.String()
}

// ---- conversions

// ToPrimitive converts v to a primitive; hint is "default", "number"
// or "string".
func (rt *Runtime) ToPrimitive(v value.Value, hint string) (value.Value, *Throw) {
	o := object.Of(v)
	if o == nil {
		return v, nil
	}
	if rt.sym.toPrimitive != nil {
		ex, th := rt.getProp(v, o, rt.sym.toPrimitive.Atom())
		if th != nil {
			return value.Undefined, th
		}
		if !ex.IsNullish() {
			if fnOfValue(ex) == nil {
				return value.Undefined, rt.typeError("%s is not a function", rt.shownAt(ex))
			}
			h := hint
			if h == "" {
				h = "default"
			}
			r, th := rt.Call(ex, v, []value.Value{atom.New(h).Value()})
			if th != nil {
				return value.Undefined, th
			}
			if isObject(r) {
				return value.Undefined, rt.typeError("Cannot convert object to primitive value")
			}
			return r, nil
		}
	}
	return rt.ordinaryToPrimitive(v, hint)
}

// ordinaryToPrimitive is OrdinaryToPrimitive(v, hint).
func (rt *Runtime) ordinaryToPrimitive(v value.Value, hint string) (value.Value, *Throw) {
	o := object.Of(v)
	first, second := rt.atoms.valueOf, rt.atoms.toString
	if hint == "string" {
		first, second = second, first
	}
	for _, k := range []atom.Atom{first, second} {
		m, th := rt.getProp(v, o, k)
		if th != nil {
			return value.Undefined, th
		}
		if fnOfValue(m) != nil {
			r, th := rt.Call(m, v, nil)
			if th != nil {
				return value.Undefined, th
			}
			if !isObject(r) {
				return r, nil
			}
		}
	}
	return value.Undefined, rt.typeError("Cannot convert object to primitive value")
}

// ToNumber converts v to a number.
func (rt *Runtime) ToNumber(v value.Value) (value.Value, *Throw) {
	switch v.HeapKind() {
	case value.KindString:
		return atom.StringOf(v).ToNumber(), nil
	case value.KindObject:
		p, th := rt.ToPrimitive(v, "number")
		if th != nil {
			return value.Undefined, th
		}
		return rt.ToNumber(p)
	case value.KindSymbol:
		return value.Undefined, rt.typeError("Cannot convert a Symbol value to a number")
	case value.KindBigInt:
		return value.Undefined, rt.typeError("Cannot convert a BigInt value to a number")
	}
	return v.ToNumber(), nil
}

// ToNumeric converts v to a number or a BigInt.
func (rt *Runtime) ToNumeric(v value.Value) (value.Value, *Throw) {
	if isObject(v) {
		p, th := rt.ToPrimitive(v, "number")
		if th != nil {
			return value.Undefined, th
		}
		v = p
	}
	if v.HeapKind() == value.KindBigInt {
		return v, nil
	}
	return rt.ToNumber(v)
}

func (rt *Runtime) toFloat(v value.Value) (float64, *Throw) {
	if v.IsNumber() {
		return v.Float64(), nil
	}
	n, th := rt.ToNumber(v)
	return n.Float64(), th
}

// ToString converts v to a string.
func (rt *Runtime) ToString(v value.Value) (*atom.String, *Throw) {
	switch v.Kind() {
	case value.KindString:
		return atom.StringOf(v), nil
	case value.KindUndefined:
		return strUndefined, nil
	case value.KindNull:
		return strNull, nil
	case value.KindBool:
		if v.AsBool() {
			return strTrue, nil
		}
		return strFalse, nil
	case value.KindInt:
		if i := v.AsInt(); i >= 0 && i < int32(len(smallInts)) {
			return smallInts[i], nil
		}
		return atom.FromLatin1(strconv.Itoa(int(v.AsInt()))), nil
	case value.KindFloat:
		return atom.FromLatin1(value.NumberToString(v.AsFloat())), nil
	case value.KindSymbol:
		return nil, rt.typeError("Cannot convert a Symbol value to a string")
	case value.KindBigInt:
		return atom.FromLatin1(value.BigIntOf(v).String()), nil
	case value.KindObject:
		p, th := rt.ToPrimitive(v, "string")
		if th != nil {
			return nil, th
		}
		return rt.ToString(p)
	}
	return nil, rt.typeError("Cannot convert value to a string")
}

var (
	strUndefined = atom.New("undefined")
	strNull      = atom.New("null")
	strTrue      = atom.New("true")
	strFalse     = atom.New("false")
	smallInts    = func() []*atom.String {
		s := make([]*atom.String, 256)
		for i := range s {
			s[i] = atom.FromLatin1(strconv.Itoa(i))
		}
		return s
	}()
)

// ToObject converts v to an object: a wrapper for a primitive.
func (rt *Runtime) ToObject(v value.Value) (*object.Object, *Throw) {
	switch v.HeapKind() {
	case value.KindObject:
		return object.Of(v), nil
	case value.KindString:
		return rt.newStringObject(atom.StringOf(v)), nil
	}
	switch v.Kind() {
	case value.KindUndefined, value.KindNull:
		return nil, rt.typeError("Cannot convert undefined or null to object")
	case value.KindInt, value.KindFloat:
		return rt.newPrimitiveObject(rt.NumberProto, v), nil
	case value.KindBool:
		return rt.newPrimitiveObject(rt.BooleanProto, v), nil
	case value.KindSymbol:
		return rt.newPrimitiveObject(rt.SymbolProto, v), nil
	case value.KindBigInt:
		return rt.newPrimitiveObject(rt.BigIntProto, v), nil
	}
	return nil, rt.typeError("Cannot convert value to object")
}

// primitiveBox is a wrapper object's host value.
type primitiveBox struct{ v value.Value }

func (rt *Runtime) newPrimitiveObject(proto *object.Object, v value.Value) *object.Object {
	o := object.New(rt.Realm, proto)
	o.SetHost(&primitiveBox{v})
	return o
}

// primitiveOf is a wrapper object's primitive.
func primitiveOf(o *object.Object) (value.Value, bool) {
	if b, ok := o.Host().(*primitiveBox); ok {
		return b.v, true
	}
	return value.Undefined, false
}

// ToPropertyKey converts v to a property key.
func (rt *Runtime) ToPropertyKey(v value.Value) (atom.Atom, *Throw) {
	switch v.Kind() {
	case value.KindInt:
		if i := v.AsInt(); i >= 0 {
			return rt.Atoms.IndexAtom(uint32(i)), nil
		}
	case value.KindString:
		return rt.Atoms.Intern(atom.StringOf(v)), nil
	case value.KindSymbol:
		return atom.SymbolOf(v).Atom(), nil
	case value.KindObject:
		p, th := rt.ToPrimitive(v, "string")
		if th != nil {
			return 0, th
		}
		return rt.ToPropertyKey(p)
	}
	s, th := rt.ToString(v)
	if th != nil {
		return 0, th
	}
	return rt.Atoms.Intern(s), nil
}

// keyValue is a property key as a value (a string or a symbol).
func (rt *Runtime) keyValue(k atom.Atom) value.Value { return rt.Atoms.Key(k) }

// ---- operators

// concat is a + b, if that's not too long.
func (rt *Runtime) concat(a, b *atom.String) (value.Value, *Throw) {
	if a.Len()+b.Len() > atom.MaxLen {
		return value.Undefined, rt.rangeError("Invalid string length")
	}
	return atom.Concat(a, b).Value(), nil
}

// Add is x + y.
func (rt *Runtime) Add(x, y value.Value) (value.Value, *Throw) {
	if x.HeapKind() == value.KindString && y.HeapKind() == value.KindString {
		return rt.concat(atom.StringOf(x), atom.StringOf(y))
	}
	px, th := rt.ToPrimitive(x, "default")
	if th != nil {
		return value.Undefined, th
	}
	py, th := rt.ToPrimitive(y, "default")
	if th != nil {
		return value.Undefined, th
	}
	if px.HeapKind() == value.KindString || py.HeapKind() == value.KindString {
		sx, th := rt.ToString(px)
		if th != nil {
			return value.Undefined, th
		}
		sy, th := rt.ToString(py)
		if th != nil {
			return value.Undefined, th
		}
		return rt.concat(sx, sy)
	}
	nx, th := rt.ToNumeric(px)
	if th != nil {
		return value.Undefined, th
	}
	ny, th := rt.ToNumeric(py)
	if th != nil {
		return value.Undefined, th
	}
	if nx.HeapKind() == value.KindBigInt || ny.HeapKind() == value.KindBigInt {
		return rt.bigArith(compiler.OpAdd, nx, ny)
	}
	return value.Add(nx, ny), nil
}

func (rt *Runtime) arithSlow(op compiler.Op, x, y value.Value) (value.Value, *Throw) {
	nx, th := rt.ToNumeric(x)
	if th != nil {
		return value.Undefined, th
	}
	ny, th := rt.ToNumeric(y)
	if th != nil {
		return value.Undefined, th
	}
	if nx.HeapKind() == value.KindBigInt || ny.HeapKind() == value.KindBigInt {
		return rt.bigArith(op, nx, ny)
	}
	return arith(op, nx, ny), nil
}

func (rt *Runtime) unarySlow(op compiler.Op, x value.Value) (value.Value, *Throw) {
	if op == compiler.OpPlus {
		return rt.ToNumber(x)
	}
	n, th := rt.ToNumeric(x)
	if th != nil {
		return value.Undefined, th
	}
	if b := value.BigIntOf(n); b != nil {
		return rt.bigUnary(op, b)
	}
	return unary(op, n), nil
}

// compare is x op y for <, <=, > and >=.
func (rt *Runtime) compare(op compiler.Op, x, y value.Value) (bool, *Throw) {
	px, th := rt.ToPrimitive(x, "number")
	if th != nil {
		return false, th
	}
	py, th := rt.ToPrimitive(y, "number")
	if th != nil {
		return false, th
	}
	if px.HeapKind() == value.KindString && py.HeapKind() == value.KindString {
		c := atom.Compare(atom.StringOf(px), atom.StringOf(py))
		switch op {
		case compiler.OpLt:
			return c < 0, nil
		case compiler.OpLe:
			return c <= 0, nil
		case compiler.OpGt:
			return c > 0, nil
		}
		return c >= 0, nil
	}
	// a BigInt and a string: the string as a BigInt
	if px.HeapKind() == value.KindBigInt && py.HeapKind() == value.KindString {
		b := stringToBigInt(atom.StringOf(py))
		if b == nil {
			return false, nil
		}
		py = value.NewBigInt(b)
	} else if px.HeapKind() == value.KindString && py.HeapKind() == value.KindBigInt {
		b := stringToBigInt(atom.StringOf(px))
		if b == nil {
			return false, nil
		}
		px = value.NewBigInt(b)
	}
	nx, th := rt.ToNumeric(px)
	if th != nil {
		return false, th
	}
	ny, th := rt.ToNumeric(py)
	if th != nil {
		return false, th
	}
	if nx.HeapKind() == value.KindBigInt || ny.HeapKind() == value.KindBigInt {
		return bigCompare(op, nx, ny), nil
	}
	return numCompare(op, nx, ny), nil
}

// LooseEquals is x == y.
func (rt *Runtime) LooseEquals(x, y value.Value) (bool, *Throw) {
	for {
		kx, ky := x.Kind(), y.Kind()
		numx, numy := kx == value.KindInt || kx == value.KindFloat, ky == value.KindInt || ky == value.KindFloat
		switch {
		case numx && numy:
			return value.NumEquals(x, y), nil
		case kx == ky || (kx == value.KindUndefined || kx == value.KindNull) && (ky == value.KindUndefined || ky == value.KindNull):
			return atom.StrictEquals(x, y) || x.IsNullish() && y.IsNullish(), nil
		case x.IsNullish() || y.IsNullish():
			// (document.all == null)
			return object.IsHTMLDDA(x) || object.IsHTMLDDA(y), nil
		case numx && ky == value.KindString:
			return value.NumEquals(x, atom.StringOf(y).ToNumber()), nil
		case kx == value.KindString && numy:
			return value.NumEquals(atom.StringOf(x).ToNumber(), y), nil
		case kx == value.KindBigInt && numy:
			c, ok := bigCmpNum(value.BigIntOf(x), y.Float64())
			return ok && c == 0, nil
		case numx && ky == value.KindBigInt:
			c, ok := bigCmpNum(value.BigIntOf(y), x.Float64())
			return ok && c == 0, nil
		case kx == value.KindBigInt && ky == value.KindString:
			b := stringToBigInt(atom.StringOf(y))
			return b != nil && b.Cmp(value.BigIntOf(x)) == 0, nil
		case kx == value.KindString && ky == value.KindBigInt:
			b := stringToBigInt(atom.StringOf(x))
			return b != nil && b.Cmp(value.BigIntOf(y)) == 0, nil
		case kx == value.KindBool:
			x = x.ToNumber()
		case ky == value.KindBool:
			y = y.ToNumber()
		case kx == value.KindObject && ky != value.KindObject:
			p, th := rt.ToPrimitive(x, "default")
			if th != nil {
				return false, th
			}
			x = p
		case ky == value.KindObject && kx != value.KindObject:
			p, th := rt.ToPrimitive(y, "default")
			if th != nil {
				return false, th
			}
			y = p
		default:
			return false, nil
		}
	}
}

// Typeof is typeof v.
func (rt *Runtime) Typeof(v value.Value) *atom.String {
	switch v.Kind() {
	case value.KindUndefined:
		return strUndefined
	case value.KindNull:
		return strObject
	case value.KindBool:
		return strBoolean
	case value.KindInt, value.KindFloat:
		return strNumber
	case value.KindString:
		return strString
	case value.KindSymbol:
		return strSymbol
	case value.KindBigInt:
		return strBigint
	}
	if object.IsHTMLDDA(v) {
		return strUndefined
	}
	if fnOfValue(v) != nil {
		return strFunction
	}
	return strObject
}

var (
	strObject   = atom.New("object")
	strBoolean  = atom.New("boolean")
	strNumber   = atom.New("number")
	strString   = atom.New("string")
	strSymbol   = atom.New("symbol")
	strBigint   = atom.New("bigint")
	strFunction = atom.New("function")
)

// InstanceOf is v instanceof c.
func (rt *Runtime) InstanceOf(v, c value.Value) (bool, *Throw) {
	co := object.Of(c)
	if co == nil {
		return false, rt.typeError("Right-hand side of 'instanceof' is not an object")
	}
	h, th := rt.getProp(c, co, rt.sym.hasInstance.Atom())
	if th != nil {
		return false, th
	}
	hf := fnOfValue(h)
	if hf == rt.hasInstanceFn && hf != nil {
		// (Function.prototype[Symbol.hasInstance], as if called: its
		// frame's in an error's stack)
		// (no receiver: V8's frame for it has no type, "at [Symbol.hasInstance]")
		rt.natives = append(rt.natives, nativeAt{fn: hf, frames: int32(len(rt.frames))})
		ok, th := rt.ordinaryHasInstance(c, v)
		rt.popNative()
		return ok, th
	}
	if !h.IsNullish() {
		if hf == nil {
			return false, rt.typeError("%s is not a function", rt.shownAt(h))
		}
		r, th := rt.Call(h, c, []value.Value{v})
		return truthy(r), th
	}
	if fnOfValue(c) == nil {
		return false, rt.typeError("Right-hand side of 'instanceof' is not callable")
	}
	return rt.ordinaryHasInstance(c, v)
}

// ordinaryHasInstance is OrdinaryHasInstance(c, v).
func (rt *Runtime) ordinaryHasInstance(c, v value.Value) (bool, *Throw) {
	f := fnOfValue(c)
	if f == nil {
		return false, nil
	}
	if b := f.boundFn(); b != nil {
		return rt.InstanceOf(v, b.target.Value())
	}
	o := object.Of(v)
	if o == nil {
		return false, nil
	}
	pv, th := rt.getProp(f.Value(), &f.Object, rt.atoms.prototype)
	if th != nil {
		return false, th
	}
	p := object.Of(pv)
	if p == nil {
		return false, rt.typeError("Function has non-object prototype '%s' in instanceof check", rt.describe(pv))
	}
	for q := o; ; {
		if q, th = rt.getPrototypeOf(q); th != nil || q == nil {
			return false, th
		}
		if q == p {
			return true, nil
		}
	}
}

// In is k in o.
func (rt *Runtime) In(k, ov value.Value) (bool, *Throw) {
	o := object.Of(ov)
	if o == nil {
		return false, rt.typeError("Cannot use 'in' operator to search for '%s' in %s", rt.shown(k), rt.shown(ov))
	}
	key, th := rt.ToPropertyKey(k)
	if th != nil {
		return false, th
	}
	return rt.hasProperty(o, key)
}

// exotic reports whether o's property lookups aren't ordinary ones: a
// proxy's, or a host class's.
func exotic(o *object.Object) bool { return o.IsProxy() || o.Class() != nil }

// globalHas is key in the global object (by its prototypes' own
// [[HasProperty]] from the first exotic one).
func (rt *Runtime) globalHas(key atom.Atom) (bool, *Throw) {
	for p := rt.Global; p != nil; p = p.Proto() {
		if exotic(p) {
			return rt.hasProperty(p, key)
		}
		if _, ok := p.GetOwnProperty(key); ok {
			return true, nil
		}
	}
	return false, nil
}

func hasProperty(o *object.Object, key atom.Atom) bool {
	for p := o; p != nil; p = p.Proto() {
		if _, ok := p.GetOwnProperty(key); ok {
			return true
		}
	}
	return false
}

// ---- property access

// getProp is o's key, with receiver as a getter's this.
func (rt *Runtime) getProp(receiver value.Value, o *object.Object, key atom.Atom) (value.Value, *Throw) {
	v, _ := o.Get(key)
	if v.HeapKind() == value.KindAccessor {
		return rt.callGetter(v, receiver, key)
	}
	return v, nil
}

// callGetter calls accessor acc's getter (of key) on receiver.
func (rt *Runtime) callGetter(acc value.Value, receiver value.Value, key atom.Atom) (value.Value, *Throw) {
	a := object.AccessorOf(acc)
	if a.Proxy != nil {
		return rt.proxyGet(a.Proxy, a.Key, receiver)
	}
	g := a.Get
	if g.IsUndefined() {
		return value.Undefined, nil
	}
	if f := fnOfValue(g); f != nil && f.alt != nil && f.alt.native != nil && f == rt.thrower {
		// (%ThrowTypeError%, nameless: V8's frame for it is the
		// getter's, "get arguments")
		rt.natives = append(rt.natives, nativeAt{fn: f, frames: int32(len(rt.frames)), name: "get " + rt.Atoms.Name(key).String()})
		v, th := f.alt.native(rt, receiver, nil)
		rt.popNative()
		return v, th
	}
	return rt.Call(g, receiver, nil)
}

// Get is v[key] for any value v.
func (rt *Runtime) Get(v value.Value, key atom.Atom) (value.Value, *Throw) {
	if o := object.Of(v); o != nil {
		return rt.getProp(v, o, key)
	}
	return rt.getPrimitive(v, key)
}

// protoOf is the prototype a primitive's properties come from.
func (rt *Runtime) protoOf(v value.Value) *object.Object {
	switch v.Kind() {
	case value.KindString:
		return rt.StringProto
	case value.KindInt, value.KindFloat:
		return rt.NumberProto
	case value.KindBool:
		return rt.BooleanProto
	case value.KindSymbol:
		return rt.SymbolProto
	case value.KindBigInt:
		return rt.BigIntProto
	}
	return nil
}

func (rt *Runtime) getPrimitive(v value.Value, key atom.Atom) (value.Value, *Throw) {
	if v.IsNullish() {
		if key == rt.sym.iterator.Atom() { // (V8's word for this one)
			return value.Undefined, rt.notIterable(v, nil, 0)
		}
		return value.Undefined, rt.typeError("Cannot read properties of %s (reading '%s')", rt.typeName(v), rt.keyText(key))
	}
	if s := atom.StringOf(v); s != nil {
		if key == rt.atoms.length {
			return value.Int(int32(s.Len())), nil
		}
		if i, ok := rt.Atoms.ArrayIndex(key); ok {
			if int(i) < s.Len() {
				return s.Slice(int(i), int(i)+1).Value(), nil
			}
			return value.Undefined, nil
		}
	}
	return rt.getProp(v, rt.protoOf(v), key)
}

// HostThrow parks th, thrown by an embedder's object hook (a class's
// DefineOwnProperty or Delete, which can't throw): the set or delete
// that called it fails with th.
func (rt *Runtime) HostThrow(th *Throw) { rt.hostThrow = th }

func (rt *Runtime) takeHostThrow() *Throw {
	th := rt.hostThrow
	rt.hostThrow = nil
	return th
}

// setFailed finishes an o.key = v that the object (or its cache) didn't
// do: a setter to call, an array's length to convert, or a failure.
func (rt *Runtime) setFailed(o *object.Object, receiver value.Value, key atom.Atom, v value.Value, r object.SetResult, acc *object.Accessor, strict bool) *Throw {
	if r == object.SetCallSetter {
		if acc.Proxy != nil && !acc.Proxy.IsProxy() {
			ok, th := rt.taSet(acc.Proxy, acc.Key, v, receiver)
			if th == nil && !ok && strict {
				th = rt.readOnly(key, receiver)
			}
			return th
		}
		if acc.Proxy != nil {
			ok, th := rt.proxySet(acc.Proxy, acc.Key, v, receiver)
			if th == nil && !ok && strict {
				th = rt.typeError("'set' on proxy: trap returned falsish for property '%s'", rt.Atoms.Name(key))
			}
			return th
		}
		if acc.Set.IsUndefined() {
			if strict {
				return rt.typeError("Cannot set property %s of %s which has only a getter", rt.Atoms.Name(key), rt.shown(receiver))
			}
			return nil
		}
		_, th := rt.Call(acc.Set, receiver, []value.Value{v})
		return th
	}
	if th := rt.takeHostThrow(); th != nil {
		return th // (the host's object threw, setting it)
	}
	if o.IsArray() && key == rt.atoms.length {
		if p, ok := o.GetOwnProperty(key); ok && p.Flags&object.Writable != 0 {
			n, th := rt.toArrayLength(v)
			if th != nil {
				return th
			}
			if o.SetLength(n) {
				return nil
			}
		}
	}
	if strict {
		if _, own := o.GetOwnProperty(key); !own && !o.Extensible() && o == object.Of(receiver) {
			return rt.typeError("Cannot add property %s, object is not extensible", rt.Atoms.Name(key))
		}
		return rt.readOnly(key, receiver)
	}
	return nil
}

// readOnly is the TypeError of a strict assignment to a read-only
// property.
func (rt *Runtime) readOnly(key atom.Atom, receiver value.Value) *Throw {
	return rt.typeError("Cannot assign to read only property '%s' of %s", rt.Atoms.Name(key), rt.typeShown(receiver))
}

// toArrayLength converts v to an array length, or throws a RangeError:
// ArraySetLength's ToUint32 and ToNumber, two conversions.
func (rt *Runtime) toArrayLength(v value.Value) (uint32, *Throw) {
	if _, th := rt.ToNumber(v); th != nil {
		return 0, th
	}
	n, th := rt.ToNumber(v)
	if th != nil {
		return 0, th
	}
	if l, ok := object.ValidLength(n); ok {
		return l, nil
	}
	return 0, rt.rangeError("Failed to set the 'length' property on 'Array': Invalid array length") // (V8's words, for a set)
}

// Set is o.key = v.
func (rt *Runtime) Set(ov value.Value, key atom.Atom, v value.Value, strict bool) *Throw {
	o := object.Of(ov)
	if o == nil {
		return rt.setPrimitive(ov, key, v, strict)
	}
	r, acc := o.Set(key, v)
	if r == object.SetDone {
		return nil
	}
	return rt.setFailed(o, ov, key, v, r, acc, strict)
}

func (rt *Runtime) setPrimitive(v value.Value, key atom.Atom, val value.Value, strict bool) *Throw {
	if v.IsNullish() {
		return rt.typeError("Cannot set properties of %s (setting '%s')", rt.typeName(v), rt.Atoms.Name(key))
	}
	// (OrdinarySet from the wrapper's prototype, whose chain may hold a
	// setter or a Proxy, with v the receiver: nothing's made on it)
	ok, th := rt.ordinarySet(rt.protoOf(v), key, val, v)
	if th == nil && !ok && strict {
		if s := atom.StringOf(v); s != nil {
			if i, ok := rt.Atoms.ArrayIndex(key); key == rt.atoms.length || ok && int(i) < s.Len() {
				return rt.readOnly(key, v) // (its length, an index of it)
			}
		}
		return rt.typeError("Cannot create property '%s' on %s", rt.Atoms.Name(key), rt.typeShown(v))
	}
	return th
}

// GetElem is v[k].
func (rt *Runtime) GetElem(v, k value.Value) (value.Value, *Throw) {
	if v.IsNullish() {
		var ks string
		if sym := atom.SymbolOf(k); sym == rt.sym.iterator {
			return value.Undefined, rt.notIterable(v, nil, 0)
		} else if sym != nil {
			ks = symbolText(sym)
		} else if str, th := rt.ToString(k); th == nil {
			ks = str.String()
		}
		return value.Undefined, rt.typeError("Cannot read properties of %s (reading '%s')", rt.typeName(v), ks)
	}
	if s := atom.StringOf(v); s != nil && k.IsInt() {
		if i := int(k.AsInt()); i >= 0 && i < s.Len() {
			return rt.charAt(s, i).Value(), nil
		}
	}
	key, th := rt.ToPropertyKey(k)
	if th != nil {
		return value.Undefined, th
	}
	return rt.Get(v, key)
}

// SetElem is v[k] = val.
func (rt *Runtime) SetElem(v, k, val value.Value, strict bool) *Throw {
	if v.IsNullish() {
		ks, _ := rt.ToString(k)
		return rt.typeError("Cannot set properties of %s (setting '%s')", rt.typeName(v), ks)
	}
	key, th := rt.ToPropertyKey(k)
	if th != nil {
		return th
	}
	return rt.Set(v, key, val, strict)
}

func (rt *Runtime) getGlobal(key atom.Atom) (value.Value, *Throw) {
	for p := rt.Global; p != nil; p = p.Proto() {
		if exotic(p) {
			// (a proxy or a host's object in the chain: its own
			// [[HasProperty]] and [[Get]], with the global as receiver)
			ok, th := rt.hasProperty(p, key)
			if th != nil {
				return value.Undefined, th
			}
			if ok {
				return rt.getProp(rt.Global.Value(), p, key)
			}
			break
		}
		if d, ok := p.GetOwnProperty(key); ok {
			if d.IsAccessor() {
				if d.Getter.IsUndefined() {
					return value.Undefined, nil
				}
				return rt.Call(d.Getter, rt.Global.Value(), nil)
			}
			return d.Value, nil
		}
	}
	if c, ok := rt.glexNames[key]; ok {
		return rt.getLexCell(c, key)
	}
	return value.Undefined, rt.referenceError("%s is not defined", rt.Atoms.Name(key))
}

func (rt *Runtime) setGlobal(key atom.Atom, v value.Value, ic *object.IC, strict bool) *Throw {
	if ic.SetHit(rt.Global, v) {
		return nil // (a var it has, writable: no more to check)
	}
	if strict {
		has, th := rt.globalHas(key)
		if th != nil {
			return th
		}
		if !has {
			if c, ok := rt.glexNames[key]; ok {
				return rt.setLexCell(c, key, v)
			}
			return rt.referenceError("%s is not defined", rt.Atoms.Name(key))
		}
	}
	before := rt.Global.Shape()
	r, acc := ic.Set(rt.Global, key, v)
	if r == object.SetDone {
		if rt.Global.Shape() != before {
			// (it added key: code compiled before a later script
			// declared key a global lexical sets that instead)
			if c, ok := rt.glexNames[key]; ok {
				if p, ok := rt.Global.GetOwnProperty(key); ok && p.Flags == object.Default {
					rt.Global.Delete(key)
					return rt.setLexCell(c, key, v)
				}
			}
		}
		return nil
	}
	if r == object.SetFailed {
		if _, own := rt.Global.GetOwnProperty(key); !own {
			if c, ok := rt.glexNames[key]; ok {
				return rt.setLexCell(c, key, v)
			}
		}
	}
	return rt.setFailed(rt.Global, rt.Global.Value(), key, v, r, acc, strict)
}

// getLexCell and setLexCell are a global lexical's get and set, for code
// compiled before a later script declared it (which looks it up by name).
func (rt *Runtime) getLexCell(c int, key atom.Atom) (value.Value, *Throw) {
	v := rt.glex[c]
	if v.IsHole() {
		return value.Undefined, rt.referenceError("Cannot access '%s' before initialization", rt.Atoms.Name(key))
	}
	return v, nil
}

func (rt *Runtime) setLexCell(c int, key atom.Atom, v value.Value) *Throw {
	switch {
	case rt.glex[c].IsHole():
		return rt.referenceError("Cannot access '%s' before initialization", rt.Atoms.Name(key))
	case rt.glexConst[c]:
		return rt.typeError("Assignment to constant variable.")
	}
	rt.glex[c] = v
	return nil
}

// Delete is delete o[key].
func (rt *Runtime) Delete(v value.Value, key atom.Atom, strict bool) (bool, *Throw) {
	o, th := rt.ToObject(v)
	if th != nil {
		return false, th
	}
	ok, th := rt.deleteProperty(o, key)
	if th != nil || ok {
		return ok, th
	}
	if th := rt.takeHostThrow(); th != nil {
		return false, th
	}
	if strict {
		return false, rt.typeError("Cannot delete property '%s' of %s", rt.Atoms.Name(key), rt.shown(v))
	}
	return false, nil
}

// ---- literals

func (rt *Runtime) objLit(site *compiler.ObjSite, vals []value.Value) *object.Object {
	s := site.Shape
	if s == nil {
		s = rt.Realm.RootShape(rt.ObjectProto)
		for _, k := range site.Keys {
			s = s.WithProperty(k, object.Default)
		}
		site.Shape = s
	}
	return object.NewWithShape(s, vals)
}

func (rt *Runtime) arrayLit(vals []value.Value) *object.Object {
	for _, v := range vals {
		if v.IsHole() {
			a := object.NewArray(rt.Realm, rt.ArrayProto)
			for j, v := range vals {
				if !v.IsHole() {
					a.SetIndex(uint32(j), v)
				}
			}
			a.SetLength(uint32(len(vals)))
			return a
		}
	}
	return object.NewArrayOf(rt.Realm, rt.ArrayProto, append([]value.Value(nil), vals...))
}

// NewArray makes an array of vals (which it keeps).
func (rt *Runtime) NewArray(vals []value.Value) *object.Object {
	return object.NewArrayOf(rt.Realm, rt.ArrayProto, vals)
}

// NewObject makes an ordinary object inheriting from Object.prototype.
func (rt *Runtime) NewObject() *object.Object { return object.New(rt.Realm, rt.ObjectProto) }

// keyText is a property key as an error message names it: a symbol as
// Symbol(its description).
func (rt *Runtime) keyText(k atom.Atom) string {
	if sym := rt.Atoms.Symbol(k); sym != nil {
		return symbolText(sym)
	}
	if n := rt.Atoms.Name(k); n != nil {
		return n.String()
	}
	return ""
}

func symbolText(sym *atom.Symbol) string {
	if sym.Description == nil {
		return "Symbol()"
	}
	return "Symbol(" + sym.Description.String() + ")"
}
