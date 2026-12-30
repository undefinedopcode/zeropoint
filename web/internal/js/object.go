package js

import (
	"math"
	"math/big"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/interp"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Object is a JS object. Its methods that can run script code (getters,
// setters, proxy traps) panic with an *Exception when it throws.
type Object object.Object

func (o *Object) raw() *object.Object { return (*object.Object)(o) }

// Runtime is the runtime o belongs to.
func (o *Object) Runtime() *Runtime { return runtimeOf(o.raw()) }

// Value is o as a Value (null for a nil o).
func (o *Object) Value() Value {
	if o == nil {
		return Null
	}
	return Value(o.raw().Value())
}

// Flags are a property's attributes.
type Flags uint8

const (
	Writable     = Flags(object.Writable)
	Enumerable   = Flags(object.Enumerable)
	Configurable = Flags(object.Configurable)
	// Default is a plain assignment's: writable, enumerable and
	// configurable.
	Default = Writable | Enumerable | Configurable
	// Method is a built-in method's: writable and configurable.
	Method = Writable | Configurable
)

func (o *Object) key(name string) atom.Atom { return o.raw().Realm().Atoms.InternString(name) }

// Get is o[name].
func (o *Object) Get(name string) Value { return o.GetKey(Key(o.key(name))) }

// GetKey is o[k].
func (o *Object) GetKey(k Key) Value {
	r := o.Runtime()
	v, th := r.rt.Get(o.raw().Value(), atom.Atom(k))
	r.must(th)
	return Value(v)
}

// GetProperty is o[k], k any value (a string or symbol; others are
// converted to keys), with receiver as getters' this (a proxy's get
// trap passing a lookup on to its target).
func (o *Object) GetProperty(k, receiver Value) Value {
	r := o.Runtime()
	key, th := r.rt.ToPropertyKey(k.raw())
	r.must(th)
	v, th := r.rt.GetWithReceiver(o.raw(), key, receiver.raw())
	r.must(th)
	return Value(v)
}

// HasProperty is k in o, k any value.
func (o *Object) HasProperty(k Value) bool {
	r := o.Runtime()
	key, th := r.rt.ToPropertyKey(k.raw())
	r.must(th)
	ok, th := r.rt.HasProperty(o.raw(), key)
	r.must(th)
	return ok
}

// GetIndex is o[i].
func (o *Object) GetIndex(i int) Value {
	r := o.Runtime()
	v, th := r.rt.GetElem(o.raw().Value(), Int(i).raw())
	r.must(th)
	return Value(v)
}

// Set is o[name] = v, as strict code does it (a TypeError if it fails).
func (o *Object) Set(name string, v Value) {
	o.nameAnon(v, name)
	o.SetKey(Key(o.key(name)), v)
}

// nameAnon names v by the property it's put in, if it's a function
// written in Go with no name (a host's built-ins have their names).
func (o *Object) nameAnon(v Value, name string) {
	if f := v.Object(); f != nil {
		o.Runtime().rt.NameAnon(f.raw(), name)
	}
}

// SetKey is o[k] = v.
func (o *Object) SetKey(k Key, v Value) {
	r := o.Runtime()
	r.must(r.rt.Set(o.raw().Value(), atom.Atom(k), v.raw(), true))
}

// SetIndex is o[i] = v.
func (o *Object) SetIndex(i int, v Value) {
	r := o.Runtime()
	r.must(r.rt.SetElem(o.raw().Value(), Int(i).raw(), v.raw(), true))
}

// Has is name in o.
func (o *Object) Has(name string) bool { return o.HasKey(Key(o.key(name))) }

// HasKey is k in o.
func (o *Object) HasKey(k Key) bool {
	r := o.Runtime()
	ok, th := r.rt.HasProperty(o.raw(), atom.Atom(k))
	r.must(th)
	return ok
}

// HasOwn is Object.hasOwn(o, name).
func (o *Object) HasOwn(name string) bool { return o.HasOwnKey(Key(o.key(name))) }

// HasOwnKey is Object.hasOwn(o, k).
func (o *Object) HasOwnKey(k Key) bool {
	r := o.Runtime()
	_, ok, th := r.rt.GetOwnProperty(o.raw(), atom.Atom(k))
	r.must(th)
	return ok
}

// OwnData is o's own data property name's value (not a proxy's; false
// if it has none, or an accessor).
func (o *Object) OwnData(name string) (Value, bool) {
	if o.raw().IsProxy() {
		return Undefined, false
	}
	p, ok := o.raw().GetOwnProperty(o.key(name))
	if !ok || p.Flags&object.IsAccessor != 0 {
		return Undefined, false
	}
	return Value(p.Value), true
}

// TakeAccessor takes o's own accessor property name off it, giving its
// getter and setter (nil: none).
func (o *Object) TakeAccessor(name string) (fns [2]*Object) {
	k := o.key(name)
	p, ok := o.raw().GetOwnProperty(k)
	if !ok || p.Flags&object.IsAccessor == 0 {
		return fns
	}
	o.raw().Delete(k)
	return [2]*Object{(*Object)(object.Of(p.Getter)), (*Object)(object.Of(p.Setter))}
}

// SetWindow marks o a window's proxy: window functions may be called on it.
func (o *Object) SetWindow() { o.raw().SetWindow() }

// Delete is delete o[name] (false if it can't be).
func (o *Object) Delete(name string) bool { return o.DeleteKey(Key(o.key(name))) }

// DeleteKey is delete o[k].
func (o *Object) DeleteKey(k Key) bool {
	r := o.Runtime()
	ok, th := r.rt.DeleteProperty(o.raw(), atom.Atom(k))
	r.must(th)
	return ok
}

// Define defines a data property (a TypeError if it can't be).
func (o *Object) Define(name string, v Value, f Flags) {
	o.nameAnon(v, name)
	o.DefineKey(Key(o.key(name)), v, f)
}

// DefineKey defines a data property keyed k.
func (o *Object) DefineKey(k Key, v Value, f Flags) {
	o.define(atom.Atom(k), object.Property{Value: v.raw(), Flags: object.Flags(f)})
}

func (o *Object) define(k atom.Atom, p object.Property) {
	if o.raw().Class() == nil && !o.raw().IsProxy() {
		if o.raw().DefineOwnProperty(k, p) {
			return
		}
	} else {
		r := o.Runtime()
		ok, th := r.rt.DefineProperty(o.raw(), k, p)
		r.must(th)
		if ok {
			return
		}
	}
	panic(o.Runtime().TypeError("Cannot define property %s", keyString(o.raw().Realm().Atoms, k)))
}

// DefineAccessor defines an accessor property; get and set are
// functions, or nil.
func (o *Object) DefineAccessor(name string, get, set *Object, f Flags) {
	if get != nil {
		o.nameAnon(get.Value(), "get "+name)
	}
	if set != nil {
		o.nameAnon(set.Value(), "set "+name)
	}
	o.DefineAccessorKey(Key(o.key(name)), get, set, f)
}

// DefineAccessorKey defines an accessor property keyed k.
func (o *Object) DefineAccessorKey(k Key, get, set *Object, f Flags) {
	p := object.Property{Getter: value.Undefined, Setter: value.Undefined, Flags: object.Flags(f)&^object.Writable | object.IsAccessor}
	if get != nil {
		p.Getter = get.raw().Value()
	}
	if set != nil {
		p.Setter = set.raw().Value()
	}
	o.define(atom.Atom(k), p)
}

// SetMethod defines a method written in Go (writable, configurable, not
// enumerable, as built-in methods are), and returns its function.
func (o *Object) SetMethod(name string, length int, f Func) *Object {
	fn := o.Runtime().NewFunction(name, length, f)
	o.Define(name, fn.Value(), Method)
	return fn
}

// SetOperation defines a WebIDL operation written in Go (writable,
// enumerable, configurable), and returns its function.
func (o *Object) SetOperation(name string, length int, f Func) *Object {
	r := o.Runtime()
	if x, ok := r.RealmOf(o); ok {
		r = x // (it's of o's realm, whichever is current)
	}
	fn := r.NewFunction(name, length, f)
	o.Define(name, fn.Value(), Default)
	return fn
}

// SlotKey is a key for the embedder's hidden values on objects (Slot):
// they're Go values, invisible to scripts. Keys are made once, as
// package variables, and serve every runtime.
type SlotKey struct{ name string }

// NewSlotKey makes a slot key (name is for debugging).
func NewSlotKey(name string) *SlotKey { return &SlotKey{name} }

// Slot is o's value for k (nil: none). A proxy's is its target's,
// unless it has its own.
func (o *Object) Slot(k *SlotKey) any {
	for x := o.raw(); x != nil; x = interp.ProxyTarget(x) {
		if v := x.SlotValue(k); v != nil {
			return v
		}
	}
	return nil
}

// ProxyTarget is proxy o's target (nil: o isn't a proxy, or it's been
// revoked).
func (o *Object) ProxyTarget() *Object { return (*Object)(interp.ProxyTarget(o.raw())) }

// SetSlot sets o's value for k.
// SetTwin makes o one of the objects numbered n, which are all === each
// other (a window's proxies and its global).
func (o *Object) SetTwin(n uint64) { o.raw().SetTwin(n) }

func (o *Object) SetSlot(k *SlotKey, v any) { o.raw().SetSlot(k, v) }

// MarkError has o be an error by Error.isError (a DOMException).
func (o *Object) MarkError() { interp.MarkError(o.raw()) }

// SetAccessor defines an accessor written in Go (set nil: read-only),
// with flags f (WebIDL attributes are Enumerable|Configurable).
func (o *Object) SetAccessor(name string, get, set Func, f Flags) {
	r := o.Runtime()
	var g, s *Object
	if get != nil {
		g = r.NewFunction("get "+name, 0, get)
	}
	if set != nil {
		s = r.NewFunction("set "+name, 1, set)
	}
	o.DefineAccessor(name, g, s, f)
}

// Keys are o's own enumerable string keys, as Object.keys gives them.
func (o *Object) Keys() []string {
	r := o.Runtime()
	ks, th := r.rt.OwnKeys(o.raw())
	r.must(th)
	tab := o.raw().Realm().Atoms
	out := make([]string, 0, len(ks))
	for _, k := range ks {
		if tab.IsSymbol(k) {
			continue
		}
		p, ok, th := r.rt.GetOwnProperty(o.raw(), k)
		r.must(th)
		if ok && p.Flags&object.Enumerable != 0 {
			out = append(out, tab.Name(k).String())
		}
	}
	return out
}

// Proto is o's prototype (nil: none).
func (o *Object) Proto() *Object {
	r := o.Runtime()
	p, th := r.rt.GetPrototypeOf(o.raw())
	r.must(th)
	return (*Object)(p)
}

// FixProto has o keep the prototype it has, as an immutable prototype
// exotic object does (of a Proxy: its target's).
func (o *Object) FixProto() { o.raw().FixProto() }

// SetProto sets o's prototype (false if it can't be).
func (o *Object) SetProto(p *Object) bool {
	r := o.Runtime()
	ok, th := r.rt.SetPrototypeOf(o.raw(), (*object.Object)(p))
	r.must(th)
	return ok
}

// Embedded is the embedder's value attached to o (nil: none).
func (o *Object) Embedded() any { return o.raw().Embedded() }

// Embed attaches the embedder's value v to o (a DOM node to its
// wrapper). The engine never looks at it.
func (o *Object) Embed(v any) { o.raw().Embed(v) }

// SetHTMLDDA gives o [[IsHTMLDDA]], as document.all has: typeof gives
// "undefined", it's falsy, and == null and undefined.
func (o *Object) SetHTMLDDA() { o.raw().SetHTMLDDA() }

// IsFunction reports whether o is callable.
func (o *Object) IsFunction() bool { return o.raw().IsCallable() }

// IsConstructor reports whether o is a constructor.
func (o *Object) IsConstructor() bool { return interp.IsConstructor(o.raw().Value()) }

// IsArray reports whether o is an array (or a proxy for one).
func (o *Object) IsArray() bool {
	r := o.Runtime()
	ok, th := r.rt.IsArray(o.raw().Value())
	r.must(th)
	return ok
}

// IsProxy reports whether o is a proxy.
func (o *Object) IsProxy() bool { return o.raw().IsProxy() }

// IsError reports whether o is an error object.
func (o *Object) IsError() bool { return o.Runtime().rt.IsError(o.raw().Value()) }

// Class is o's class ("Object", "Array", "Function", "Error", "Date",
// "RegExp", ...).
func (o *Object) Class() string { return o.Runtime().rt.ClassOf(o.raw().Value()) }

// Call calls o with this and args.
func (o *Object) Call(this Value, args ...Value) (Value, error) {
	return o.Runtime().Call(o.Value(), this, args...)
}

// Len is o.length as an integer (0 if it isn't a number).
func (o *Object) Len() int {
	if o.raw().IsArray() && o.raw().Class() == nil {
		return int(o.raw().Length())
	}
	f, _ := o.Get("length").AsFloat()
	if math.IsNaN(f) || f < 0 {
		return 0
	}
	return int(min(f, math.MaxInt32))
}

// ---- making objects

// NewObject is a new plain object.
func (r *Runtime) NewObject() *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.NewObject() })
	}
	return (*Object)(r.rt.NewObject())
}

