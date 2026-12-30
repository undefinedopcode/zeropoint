package interp

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// ---- Proxy
//
// A proxy is an object with class hooks marked IsProxy, its host a
// *proxyData; a callable target's proxy is a Function whose native call
// and construct run the apply and construct traps. A Get or Set that
// reaches a proxy (on it or along a prototype chain) hands back a proxy
// marker that callGetter and setFailed turn into the get and set traps,
// so the interpreter's property paths need nothing else. The other
// internal methods are the runtime's getOwnProperty, defineOwn,
// hasProperty, deleteProperty, ownKeys, getPrototypeOf, setPrototypeOf,
// isExtensible and preventExtensions, which the built-ins use. (Code
// that calls the object package directly sees a proxy as its target:
// the class hooks forward without traps.)

type proxyData struct {
	target, handler *object.Object // nil once revoked
}

func proxyOf(o *object.Object) *proxyData {
	if o != nil && o.IsProxy() {
		return o.Host().(*proxyData)
	}
	return nil
}

var proxyClass = &object.Class{
	Name: "Proxy",
	GetOwnProperty: func(o *object.Object, key atom.Atom) (object.Property, bool) {
		if t := proxyOf(o).target; t != nil {
			return t.GetOwnProperty(key)
		}
		return object.Property{}, false
	},
	DefineOwnProperty: func(o *object.Object, key atom.Atom, p object.Property) bool {
		if t := proxyOf(o).target; t != nil {
			return t.DefineOwnProperty(key, p)
		}
		return false
	},
	Delete: func(o *object.Object, key atom.Atom) bool {
		if t := proxyOf(o).target; t != nil {
			return t.Delete(key)
		}
		return false
	},
	OwnKeys: func(o *object.Object) []atom.Atom {
		if t := proxyOf(o).target; t != nil {
			return t.OwnKeys()
		}
		return nil
	},
}

// proxyCreate is ProxyCreate(target, handler).
func (rt *Runtime) proxyCreate(target, handler value.Value) (*object.Object, *Throw) {
	t, h := object.Of(target), object.Of(handler)
	if t == nil || h == nil {
		return nil, rt.typeError("Cannot create proxy with a non-object as target or handler")
	}
	d := &proxyData{target: t, handler: h}
	var o *object.Object
	if tf := fnOf(t); tf != nil {
		f := &Function{alt: &fnAlt{realm: anyRealm, hidden: true, native: func(rt *Runtime, this value.Value, args []value.Value) (value.Value, *Throw) {
			return rt.proxyCall(d, this, args)
		}}}
		if tf.IsConstructor() {
			f.alt.ctor = func(rt *Runtime, args []value.Value, nt *object.Object) (value.Value, *Throw) {
				return rt.proxyConstruct(d, args, nt)
			}
		}
		f.Init(rt.Realm, nil)
		f.SetCallable()
		o = &f.Object
	} else {
		o = object.New(rt.Realm, nil)
	}
	o.SetClass(proxyClass)
	o.SetHost(d)
	o.SetProxy()
	return o, nil
}

// trap is the handler's trap name (undefined: none), and the target.
//
// It counts the operation as a native call's depth, until untrap (which
// each caller defers): a proxy forwarding to its target (or whose
// prototype chain leads back to it) is a recursion in Go, which must
// end as a JS one would, in a RangeError, not the Go stack's overflow.
func (rt *Runtime) trap(d *proxyData, name string) (value.Value, *object.Object, *Throw) {
	if rt.nativeDepth++; rt.nativeDepth > maxFrames {
		rt.nativeDepth--
		return value.Undefined, nil, rt.stackOverflow()
	}
	m, t, th := rt.trap1(d, name)
	if th != nil {
		rt.nativeDepth--
	}
	return m, t, th
}

// untrap ends what trap counted (if it didn't throw).
func (rt *Runtime) untrap(th *Throw) {
	if th == nil {
		rt.nativeDepth--
	}
}

func (rt *Runtime) trap1(d *proxyData, name string) (value.Value, *object.Object, *Throw) {
	if d.handler == nil {
		return value.Undefined, nil, rt.typeError("Cannot perform '%s' on a proxy that has been revoked", name)
	}
	h, t := d.handler, d.target
	m, th := rt.getProp(h.Value(), h, rt.key(name))
	if th != nil {
		return value.Undefined, nil, th
	}
	if m.IsNullish() {
		return value.Undefined, t, nil
	}
	if fnOfValue(m) == nil {
		return value.Undefined, nil, rt.typeError("%s is not a function (the proxy's '%s' trap)", rt.describe(m), name)
	}
	return m, t, nil
}

