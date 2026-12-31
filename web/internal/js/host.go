package js

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/interp"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
	"slices"
)

// ---- interfaces (WebIDL's: a constructor and its prototype)

// Interface is a WebIDL interface's constructor and prototype object.
type Interface struct {
	Ctor, Proto *Object
}

// NewInterface makes an interface: its prototype inherits from parent's
// (Object.prototype's if parent is nil) and its constructor from
// parent's constructor. ctor is what new Name(...) does (This is the
// new object, NewTarget set); nil: it throws "Illegal constructor".
// Called without new, the constructor throws.
func (r *Runtime) NewInterface(name string, length int, parent *Interface, ctor Func) *Interface {
	if r.foreign() {
		return inRealm(r, func() *Interface { return r.NewInterface(name, length, parent, ctor) })
	}
	pp := r.rt.ObjectProto
	if parent != nil {
		pp = parent.Proto.raw()
	}
	proto := (*Object)(object.New(r.rt.Realm, pp))
	f := ctor
	if f == nil {
		f = func(c Call) Value { panic(r.TypeError("Illegal constructor")) }
	}
	c := r.NewConstructor(name, length, func(c Call) Value {
		if c.NewTarget == nil {
			panic(r.TypeError("Failed to construct '%s': Please use the 'new' operator, this DOM object constructor cannot be called as a function.", name))
		}
		return f(c)
	}, proto)
	if parent != nil {
		c.raw().SetProto(parent.Ctor.raw())
	}
	// (a WebIDL interface's prototype property isn't writable)
	c.raw().DefineOwnProperty(r.rt.Atoms.InternString("prototype"), object.Property{Value: proto.raw().Value()})
	r.tag(proto, name)
	return &Interface{Ctor: c, Proto: proto}
}

// tag sets o's Symbol.toStringTag.
func (r *Runtime) tag(o *Object, s string) {
	v, _ := r.rt.Global.Get(r.rt.Atoms.InternString("Symbol"))
	if so := object.Of(v); so != nil {
		if t, _ := so.Get(r.rt.Atoms.InternString("toStringTag")); atom.SymbolOf(t) != nil {
			o.raw().DefineOwnProperty(atom.SymbolOf(t).Atom(), object.Property{Value: atom.New(s).Value(), Flags: object.Configurable})
		}
	}
}

// New makes an object of the interface (as its constructor would, but
// without calling it), with v embedded.
func (i *Interface) New(v any) *Object {
	o := object.New(i.Proto.raw().Realm(), i.Proto.raw())
	if v != nil {
		o.Embed(v)
	}
	return (*Object)(o)
}

// ---- private keys

// PrivateKey is a key for values on objects that scripts can't see or
// reach (not by reflection, not through proxies): a class's private
// name, made by the host.
type PrivateKey struct{ sym *atom.Symbol }

// NewPrivateKey is a new private key.
func (r *Runtime) NewPrivateKey(name string) PrivateKey {
	return PrivateKey{r.rt.Atoms.NewSymbol(atom.New("#" + name))}
}

// GetPrivate is o's value for k (false: none).
func (o *Object) GetPrivate(k PrivateKey) (Value, bool) {
	if e := o.raw().Private(k.sym); e != nil {
		return Value(e.Value), true
	}
	return Undefined, false
}

// SetPrivate sets o's value for k.
func (o *Object) SetPrivate(k PrivateKey, v Value) {
	if e := o.raw().Private(k.sym); e != nil {
		e.Value = v.raw()
		return
	}
	o.raw().AddPrivate(object.PrivateElement{Name: k.sym, Kind: object.PrivateField, Value: v.raw()})
}

// ---- dynamic objects

// DynamicObject is the host's own string-keyed properties (a dataset, a
// Storage): each is writable, enumerable and configurable. Symbol keys
// are ordinary properties.
type DynamicObject interface {
	Get(key string) (Value, bool)
	Set(key string, v Value) bool
	Has(key string) bool
	Delete(key string) bool
	Keys() []string
}