// NewObjectWithProto is a new ordinary object with prototype proto
// (nil: none).
func (r *Runtime) NewObjectWithProto(proto *Object) *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.NewObjectWithProto(proto) })
	}
	return (*Object)(object.New(r.rt.Realm, (*object.Object)(proto)))
}

// NewArray is a new array of vals.
func (r *Runtime) NewArray(vals ...Value) *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.NewArray(vals...) })
	}
	return (*Object)(r.rt.NewArray(raws(vals)))
}

// NewStrings is a new array of strings.
func (r *Runtime) NewStrings(s []string) *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.NewStrings(s) })
	}
	vals := make([]value.Value, len(s))
	for i, x := range s {
		vals[i] = atom.New(x).Value()
	}
	return (*Object)(r.rt.NewArray(vals))
}

// NewProxy is new Proxy(target, handler), as the embedder's own: an
// exotic platform object, to its interface's attributes.
func (r *Runtime) NewProxy(target, handler *Object) *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.NewProxy(target, handler) })
	}
	p, th := r.rt.NewProxy(target.raw(), handler.raw())
	r.must(th)
	p.SetHostProxy()
	return (*Object)(p)
}

// ---- conversions (they can run script code: they panic with what it
// throws)

// ToString is ToString(v).
func (r *Runtime) ToString(v Value) string {
	if r.foreign() {
		return inRealm(r, func() string { return r.ToString(v) })
	}
	if s := atom.StringOf(v.raw()); s != nil {
		return s.String()
	}
	s, th := r.rt.ToString(v.raw())
	r.must(th)
	return s.String()
}

