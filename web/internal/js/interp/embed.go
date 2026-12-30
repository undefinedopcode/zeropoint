package interp

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// What the public API (web/internal/js) needs of the runtime's
// internals.

// OrdinaryCreate is OrdinaryCreateFromConstructor(newTarget, def): an
// object whose prototype is newTarget's prototype property (def's realm's
// def if that isn't an object). nil newTarget: def.
func (rt *Runtime) OrdinaryCreate(newTarget, def *object.Object) (*object.Object, *Throw) {
	if newTarget == nil {
		return object.New(rt.Realm, def), nil
	}
	return rt.ordinaryCreateFromConstructor(newTarget, def)
}

// NewArrayBuffer is an ArrayBuffer holding data (not copied).
func (rt *Runtime) NewArrayBuffer(data []byte) *object.Object {
	o := object.New(rt.Realm, rt.arrayBufferProto)
	o.SetHost(&arrayBuffer{data: data, max: -1})
	return o
}

// FunctionPlace is where function v is written: its script's name and the
// offset there of its parameters (an arrow function's start), and its
// name ("", "", -1 for one that isn't a script's).
func (rt *Runtime) FunctionPlace(v value.Value) (file, name string, pos int) {
	f := fnOfValue(v)
	if f == nil || f.code == nil || f.code.File == nil || rt.builtinFiles[f.code.File.Name()] {
		return "", "", -1
	}
	c := f.code
	pos = c.SourceStart
	if c.Source != nil && !c.Arrow && pos >= 0 && pos < len(*c.Source) {
		if i := strings.IndexByte((*c.Source)[pos:], '('); i >= 0 {
			pos += i
		}
	}
	if c.Name != nil {
		name = c.Name.String()
	}
	return c.File.Name(), name, pos
}

// ShareArrayBuffer notes that v's a shared memory's.
func (rt *Runtime) ShareArrayBuffer(v value.Value) {
	if b := bufferOf(v); b != nil {
		b.shared = true
	}
}

// HoldArrayBuffer makes v, an ArrayBuffer over a host's bytes, one that
// scripts can't detach, and, if resize isn't nil, resizable up to max
// bytes by it.
func (rt *Runtime) HoldArrayBuffer(v value.Value, max int, resize func(n int) bool) {
	if b := bufferOf(v); b != nil {
		b.held = true
		if resize != nil {
			b.max, b.resize = max, resize
		}
	}
}

// SetArrayBufferData gives v, a resizable ArrayBuffer over a host's
// bytes, those it has now.
func (rt *Runtime) SetArrayBufferData(v value.Value, data []byte) {
	if b := bufferOf(v); b != nil && !b.detached {
		b.data = data
	}
}

// ArrayBufferData is v's bytes if it's an ArrayBuffer (nil if it's
// detached).
func (rt *Runtime) ArrayBufferData(v value.Value) ([]byte, bool) {
	b := bufferOf(v)
	if b == nil {
		return nil, false
	}
	if b.detached {
		return nil, true
	}
	return b.data, true
}

// TypedArrayKind is a typed array's element type.
type TypedArrayKind uint8

const (
	Int8Array TypedArrayKind = iota
	Uint8Array
	Uint8ClampedArray
	Int16Array
	Uint16Array
	Int32Array
	Uint32Array
	Float16Array
	Float32Array
	Float64Array
	BigInt64Array
	BigUint64Array
	DataView TypedArrayKind = 255
)

// ViewData is the bytes an ArrayBuffer view (a typed array or a
// DataView) sees, and its kind; ok false if v isn't one. Out of bounds
// or detached, the bytes are nil.
func (rt *Runtime) ViewData(v value.Value) (data []byte, kind TypedArrayKind, ok bool) {
	o := object.Of(v)
	if o == nil {
		return nil, 0, false
	}
	switch t := o.Host().(type) {
	case *typedArray:
		n, out := t.length()
		if out {
			return nil, TypedArrayKind(t.kind), true
		}
		return t.buf.data[t.offset : t.offset+n*t.size()], TypedArrayKind(t.kind), true
	case *dataView:
		n, out := t.length()
		if out {
			return nil, DataView, true
		}
		return t.buf.data[t.offset : t.offset+n], DataView, true
	}
	return nil, 0, false
}