// AttrObject is a DynamicObject whose properties are a platform
// object's attributes (a CSSStyleDeclaration's): some are read-only, and
// a page may define an accessor over one, which then is what's read.
type AttrObject interface {
	DynamicObject
	ReadOnly(key string) bool
}

// Dynamic is the DynamicObject o was made of, or nil.
func (o *Object) Dynamic() DynamicObject {
	d, _ := o.raw().Host().(DynamicObject)
	return d
}

// NewDynamicObject is an object whose string-keyed properties are d's,
// with prototype proto (Object.prototype if nil).
func (r *Runtime) NewDynamicObject(d DynamicObject, proto *Object) *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.NewDynamicObject(d, proto) })
	}
	if r.sh.dynamic == nil {
		r.sh.dynamic = r.dynamicClass()
	}
	p := (*object.Object)(proto)
	if p == nil {
		p = r.rt.ObjectProto
	}
	o := object.NewWithClass(r.rt.Realm, p, r.sh.dynamic)
	o.SetHost(d)
	return (*Object)(o)
}

// hostRecover, deferred in a class hook, turns the exception a
// DynamicObject's Set or Delete threw (a value's conversion, say) into
// the failed operation's: the hook can't throw itself.
func (r *Runtime) hostRecover(ok *bool) {
	if x := recover(); x != nil {
		r.rt.HostThrow(r.caught(x))
		*ok = false
	}
}

func (r *Runtime) dynamicClass() *object.Class {
	tab := r.rt.Atoms
	dyn := func(o *object.Object) DynamicObject { return o.Host().(DynamicObject) }
	return &object.Class{
		Name: "Object",
		GetOwnProperty: func(o *object.Object, k atom.Atom) (object.Property, bool) {
			if tab.IsSymbol(k) {
				return o.OrdinaryGetOwnProperty(k)
			}
			d, name := dyn(o), tab.Name(k).String()
			flags := object.Writable | object.Enumerable | object.Configurable
			if a, ok := d.(AttrObject); ok {
				if p, ok := o.OrdinaryGetOwnProperty(k); ok {
					return p, true // (an accessor defined over it)
				}
				if a.ReadOnly(name) {
					flags &^= object.Writable
				}
			}
			v, ok := d.Get(name)
			if !ok {
				return object.Property{}, false
			}
			return object.Property{Value: v.raw(), Flags: flags}, true
		},
		DefineOwnProperty: func(o *object.Object, k atom.Atom, p object.Property) (ok bool) {
			if tab.IsSymbol(k) {
				return o.OrdinaryDefineOwnProperty(k, p)
			}
			a, attrs := dyn(o).(AttrObject)
			if p.IsAccessor() {
				if !attrs || a.ReadOnly(tab.Name(k).String()) {
					return false
				}
				return o.OrdinaryDefineOwnProperty(k, p)
			}
			if attrs {
				if _, over := o.OrdinaryGetOwnProperty(k); over && !o.OrdinaryDelete(k) {
					return false
				}
			}
			defer r.hostRecover(&ok)
			return dyn(o).Set(tab.Name(k).String(), Value(p.Value))
		},
		Delete: func(o *object.Object, k atom.Atom) (ok bool) {
			if tab.IsSymbol(k) {
				return o.OrdinaryDelete(k)
			}
			if _, attrs := dyn(o).(AttrObject); attrs {
				if _, over := o.OrdinaryGetOwnProperty(k); over && !o.OrdinaryDelete(k) {
					return false
				}
			}
			defer r.hostRecover(&ok)
			return dyn(o).Delete(tab.Name(k).String())
		},
		OwnKeys: func(o *object.Object) []atom.Atom {
			var ks []atom.Atom
			for _, s := range dyn(o).Keys() {
				ks = append(ks, tab.InternString(s))
			}
			for _, k := range o.OrdinaryOwnKeys() {
				// (a string's is an accessor's, over one of those or its own)
				if tab.IsSymbol(k) || !slices.Contains(ks, k) {
					ks = append(ks, k)
				}
			}
			return ks
		},
	}
}