func (rt *Runtime) callTrap(d *proxyData, m value.Value, args ...value.Value) (value.Value, *Throw) {
	return rt.Call(m, d.handler.Value(), args)
}

func (rt *Runtime) proxyCall(d *proxyData, this value.Value, args []value.Value) (value.Value, *Throw) {
	m, t, th := rt.trap(d, "apply")
	defer rt.untrap(th)
	if th != nil {
		return value.Undefined, th
	}
	if m.IsUndefined() {
		return rt.Call(t.Value(), this, args)
	}
	return rt.callTrap(d, m, t.Value(), this, rt.NewArray(append([]value.Value(nil), args...)).Value())
}

func (rt *Runtime) proxyConstruct(d *proxyData, args []value.Value, nt *object.Object) (value.Value, *Throw) {
	m, t, th := rt.trap(d, "construct")
	defer rt.untrap(th)
	if th != nil {
		return value.Undefined, th
	}
	if m.IsUndefined() {
		return rt.Construct(t.Value(), args, nt)
	}
	r, th := rt.callTrap(d, m, t.Value(), rt.NewArray(append([]value.Value(nil), args...)).Value(), nt.Value())
	if th == nil && !isObject(r) {
		th = rt.typeError("proxy [[Construct]] must return an object")
	}
	return r, th
}

func (rt *Runtime) proxyGet(p *object.Object, key atom.Atom, receiver value.Value) (value.Value, *Throw) {
	d := proxyOf(p)
	m, t, th := rt.trap(d, "get")
	defer rt.untrap(th)
	if th != nil {
		return value.Undefined, th
	}
	if m.IsUndefined() {
		return rt.getProp(receiver, t, key)
	}
	v, th := rt.callTrap(d, m, t.Value(), rt.keyValue(key), receiver)
	if th != nil {
		return value.Undefined, th
	}
	td, ok, th := rt.getOwnPropertyR(t, key)
	if th != nil {
		return value.Undefined, th
	}
	if ok && td.Flags&object.Configurable == 0 {
		if !td.IsAccessor() && td.Flags&object.Writable == 0 && !atom.SameValue(v, td.Value) {
			return value.Undefined, rt.typeError("'get' on proxy: property '%s' is a read-only and non-configurable data property on the proxy target but the proxy did not return its actual value", rt.Atoms.Name(key))
		}
		if td.IsAccessor() && td.Getter.IsUndefined() && !v.IsUndefined() {
			return value.Undefined, rt.typeError("'get' on proxy: property '%s' is a non-configurable accessor property on the proxy target and does not have a getter function, but the trap did not return 'undefined'", rt.Atoms.Name(key))
		}
	}
	return v, nil
}

func (rt *Runtime) proxySet(p *object.Object, key atom.Atom, v, receiver value.Value) (bool, *Throw) {
	d := proxyOf(p)
	m, t, th := rt.trap(d, "set")
	defer rt.untrap(th)
	if th != nil {
		return false, th
	}
	if m.IsUndefined() {
		return rt.setProp(t, key, v, receiver)
	}
	r, th := rt.callTrap(d, m, t.Value(), rt.keyValue(key), v, receiver)
	if th != nil || !truthy(r) {
		return false, th
	}
	td, ok, th := rt.getOwnPropertyR(t, key)
	if th != nil {
		return false, th
	}
	if ok && td.Flags&object.Configurable == 0 {
		if !td.IsAccessor() && td.Flags&object.Writable == 0 && !atom.SameValue(v, td.Value) {
			return false, rt.typeError("'set' on proxy: trap returned truish for property '%s' which exists in the proxy target as a non-configurable and non-writable data property with a different value", rt.Atoms.Name(key))
		}
		if td.IsAccessor() && td.Setter.IsUndefined() {
			return false, rt.typeError("'set' on proxy: trap returned truish for property '%s' which exists in the proxy target as a non-configurable and non-writable accessor property without a setter", rt.Atoms.Name(key))
		}
	}
	return true, nil
}

// ---- the internal methods, for proxies and ordinary objects