// ToNumber is ToNumber(v).
func (r *Runtime) ToNumber(v Value) float64 {
	if v.raw().IsNumber() {
		return v.raw().Float64()
	}
	n, th := r.rt.ToNumber(v.raw())
	r.must(th)
	return n.Float64()
}

// ToBigInt64 is ToBigInt64(v): BigInt(v) wrapped to 64 bits (a Number
// throws, as for BigInt64Array).
func (r *Runtime) ToBigInt64(v Value) int64 {
	if r.foreign() {
		return inRealm(r, func() int64 { return r.ToBigInt64(v) })
	}
	b, th := r.rt.ToBigInt(v.raw())
	r.must(th)
	return new(big.Int).And(b, maxU64).Int64()
}

var maxU64 = new(big.Int).SetUint64(math.MaxUint64)

// BigInt is the BigInt i.
func BigInt(i int64) Value { return Value(value.NewBigInt(big.NewInt(i))) }

// DetachArrayBuffer detaches o, an ArrayBuffer (its bytes are no longer
// its: a host's that it lent them).
func (o *Object) DetachArrayBuffer() bool {
	return o.Runtime().rt.DetachArrayBuffer(o.raw().Value())
}

// FunctionPlace is where function o is written: its script's name and
// the offset there of its parameters (an arrow function's start), and its
// name ("", -1, "" for one that isn't a script's).
func (o *Object) FunctionPlace() (file, name string, pos int) {
	return o.Runtime().rt.FunctionPlace(o.raw().Value())
}