// ---- indexed objects

type indexed struct {
	items []value.Value // made so far (Hole: not yet)
	item  func(i int) Value
	// live collections: their length and items asked for each time
	length func() int
	// and named properties (an HTMLCollection's ids and names), if
	// it has them
	named func(name string) (Value, bool)
	names func() []string
	// set sets an index, there or not (nil: none can be)
	set func(i int, v Value)
	// over: the names hide what the prototypes have
	over bool
}

// len is how many items x has.
func (x *indexed) len() int {
	if x.length != nil {
		return x.length()
	}
	return len(x.items)
}

// get is item i (i < len()).
func (x *indexed) get(i int) value.Value {
	if x.length != nil {
		return x.item(i).raw()
	}
	if x.items[i] == value.Hole {
		x.items[i] = x.item(i).raw()
	}
	return x.items[i]
}

// NewLiveIndexed is an object of prototype proto embedding v, with
// length() read-only, enumerable, configurable indexed properties (a
// live NodeList, an HTMLCollection), asked for each time they're read.
func (r *Runtime) NewLiveIndexed(proto *Object, v any, length func() int, item func(i int) Value) *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.NewLiveIndexed(proto, v, length, item) })
	}
	if r.sh.indexed == nil {
		r.sh.indexed = r.indexedClass(false)
	}
	o := object.NewWithClass(r.rt.Realm, (*object.Object)(proto), r.sh.indexed)
	o.SetHost(&indexed{item: item, length: length})
	if v != nil {
		o.Embed(v)
	}
	return (*Object)(o)
}

// NewLiveCollection is NewLiveIndexed with named properties as well:
// named(name) is the one of that name, names() all of them in order.
// As WebIDL's legacy platform objects' are, they're read-only and not
// enumerable, and hidden by the prototype chain's properties of the
// same name and by the object's own.
func (r *Runtime) NewLiveCollection(proto *Object, v any, length func() int, item func(i int) Value,
	named func(name string) (Value, bool), names func() []string) *Object {
	return r.NewSettableCollection(proto, v, length, item, named, names, nil)
}

// NewSettableCollection is NewLiveCollection whose indexes set sets (an
// HTMLOptionsCollection), past its end too; nil: none can be.
func (r *Runtime) NewSettableCollection(proto *Object, v any, length func() int, item func(i int) Value,
	named func(name string) (Value, bool), names func() []string, set func(i int, v Value)) *Object {
	o := r.NewLiveIndexed(proto, v, length, item)
	x := o.raw().Host().(*indexed)
	x.named, x.names, x.set = named, names, set
	return o
}

// NewIndexed is an object of prototype proto with n read-only,
// enumerable, configurable indexed properties (a NodeList), item(i)
// called once, when the i'th is first needed.
func (r *Runtime) NewIndexed(proto *Object, n int, item func(i int) Value) *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.NewIndexed(proto, n, item) })
	}
	if r.sh.indexed == nil {
		r.sh.indexed = r.indexedClass(false)
	}
	items := make([]value.Value, n)
	for i := range items {
		items[i] = value.Hole
	}
	o := object.NewWithClass(r.rt.Realm, (*object.Object)(proto), r.sh.indexed)
	o.SetHost(&indexed{items: items, item: item})
	return (*Object)(o)
}

// Indexed is what an element with indexed properties has besides its
// interface's members (a <form>'s controls, a <select>'s options).
type Indexed struct {
	Length func() int
	Item   func(i int) Value
	Set    func(i int, v Value) // nil: they're read-only
	// Named and Names are as NewLiveCollection's; Override says the named
	// ones hide the prototypes' members (LegacyOverrideBuiltIns).
	Named    func(name string) (Value, bool)
	Names    func() []string
	Override bool
}