// NewTypedArray is a typed array of kind over a new buffer holding data
// (not copied; its length a multiple of the element size).
func (rt *Runtime) NewTypedArray(kind TypedArrayKind, data []byte) *object.Object {
	k := taKind(kind)
	bo := rt.NewArrayBuffer(data)
	t := &typedArray{kind: k, buf: bo.Host().(*arrayBuffer), bufObj: bo, fixed: len(data) / taSizes[k]}
	o := object.NewWithClass(rt.Realm, rt.taProtos[k], rt.taClass)
	o.SetHost(t)
	return o
}

// NewPromise is a pending promise and the functions that settle it
// (each does nothing once it's settled; resolving with a thenable
// follows it).
func (rt *Runtime) NewPromise() (o *object.Object, resolve, reject func(value.Value)) {
	o, p := rt.newPromise(rt.promiseProto)
	done := false
	resolve = func(v value.Value) {
		if !done {
			done = true
			rt.resolveWith(o, p, v)
		}
	}
	reject = func(v value.Value) {
		if !done {
			done = true
			rt.settle(p, pRejected, v)
		}
	}
	return o, resolve, reject
}

// NewProxy is new Proxy(target, handler).
func (rt *Runtime) NewProxy(target, handler *object.Object) (*object.Object, *Throw) {
	return rt.proxyCreate(target.Value(), handler.Value())
}

// errorLike marks a host's objects that are errors too.
var errorLike = new(byte)

// MarkError has o, a host's object, be an error by Error.isError (a
// DOMException).
func MarkError(o *object.Object) { o.SetSlot(errorLike, true) }

// IsError reports whether v is an error object (Error.isError).
func (rt *Runtime) IsError(v value.Value) bool {
	if o := object.Of(v); o != nil {
		_, ok := o.Host().(*errorTag)
		return ok
	}
	return false
}

// NewError is a new error of a built-in kind ("TypeError", ...) with
// message msg, made here (its stack is the running script's).
func (rt *Runtime) NewError(kind, msg string) *object.Object {
	if rt.errorProtos[kind] == nil {
		kind = "Error"
	}
	return rt.newError(kind, msg)
}

// ErrorProtoOf is the prototype of a built-in error kind (nil: no such
// kind).
func (rt *Runtime) ErrorProtoOf(kind string) *object.Object { return rt.errorProtos[kind] }

// IsCallable reports whether v is a function.
func IsCallable(v value.Value) bool { return fnOfValue(v) != nil }

// IsConstructor reports whether v is a constructor.
func IsConstructor(v value.Value) bool {
	f := fnOfValue(v)
	return f != nil && f.IsConstructor()
}

// FuncOf is v as a *Function (nil: not one).
func FuncOf(v value.Value) *Function { return fnOfValue(v) }

// ThrowOf is the throw an error from Run, RunScript, Call... carries
// (nil if err isn't one).
func ThrowOf(err error) *Throw {
	if e, ok := err.(*Error); ok {
		return &Throw{Value: e.Value, uncatchable: e.uncatchable}
	}
	return nil
}

// Uncatchable reports whether th is an interrupt (no handler catches
// it).
func (th *Throw) Uncatchable() bool { return th.uncatchable }

// At is where an interrupted script was (nil for other throws).
func (th *Throw) At() []StackFrame { return th.at }

// Uncatchable is an interrupt's throw, for a native to pass on.
func Uncatchable() *Throw { return &Throw{uncatchable: true} }

// ErrorOf is th as the error Run gives.
func (rt *Runtime) ErrorOf(th *Throw) error { return rt.errorOf(th) }

// The internal methods, as proxies have them too.

// DefineProperty is [[DefineOwnProperty]] with a complete descriptor p.
func (rt *Runtime) DefineProperty(o *object.Object, key atom.Atom, p object.Property) (bool, *Throw) {
	has := hasEnumerable | hasConfigurable
	if p.IsAccessor() {
		has |= hasGet | hasSet
	} else {
		has |= hasValue | hasWritable
	}
	return rt.defineOwn(o, key, descriptor{Property: p, has: has})
}