// setProp is o.[[Set]](key, v, receiver).
func (rt *Runtime) setProp(o *object.Object, key atom.Atom, v, receiver value.Value) (bool, *Throw) {
	if o.IsProxy() {
		return rt.proxySet(o, key, v, receiver)
	}
	ok, th := rt.ordinarySet(o, key, v, receiver)
	if th == nil && !ok {
		th = rt.takeHostThrow() // (a host object's, if it threw)
	}
	return ok, th
}

// getPrototypeOf is o.[[GetPrototypeOf]]().
func (rt *Runtime) getPrototypeOf(o *object.Object) (*object.Object, *Throw) {
	if !o.IsProxy() {
		return o.Proto(), nil
	}
	return rt.proxyGetPrototypeOf(o)
}

func (rt *Runtime) proxyGetPrototypeOf(o *object.Object) (*object.Object, *Throw) {
	d := proxyOf(o)
	m, t, th := rt.trap(d, "getPrototypeOf")
	defer rt.untrap(th)
	if th != nil {
		return nil, th
	}
	if m.IsUndefined() {
		return rt.getPrototypeOfR(t)
	}
	r, th := rt.callTrap(d, m, t.Value())
	if th != nil {
		return nil, th
	}
	p := object.Of(r)
	if p == nil && !r.IsNull() {
		return nil, rt.typeError("'getPrototypeOf' on proxy: trap returned neither object nor null")
	}
	ext, th := rt.isExtensibleR(t)
	if th != nil || ext {
		return p, th
	}
	tp, th := rt.getPrototypeOfR(t)
	if th != nil {
		return nil, th
	}
	if tp != p {
		return nil, rt.typeError("'getPrototypeOf' on proxy: proxy target is non-extensible but the trap did not return its actual prototype")
	}
	return p, nil
}

// setPrototypeOf is o.[[SetPrototypeOf]](p).
func (rt *Runtime) setPrototypeOf(o, p *object.Object) (bool, *Throw) {
	d := proxyOf(o)
	if d == nil {
		return rt.setProto(o, p), nil
	}
	if o.ProtoFixed() {
		return d.target.Proto() == p, nil
	}
	m, t, th := rt.trap(d, "setPrototypeOf")
	defer rt.untrap(th)
	if th != nil {
		return false, th
	}
	if m.IsUndefined() {
		return rt.setPrototypeOf(t, p)
	}
	pv := value.Null
	if p != nil {
		pv = p.Value()
	}
	r, th := rt.callTrap(d, m, t.Value(), pv)
	if th != nil || !truthy(r) {
		return false, th
	}
	ext, th := rt.isExtensibleR(t)
	if th != nil || ext {
		return true, th
	}
	tp, th := rt.getPrototypeOfR(t)
	if th != nil {
		return false, th
	}
	if tp != p {
		return false, rt.typeError("'setPrototypeOf' on proxy: trap returned truish for setting a new prototype on the non-extensible proxy target")
	}
	return true, nil
}

// isExtensible is IsExtensible(o).
func (rt *Runtime) isExtensible(o *object.Object) (bool, *Throw) {
	if !o.IsProxy() {
		return o.Extensible(), nil
	}
	return rt.proxyIsExtensible(o)
}

func (rt *Runtime) proxyIsExtensible(o *object.Object) (bool, *Throw) {
	d := proxyOf(o)
	m, t, th := rt.trap(d, "isExtensible")
	defer rt.untrap(th)
	if th != nil {
		return false, th
	}
	if m.IsUndefined() {
		return rt.isExtensibleR(t)
	}
	r, th := rt.callTrap(d, m, t.Value())
	if th != nil {
		return false, th
	}
	te, th := rt.isExtensibleR(t)
	if th != nil {
		return false, th
	}
	if truthy(r) != te {
		return false, rt.typeError("'isExtensible' on proxy: trap result does not reflect extensibility of proxy target (which is '%v')", te)
	}
	return te, nil
}