// ShareArrayBuffer notes that o, an ArrayBuffer, is a shared memory's,
// which can't be stored (Runtime.CloneStored).
func (o *Object) ShareArrayBuffer() { o.Runtime().rt.ShareArrayBuffer(o.raw().Value()) }

// HoldArrayBuffer makes o, an ArrayBuffer over a host's bytes, one that
// scripts can't detach, and, if resize isn't nil, resizable up to max
// bytes by it (it says whether it did, and gives o its bytes).
func (o *Object) HoldArrayBuffer(max int, resize func(n int) bool) {
	o.Runtime().rt.HoldArrayBuffer(o.raw().Value(), max, resize)
}

// SetArrayBufferData gives o, a resizable ArrayBuffer over a host's
// bytes, those it has now.
func (o *Object) SetArrayBufferData(data []byte) {
	o.Runtime().rt.SetArrayBufferData(o.raw().Value(), data)
}

// ToInteger is ToIntegerOrInfinity(v), clamped to an int64.
func (r *Runtime) ToInteger(v Value) int64 {
	f := r.ToNumber(v)
	switch {
	case math.IsNaN(f):
		return 0
	case f >= math.MaxInt64:
		return math.MaxInt64
	case f <= math.MinInt64:
		return math.MinInt64
	}
	return int64(f)
}