// GetOwnProperty is [[GetOwnProperty]].
func (rt *Runtime) GetOwnProperty(o *object.Object, key atom.Atom) (object.Property, bool, *Throw) {
	return rt.getOwnProperty(o, key)
}

// HasProperty is [[HasProperty]].
func (rt *Runtime) HasProperty(o *object.Object, key atom.Atom) (bool, *Throw) {
	return rt.hasProperty(o, key)
}

// DeleteProperty is [[Delete]].
func (rt *Runtime) DeleteProperty(o *object.Object, key atom.Atom) (bool, *Throw) {
	return rt.deleteProperty(o, key)
}

// OwnKeys is [[OwnPropertyKeys]].
func (rt *Runtime) OwnKeys(o *object.Object) ([]atom.Atom, *Throw) { return rt.ownKeys(o) }

// GetPrototypeOf is [[GetPrototypeOf]].
func (rt *Runtime) GetPrototypeOf(o *object.Object) (*object.Object, *Throw) {
	return rt.getPrototypeOf(o)
}

// SetPrototypeOf is [[SetPrototypeOf]].
func (rt *Runtime) SetPrototypeOf(o, p *object.Object) (bool, *Throw) {
	return rt.setPrototypeOf(o, p)
}

// IsArray is IsArray(v) (a proxy for an array is one).
func (rt *Runtime) IsArray(v value.Value) (bool, *Throw) { return rt.isArray(v) }

// ClassOf is v's class as Object.prototype.toString would name it
// without its toStringTag ("Array", "Function", "Error", "Date", ...).
func (rt *Runtime) ClassOf(v value.Value) string { return rt.classOf(v) }

// Describe is v for a message, running no script code.
func (rt *Runtime) Describe(v value.Value) string { return rt.describe(v) }

// Running reports whether script code (or a native it called) is
// running.
func (rt *Runtime) Running() bool { return len(rt.frames) > 0 || rt.nativeDepth > 0 }

// ArrayIterationPristine reports whether iterating array o gives its
// elements in order (its @@iterator and %ArrayIteratorPrototype%.next
// are the built-ins).
func (rt *Runtime) ArrayIterationPristine(o *object.Object) bool { return rt.plainArrayIter(o) }

// Iterate calls f with each value v's iterator gives, till f returns
// false or the iterator is done; stopping early, or f panicking, closes
// the iterator.
func (rt *Runtime) Iterate(v value.Value, f func(value.Value) bool) (th *Throw) {
	it, next, th := rt.getIterator(v)
	if th != nil {
		return th
	}
	ok := false
	defer func() {
		if !ok {
			rt.iterClose(it, true)
		}
	}()
	for {
		x, done, th := rt.iterStep(it, next)
		if th != nil {
			ok = true // (a throw from the iterator itself: no close)
			return th
		}
		if done {
			ok = true
			return nil
		}
		if !f(x) {
			ok = true
			return rt.iterClose(it, false)
		}
	}
}

// ProxyTarget is proxy o's target (nil: o isn't a proxy, or it's been
// revoked).
func ProxyTarget(o *object.Object) *object.Object {
	if d := proxyOf(o); d != nil {
		return d.target
	}
	return nil
}

// GetWithReceiver is o's [[Get]] of key with receiver as getters' this.
func (rt *Runtime) GetWithReceiver(o *object.Object, key atom.Atom, receiver value.Value) (value.Value, *Throw) {
	return rt.getProp(receiver, o, key)
}

// NameAnon names o, if it's a native function with no name yet (an
// empty one): a property's name, as a host's built-ins have theirs.
func (rt *Runtime) NameAnon(o *object.Object, name string) {
	f := fnOf(o)
	if f == nil || f.alt == nil || f.alt.native == nil || f.alt.bound != nil {
		return
	}
	if p, ok := o.GetOwnProperty(rt.atoms.name); ok && (p.Flags&object.IsAccessor != 0 || truthy(p.Value)) {
		return
	}
	o.DefineOwnProperty(rt.atoms.name, object.Property{Value: atom.New(name).Value(), Flags: object.Configurable})
}