// preventExtensions is o.[[PreventExtensions]]().
func (rt *Runtime) preventExtensions(o *object.Object) (bool, *Throw) {
	d := proxyOf(o)
	if d == nil {
		if t := rt.taOf(o.Value()); t != nil && (t.fixed < 0 || t.buf.max >= 0) {
			return false, nil // (its length can change)
		}
		o.PreventExtensions()
		return true, nil
	}
	m, t, th := rt.trap(d, "preventExtensions")
	defer rt.untrap(th)
	if th != nil {
		return false, th
	}
	if m.IsUndefined() {
		return rt.preventExtensions(t)
	}
	r, th := rt.callTrap(d, m, t.Value())
	if th != nil || !truthy(r) {
		return false, th
	}
	ext, th := rt.isExtensibleR(t)
	if th != nil {
		return false, th
	}
	if ext {
		return false, rt.typeError("'preventExtensions' on proxy: trap returned truish but the proxy target is extensible")
	}
	return true, nil
}

// getOwnProperty is o.[[GetOwnProperty]](key).
func (rt *Runtime) getOwnProperty(o *object.Object, key atom.Atom) (object.Property, bool, *Throw) {
	if !o.IsProxy() {
		p, ok := o.GetOwnProperty(key)
		return p, ok, nil
	}
	return rt.proxyGetOwnProperty(o, key)
}

func (rt *Runtime) proxyGetOwnProperty(o *object.Object, key atom.Atom) (object.Property, bool, *Throw) {
	d := proxyOf(o)
	m, t, th := rt.trap(d, "getOwnPropertyDescriptor")
	defer rt.untrap(th)
	if th != nil {
		return object.Property{}, false, th
	}
	if m.IsUndefined() {
		return rt.getOwnPropertyR(t, key)
	}
	r, th := rt.callTrap(d, m, t.Value(), rt.keyValue(key))
	if th != nil {
		return object.Property{}, false, th
	}
	if !isObject(r) && !r.IsUndefined() {
		return object.Property{}, false, rt.typeError("'getOwnPropertyDescriptor' on proxy: trap returned neither object nor undefined for property '%s'", rt.Atoms.Name(key))
	}
	td, tok, th := rt.getOwnPropertyR(t, key)
	if th != nil {
		return object.Property{}, false, th
	}
	if r.IsUndefined() {
		if !tok {
			return object.Property{}, false, nil
		}
		if td.Flags&object.Configurable == 0 {
			return object.Property{}, false, rt.typeError("'getOwnPropertyDescriptor' on proxy: trap returned undefined for property '%s' which is non-configurable in the proxy target", rt.Atoms.Name(key))
		}
		ext, th := rt.isExtensibleR(t)
		if th != nil {
			return object.Property{}, false, th
		}
		if !ext {
			return object.Property{}, false, rt.typeError("'getOwnPropertyDescriptor' on proxy: trap returned undefined for property '%s' which exists in the non-extensible proxy target", rt.Atoms.Name(key))
		}
		return object.Property{}, false, nil
	}
	ext, th := rt.isExtensibleR(t)
	if th != nil {
		return object.Property{}, false, th
	}
	rd, th := rt.toPropertyDescriptor(r)
	if th != nil {
		return object.Property{}, false, th
	}
	// (CompletePropertyDescriptor: what's missing is undefined or false)
	if !compatibleDescriptor(ext, rd, td, tok) {
		return object.Property{}, false, rt.typeError("'getOwnPropertyDescriptor' on proxy: trap returned descriptor for property '%s' that is incompatible with the existing property in the proxy target", rt.Atoms.Name(key))
	}
	if rd.Flags&object.Configurable == 0 {
		if !tok || td.Flags&object.Configurable != 0 {
			return object.Property{}, false, rt.typeError("'getOwnPropertyDescriptor' on proxy: trap reported non-configurability for property '%s' which is either non-existent or configurable in the proxy target", rt.Atoms.Name(key))
		}
		if rd.has&hasWritable != 0 && rd.Flags&object.Writable == 0 && td.Flags&object.Writable != 0 {
			return object.Property{}, false, rt.typeError("'getOwnPropertyDescriptor' on proxy: trap reported non-configurable and writable for property '%s' which is non-configurable, non-writable in the proxy target", rt.Atoms.Name(key))
		}
	}
	return rd.Property, true, nil
}