// NewIndexedHost is an object of prototype proto with x's properties, and
// otherwise as any other.
func (r *Runtime) NewIndexedHost(proto *Object, x Indexed) *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.NewIndexedHost(proto, x) })
	}
	c := &r.sh.indexed
	if x.Override {
		c = &r.sh.overriding
	}
	if *c == nil {
		*c = r.indexedClass(x.Override)
	}
	o := object.NewWithClass(r.rt.Realm, (*object.Object)(proto), *c)
	o.SetHost(&indexed{length: x.Length, item: x.Item, set: x.Set, named: x.Named, names: x.Names, over: x.Override})
	return (*Object)(o)
}

func (r *Runtime) indexedClass(over bool) *object.Class {
	tab := r.rt.Atoms
	idx := func(o *object.Object, k atom.Atom) (*indexed, int, bool) {
		x := o.Host().(*indexed)
		i, ok := tab.ArrayIndex(k)
		if !ok || int(i) >= x.len() {
			return x, 0, false
		}
		return x, int(i), true
	}
	// named is k's named property, when it's visible (WebIDL's "named
	// property visibility": not an index, not an own property, not on
	// the prototype chain).
	named := func(o *object.Object, x *indexed, k atom.Atom) (value.Value, bool) {
		if x.named == nil || tab.IsSymbol(k) {
			return value.Undefined, false
		}
		if _, ok := tab.ArrayIndex(k); ok {
			return value.Undefined, false
		}
		if _, ok := o.OrdinaryGetOwnProperty(k); ok {
			return value.Undefined, false
		}
		if p := o.Proto(); p != nil && !x.over {
			if _, ok := p.Get(k); ok {
				return value.Undefined, false
			}
		}
		v, ok := x.named(tab.Name(k).String())
		return v.raw(), ok
	}
	return &object.Class{
		Name: "Object",
		Last: !over,
		GetIndex: func(o *object.Object, i uint32) (value.Value, bool) {
			if x := o.Host().(*indexed); int(i) < x.len() {
				return x.get(int(i)), true
			}
			return value.Undefined, false
		},
		GetOwnProperty: func(o *object.Object, k atom.Atom) (object.Property, bool) {
			x, i, ok := idx(o, k)
			if !ok {
				if v, ok := named(o, x, k); ok {
					return object.Property{Value: v, Flags: object.Configurable}, true
				}
				return o.OrdinaryGetOwnProperty(k)
			}
			f := object.Enumerable | object.Configurable
			if x.set != nil {
				f |= object.Writable
			}
			return object.Property{Value: x.get(i), Flags: f}, true
		},
		DefineOwnProperty: func(o *object.Object, k atom.Atom, p object.Property) (ok bool) {
			// (no indexed setter: no index can be defined, in range or not)
			if i, is := tab.ArrayIndex(k); is {
				x := o.Host().(*indexed)
				if x.set == nil || p.IsAccessor() {
					return false
				}
				defer r.hostRecover(&ok)
				x.set(int(i), Value(p.Value))
				return true
			}
			if _, ok := named(o, o.Host().(*indexed), k); ok {
				return false // (no named setter)
			}
			return o.OrdinaryDefineOwnProperty(k, p)
		},
		Delete: func(o *object.Object, k atom.Atom) bool {
			if x, _, ok := idx(o, k); ok {
				return false
			} else if _, ok := named(o, x, k); ok {
				return false // (no named deleter)
			}
			return o.OrdinaryDelete(k)
		},
		OwnKeys: func(o *object.Object) []atom.Atom {
			x := o.Host().(*indexed)
			n := x.len()
			ks := make([]atom.Atom, 0, n)
			for i := range n {
				ks = append(ks, tab.IndexAtom(uint32(i)))
			}
			if x.names != nil {
				for _, s := range x.names() {
					k := tab.InternString(s)
					if _, ok := named(o, x, k); ok {
						ks = append(ks, k)
					}
				}
			}
			return append(ks, o.OrdinaryOwnKeys()...)
		},
	}
}