// ToInt32 is ToInt32(v).
func (r *Runtime) ToInt32(v Value) int32 {
	if v.raw().IsInt() {
		return v.raw().AsInt()
	}
	return value.ToInt32(r.ToNumber(v))
}

// ToUint32 is ToUint32(v).
func (r *Runtime) ToUint32(v Value) uint32 { return uint32(r.ToInt32(v)) }

// ToObject is ToObject(v) (a TypeError for null and undefined).
func (r *Runtime) ToObject(v Value) *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.ToObject(v) })
	}
	o, th := r.rt.ToObject(v.raw())
	r.must(th)
	return (*Object)(o)
}

// ToPrimitive is ToPrimitive(v, hint) ("default", "number", "string").
func (r *Runtime) ToPrimitive(v Value, hint string) Value {
	if r.foreign() {
		return inRealm(r, func() Value { return r.ToPrimitive(v, hint) })
	}
	p, th := r.rt.ToPrimitive(v.raw(), hint)
	r.must(th)
	return Value(p)
}

// InstanceOf is v instanceof c.
func (r *Runtime) InstanceOf(v Value, c *Object) bool {
	if r.foreign() {
		return inRealm(r, func() bool { return r.InstanceOf(v, c) })
	}
	ok, th := r.rt.InstanceOf(v.raw(), c.Value().raw())
	r.must(th)
	return ok
}

// LooseEquals is v == w.
func (r *Runtime) LooseEquals(v, w Value) bool {
	if r.foreign() {
		return inRealm(r, func() bool { return r.LooseEquals(v, w) })
	}
	ok, th := r.rt.LooseEquals(v.raw(), w.raw())
	r.must(th)
	return ok
}

// Describe is v for a message, running no script code.
func (r *Runtime) Describe(v Value) string {
	if r.foreign() {
		return inRealm(r, func() string { return r.Describe(v) })
	}
	return r.rt.Describe(v.raw())
}

var _ = interp.IsCallable

// keyString is k for a message.
func keyString(t *atom.Table, k atom.Atom) string {
	if t.IsSymbol(k) {
		if d := t.Symbol(k).Description; d != nil {
			return "Symbol(" + d.String() + ")"
		}
		return "Symbol()"
	}
	return t.Name(k).String()
}