// compatibleDescriptor is IsCompatiblePropertyDescriptor(ext, d, cur).
func compatibleDescriptor(ext bool, d descriptor, cur object.Property, exists bool) bool {
	if !exists {
		return ext
	}
	if d.has == 0 || cur.Flags&object.Configurable != 0 {
		return true
	}
	if d.has&hasConfigurable != 0 && d.Flags&object.Configurable != 0 {
		return false
	}
	if d.has&hasEnumerable != 0 && d.Flags&object.Enumerable != cur.Flags&object.Enumerable {
		return false
	}
	isAcc, isData := d.has&(hasGet|hasSet) != 0, d.has&(hasValue|hasWritable) != 0
	if !isAcc && !isData {
		return true
	}
	if isAcc != cur.IsAccessor() {
		return false
	}
	if cur.IsAccessor() {
		return !(d.has&hasGet != 0 && !atom.SameValue(d.Getter, cur.Getter) || d.has&hasSet != 0 && !atom.SameValue(d.Setter, cur.Setter))
	}
	if cur.Flags&object.Writable == 0 {
		if d.has&hasWritable != 0 && d.Flags&object.Writable != 0 {
			return false
		}
		if d.has&hasValue != 0 && !atom.SameValue(d.Value, cur.Value) {
			return false
		}
	}
	return true
}

// descriptorObject is FromPropertyDescriptor for a descriptor with only
// some fields.
func (rt *Runtime) descriptorObject(d descriptor) *object.Object {
	o := rt.NewObject()
	set := func(name string, v value.Value) {
		o.DefineOwnProperty(rt.key(name), object.Property{Value: v, Flags: object.Default})
	}
	if d.has&hasValue != 0 {
		set("value", d.Value)
	}
	if d.has&hasWritable != 0 {
		set("writable", value.Bool(d.Flags&object.Writable != 0))
	}
	if d.has&hasGet != 0 {
		set("get", d.Getter)
	}
	if d.has&hasSet != 0 {
		set("set", d.Setter)
	}
	if d.has&hasEnumerable != 0 {
		set("enumerable", value.Bool(d.Flags&object.Enumerable != 0))
	}
	if d.has&hasConfigurable != 0 {
		set("configurable", value.Bool(d.Flags&object.Configurable != 0))
	}
	return o
}

// proxyDefine is a proxy's [[DefineOwnProperty]].
func (rt *Runtime) proxyDefine(d *proxyData, key atom.Atom, desc descriptor) (bool, *Throw) {
	m, t, th := rt.trap(d, "defineProperty")
	defer rt.untrap(th)
	if th != nil {
		return false, th
	}
	if m.IsUndefined() {
		return rt.defineOwn(t, key, desc)
	}
	r, th := rt.callTrap(d, m, t.Value(), rt.keyValue(key), rt.descriptorObject(desc).Value())
	if th != nil || !truthy(r) {
		return false, th
	}
	td, tok, th := rt.getOwnPropertyR(t, key)
	if th != nil {
		return false, th
	}
	ext, th := rt.isExtensibleR(t)
	if th != nil {
		return false, th
	}
	configFalse := desc.has&hasConfigurable != 0 && desc.Flags&object.Configurable == 0
	name := rt.Atoms.Name(key)
	if !tok {
		if !ext {
			return false, rt.typeError("'defineProperty' on proxy: trap returned truish for adding property '%s'  to the non-extensible proxy target", name)
		}
		if configFalse {
			return false, rt.typeError("'defineProperty' on proxy: trap returned truish for defining non-configurable property '%s' which is either non-existent or configurable in the proxy target", name)
		}
		return true, nil
	}
	if !compatibleDescriptor(ext, desc, td, true) {
		return false, rt.typeError("'defineProperty' on proxy: trap returned truish for adding property '%s'  that is incompatible with the existing property in the proxy target", name)
	}
	if configFalse && td.Flags&object.Configurable != 0 {
		return false, rt.typeError("'defineProperty' on proxy: trap returned truish for defining non-configurable property '%s' which is either non-existent or configurable in the proxy target", name)
	}
	if !td.IsAccessor() && td.Flags&(object.Configurable|object.Writable) == object.Writable && desc.has&hasWritable != 0 && desc.Flags&object.Writable == 0 {
		return false, rt.typeError("'defineProperty' on proxy: trap returned truish for defining non-configurable property '%s' which cannot be non-writable, unless there exists a corresponding non-configurable, non-writable own property of the target object.", name)
	}
	return true, nil
}