// ---- promises

// NewPromise is a pending promise and the functions that settle it.
func (r *Runtime) NewPromise() (p *Object, resolve, reject func(Value)) {
	defer r.enter()()
	o, res, rej := r.rt.NewPromise()
	return (*Object)(o), func(v Value) { res(v.raw()) }, func(v Value) { rej(v.raw()) }
}

// PromiseState is a promise's state: "pending", "fulfilled" or
// "rejected" ("" if p isn't a promise), and its result.
func (r *Runtime) PromiseState(p *Object) (string, Value) {
	if r.foreign() {
		return inRealm2(r, func() (string, Value) { return r.PromiseState(p) })
	}
	s, v := r.rt.PromiseState(p.raw().Value())
	return s, Value(v)
}

// ---- array buffers

// TypedArrayKind is a typed array's element type (or DataView).
type TypedArrayKind = interp.TypedArrayKind

const (
	Int8Array         = interp.Int8Array
	Uint8Array        = interp.Uint8Array
	Uint8ClampedArray = interp.Uint8ClampedArray
	Int16Array        = interp.Int16Array
	Uint16Array       = interp.Uint16Array
	Int32Array        = interp.Int32Array
	Uint32Array       = interp.Uint32Array
	Float16Array      = interp.Float16Array
	Float32Array      = interp.Float32Array
	Float64Array      = interp.Float64Array
	BigInt64Array     = interp.BigInt64Array
	BigUint64Array    = interp.BigUint64Array
	DataView          = interp.DataView
)

// NewArrayBuffer is an ArrayBuffer holding data (not copied: scripts
// see and change it).
func (r *Runtime) NewArrayBuffer(data []byte) *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.NewArrayBuffer(data) })
	}
	return (*Object)(r.rt.NewArrayBuffer(data))
}

// NewTypedArray is a typed array of kind over a new buffer holding data.
func (r *Runtime) NewTypedArray(kind TypedArrayKind, data []byte) *Object {
	if r.foreign() {
		return inRealm(r, func() *Object { return r.NewTypedArray(kind, data) })
	}
	return (*Object)(r.rt.NewTypedArray(kind, data))
}

// ArrayBufferData is o's bytes if it's an ArrayBuffer (nil if detached).
func (o *Object) ArrayBufferData() ([]byte, bool) {
	return o.Runtime().rt.ArrayBufferData(o.raw().Value())
}

// ViewData is the bytes o sees if it's a typed array or DataView, and
// its kind.
func (o *Object) ViewData() ([]byte, TypedArrayKind, bool) {
	return o.Runtime().rt.ViewData(o.raw().Value())
}

// BufferSource is the bytes of an ArrayBuffer or a view of one (WebIDL's
// BufferSource).
func (o *Object) BufferSource() ([]byte, bool) {
	if b, ok := o.ArrayBufferData(); ok {
		return b, true
	}
	b, _, ok := o.ViewData()
	return b, ok
}

// ---- iterables (WebIDL's iterable declarations)

// ValueIterable makes proto's objects value iterables (iterable<V>, with
// an indexed getter and a length): their @@iterator, entries, keys,
// values and forEach are Array.prototype's.
func (r *Runtime) ValueIterable(proto *Object) {
	if r.foreign() {
		inRealm(r, func() struct{} { r.ValueIterable(proto); return struct{}{} })
		return
	}
	ap := (*Object)(r.rt.ArrayProto)
	for _, n := range []string{"entries", "keys", "values", "forEach"} {
		proto.Define(n, ap.Get(n), Method)
	}
	it := r.symbol("iterator")
	proto.raw().DefineOwnProperty(it, object.Property{Value: ap.Get("values").raw(), Flags: object.Writable | object.Configurable})
}