// hasProperty is o.[[HasProperty]](key).
func (rt *Runtime) hasProperty(o *object.Object, key atom.Atom) (bool, *Throw) {
	for p := o; p != nil; p = p.Proto() {
		d := proxyOf(p)
		if d == nil {
			if _, ok := p.GetOwnProperty(key); ok {
				return true, nil
			}
			if c := p.Class(); c != nil && c.OwnsKey != nil && c.OwnsKey(p, key) {
				return false, nil
			}
			continue
		}
		m, t, th := rt.trap(d, "has")
		defer rt.untrap(th)
		if th != nil {
			return false, th
		}
		if m.IsUndefined() {
			return rt.hasProperty(t, key)
		}
		r, th := rt.callTrap(d, m, t.Value(), rt.keyValue(key))
		if th != nil {
			return false, th
		}
		if truthy(r) {
			return true, nil
		}
		td, ok, th := rt.getOwnPropertyR(t, key)
		if th != nil || !ok {
			return false, th
		}
		if td.Flags&object.Configurable == 0 {
			return false, rt.typeError("'has' on proxy: trap returned falsish for property '%s' which exists in the proxy target as non-configurable", rt.Atoms.Name(key))
		}
		ext, th := rt.isExtensibleR(t)
		if th != nil {
			return false, th
		}
		if !ext {
			return false, rt.typeError("'has' on proxy: trap returned falsish for property '%s' but the proxy target is not extensible", rt.Atoms.Name(key))
		}
		return false, nil
	}
	return false, nil
}

// deleteProperty is o.[[Delete]](key).
func (rt *Runtime) deleteProperty(o *object.Object, key atom.Atom) (bool, *Throw) {
	d := proxyOf(o)
	if d == nil {
		if o.Delete(key) {
			return true, nil
		}
		return false, rt.takeHostThrow() // (a host object's, if it threw)
	}
	m, t, th := rt.trap(d, "deleteProperty")
	defer rt.untrap(th)
	if th != nil {
		return false, th
	}
	if m.IsUndefined() {
		return rt.deleteProperty(t, key)
	}
	r, th := rt.callTrap(d, m, t.Value(), rt.keyValue(key))
	if th != nil || !truthy(r) {
		return false, th
	}
	td, ok, th := rt.getOwnPropertyR(t, key)
	if th != nil || !ok {
		return true, th
	}
	if td.Flags&object.Configurable == 0 {
		return false, rt.typeError("'deleteProperty' on proxy: trap returned truish for property '%s' which is non-configurable in the proxy target", rt.Atoms.Name(key))
	}
	ext, th := rt.isExtensibleR(t)
	if th != nil {
		return false, th
	}
	if !ext {
		return false, rt.typeError("'deleteProperty' on proxy: trap returned truish for property '%s' but the proxy target is non-extensible", rt.Atoms.Name(key))
	}
	return true, nil
}

// ownKeys is o.[[OwnPropertyKeys]]().
func (rt *Runtime) ownKeys(o *object.Object) ([]atom.Atom, *Throw) {
	if !o.IsProxy() {
		return o.OwnKeys(), nil
	}
	return rt.proxyOwnKeys(o)
}

func (rt *Runtime) proxyOwnKeys(o *object.Object) ([]atom.Atom, *Throw) {
	d := proxyOf(o)
	m, t, th := rt.trap(d, "ownKeys")
	defer rt.untrap(th)
	if th != nil {
		return nil, th
	}
	if m.IsUndefined() {
		return rt.ownKeysR(t)
	}
	r, th := rt.callTrap(d, m, t.Value())
	if th != nil {
		return nil, th
	}
	if !isObject(r) {
		return nil, rt.typeError("CreateListFromArrayLike called on non-object")
	}
	list, th := rt.listFromArrayLike(r)
	if th != nil {
		return nil, th
	}
	keys := make([]atom.Atom, 0, len(list))
	seen := make(map[atom.Atom]bool, len(list))
	for _, v := range list {
		if atom.StringOf(v) == nil && atom.SymbolOf(v) == nil {
			return nil, rt.typeError("%s is not a valid property name", rt.describe(v))
		}
		k, th := rt.ToPropertyKey(v)
		if th != nil {
			return nil, th
		}
		if seen[k] {
			return nil, rt.typeError("'ownKeys' on proxy: trap returned duplicate entries")
		}
		seen[k] = true
		keys = append(keys, k)
	}
	ext, th := rt.isExtensibleR(t)
	if th != nil {
		return nil, th
	}
	tkeys, th := rt.ownKeysR(t)
	if th != nil {
		return nil, th
	}
	var config, nonconfig []atom.Atom
	for _, k := range tkeys {
		p, ok, th := rt.getOwnPropertyR(t, k)
		if th != nil {
			return nil, th
		}
		if ok && p.Flags&object.Configurable == 0 {
			nonconfig = append(nonconfig, k)
		} else {
			config = append(config, k)
		}
	}
	if ext && len(nonconfig) == 0 {
		return keys, nil
	}
	for _, k := range nonconfig {
		if !seen[k] {
			return nil, rt.typeError("'ownKeys' on proxy: trap result did not include '%s'", rt.Atoms.Name(k))
		}
		delete(seen, k)
	}
	if ext {
		return keys, nil
	}
	for _, k := range config {
		if !seen[k] {
			return nil, rt.typeError("'ownKeys' on proxy: trap result did not include '%s'", rt.Atoms.Name(k))
		}
		delete(seen, k)
	}
	if len(seen) != 0 {
		return nil, rt.typeError("'ownKeys' on proxy: trap returned extra keys but proxy target is non-extensible")
	}
	return keys, nil
}

// isArray is IsArray(v): a proxy's target's.
func (rt *Runtime) isArray(v value.Value) (bool, *Throw) {
	o := object.Of(v)
	for o != nil {
		d := proxyOf(o)
		if d == nil {
			return o.IsArray(), nil
		}
		if d.handler == nil {
			return false, rt.typeError("Cannot perform 'IsArray' on a proxy that has been revoked")
		}
		o = d.target
	}
	return false, nil
}

func (rt *Runtime) setupProxy() {
	P := rt.NewNativeCtor("Proxy", 2, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
		return value.Undefined, rt.typeError("Constructor Proxy requires 'new'")
	}, func(rt *Runtime, args []value.Value, _ *object.Object) (value.Value, *Throw) {
		o, th := rt.proxyCreate(arg(args, 0), arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		if n := len(rt.frames); n > 0 {
			// (a builtin script's: an exotic platform object, document.all say)
			if f := rt.frames[n-1].f; f != nil && f.File != nil && rt.builtinFiles[f.File.Name()] {
				o.SetHostProxy()
			}
		}
		return o.Value(), nil
	}, nil)
	rt.hidden(rt.Global, "Proxy", P.Value())
	rt.method(&P.Object, "revocable", 2, func(rt *Runtime, _ value.Value, args []value.Value) (value.Value, *Throw) {
		p, th := rt.proxyCreate(arg(args, 0), arg(args, 1))
		if th != nil {
			return value.Undefined, th
		}
		revoke := rt.NewNative("", 0, func(rt *Runtime, _ value.Value, _ []value.Value) (value.Value, *Throw) {
			if p != nil {
				d := proxyOf(p)
				d.target, d.handler = nil, nil
				p = nil
			}
			return value.Undefined, nil
		})
		r := rt.NewObject()
		r.DefineOwnProperty(rt.key("proxy"), object.Property{Value: p.Value(), Flags: object.Default})
		r.DefineOwnProperty(rt.key("revoke"), object.Property{Value: revoke.Value(), Flags: object.Default})
		return r.Value(), nil
	})
}

// getPrototypeOfR is getPrototypeOf for the proxy code (out of line: a cycle can't inline).
func (rt *Runtime) getPrototypeOfR(o *object.Object) (*object.Object, *Throw) {
	if !o.IsProxy() {
		return o.Proto(), nil
	}
	return rt.proxyGetPrototypeOf(o)
}

// isExtensibleR is isExtensible for the proxy code (out of line: a cycle can't inline).
func (rt *Runtime) isExtensibleR(o *object.Object) (bool, *Throw) {
	if !o.IsProxy() {
		return o.Extensible(), nil
	}
	return rt.proxyIsExtensible(o)
}

// getOwnPropertyR is getOwnProperty for the proxy code (out of line: a cycle can't inline).
func (rt *Runtime) getOwnPropertyR(o *object.Object, key atom.Atom) (object.Property, bool, *Throw) {
	if !o.IsProxy() {
		p, ok := o.GetOwnProperty(key)
		return p, ok, nil
	}
	return rt.proxyGetOwnProperty(o, key)
}

// ownKeysR is ownKeys for the proxy code (out of line: a cycle can't inline).
func (rt *Runtime) ownKeysR(o *object.Object) ([]atom.Atom, *Throw) {
	if !o.IsProxy() {
		return o.OwnKeys(), nil
	}
	return rt.proxyOwnKeys(o)
}