// WellKnownSymbol is the well-known symbol Symbol[name] ("iterator",
// "toStringTag"...).
func (r *Runtime) WellKnownSymbol(name string) *Symbol {
	return (*Symbol)(r.rt.Atoms.Symbol(r.symbol(name)))
}

// symbol is the well-known symbol Symbol[name]'s key.
func (r *Runtime) symbol(name string) atom.Atom {
	v, _ := r.rt.Global.Get(r.rt.Atoms.InternString("Symbol"))
	if so := object.Of(v); so != nil {
		if s, _ := so.Get(r.rt.Atoms.InternString(name)); atom.SymbolOf(s) != nil {
			return atom.SymbolOf(s).Atom()
		}
	}
	panic("js: no Symbol." + name)
}

// PairIterable makes proto's objects pair iterables (iterable<K, V>)
// named name: entries, keys, values, forEach and @@iterator iterate the
// pairs pairs gives for an object (asked again at each step, so the
// iteration sees changes, as the spec's does).
func (r *Runtime) PairIterable(proto *Object, name string, pairs func(this Value) []Entry[Value]) {
	if r.foreign() {
		inRealm(r, func() struct{} { r.PairIterable(proto, name, pairs); return struct{}{} })
		return
	}
	ip := r.NewObjectWithProto((*Object)(r.rt.IteratorProto))
	r.tag(ip, name+" Iterator")
	type iter struct {
		this Value
		kind int // 0 entries, 1 keys, 2 values
		i    int
	}
	key := r.NewPrivateKey("iteration")
	ip.SetMethod("next", 0, func(c Call) Value {
		o := c.This.Object()
		var it *iter
		if o != nil {
			if v, ok := o.GetPrivate(key); ok {
				it, _ = v.Object().Embedded().(*iter)
			}
		}
		if it == nil {
			panic(r.TypeError("next method called on an incompatible receiver"))
		}
		res := r.NewObject()
		ps := pairs(it.this)
		if it.i >= len(ps) {
			it.i = len(ps)
			res.Define("value", Undefined, Default)
			res.Define("done", True, Default)
			return res.Value()
		}
		p := ps[it.i]
		it.i++
		var v Value
		switch it.kind {
		case 0:
			v = r.NewArray(Str(p.Key), p.Value).Value()
		case 1:
			v = Str(p.Key)
		default:
			v = p.Value
		}
		res.Define("value", v, Default)
		res.Define("done", False, Default)
		return res.Value()
	})
	mk := func(kind int) Func {
		return func(c Call) Value {
			pairs(c.This) // (its brand check)
			o := r.NewObjectWithProto(ip)
			box := r.NewObject()
			box.Embed(&iter{this: c.This, kind: kind})
			o.SetPrivate(key, box.Value())
			return o.Value()
		}
	}
	entries := proto.SetMethod("entries", 0, mk(0))
	proto.SetMethod("keys", 0, mk(1))
	proto.SetMethod("values", 0, mk(2))
	proto.raw().DefineOwnProperty(r.symbol("iterator"), object.Property{Value: entries.raw().Value(), Flags: object.Writable | object.Configurable})
	proto.SetMethod("forEach", 1, func(c Call) Value {
		f := c.Arg(0)
		if !f.IsFunction() {
			panic(r.TypeError("The callback provided as parameter 1 is not a function."))
		}
		for i := 0; ; i++ {
			ps := pairs(c.This)
			if i >= len(ps) {
				break
			}
			if _, err := r.rt.Call(f.raw(), c.Arg(1).raw(), raws([]Value{ps[i].Value, Str(ps[i].Key), c.This})); err != nil {
				panic(r.exceptionOf(err))
			}
		}
		return Undefined
	})
}
