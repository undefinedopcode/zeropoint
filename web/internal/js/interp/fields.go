package interp

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Class fields and private elements. A class's fields (and private
// methods) are set by initializer functions its code makes: its
// instances' is kept on its constructor, run once this is bound (at a
// base constructor's start, after a derived one's super()); its own is
// called when the class is made.

// classInit is OpClassInit: initializer fn, its home object home, is
// class F's instances' (mode 0) or F's own, called now (1).
func (rt *Runtime) classInit(F, fn, home value.Value, mode uint32) *Throw {
	f := fnOfValue(fn)
	if f.alt == nil {
		f.alt = &fnAlt{}
	}
	f.alt.home = object.Of(home)
	if mode == 1 {
		_, th := rt.callFn(f, F, nil)
		return th
	}
	c := fnOfValue(F)
	if c.alt == nil {
		c.alt = &fnAlt{}
	}
	c.alt.fields = f
	return nil
}

// initFields initializes this with class constructor F's instance
// fields and private methods, if it has any.
func (rt *Runtime) initFields(F *Function, this value.Value) *Throw {
	if F == nil || F.alt == nil || F.alt.fields == nil {
		return nil
	}
	_, th := rt.callFn(F.alt.fields, this, nil)
	return th
}

// defineField is a public field's definition, o[key] = v.
func (rt *Runtime) defineField(ov, key, v value.Value) *Throw {
	k, th := rt.ToPropertyKey(key)
	if th != nil {
		return th
	}
	ok, th := rt.defineOwn(object.Of(ov), k, dataDescriptor(v)) // (this may be a Proxy)
	if th != nil {
		return th
	}
	if !ok {
		return rt.typeError("Cannot redefine property: %s", rt.keyString(k))
	}
	return nil
}

func privDesc(n value.Value) string {
	if s := atom.SymbolOf(n); s != nil && s.Description != nil {
		return s.Description.String()
	}
	return "#<private>"
}

// private is o's private element named n, or a TypeError (verb: what
// was being done) if o hasn't one.
func (rt *Runtime) private(ov, n value.Value, verb string) (*object.PrivateElement, *Throw) {
	if o := object.Of(ov); o != nil {
		if e := o.Private(atom.SymbolOf(n)); e != nil {
			return e, nil
		}
	}
	if s := atom.SymbolOf(n); s != nil {
		switch kind, class, _ := strings.Cut(s.Owner, ":"); kind {
		case "m":
			return nil, rt.typeError("Receiver must be an instance of class %s", class)
		case "s":
			return nil, rt.typeError("Receiver must be class %s", class)
		}
	}
	return nil, rt.typeError("Cannot %s private member %s %s an object whose class did not declare it", verb, privDesc(n), map[bool]string{true: "from", false: "to"}[verb == "read"])
}

// privGet is o.#n.
func (rt *Runtime) privGet(o, n value.Value) (value.Value, *Throw) {
	e, th := rt.private(o, n, "read")
	if th != nil {
		return value.Undefined, th
	}
	if e.Kind != object.PrivateAccessor {
		return e.Value, nil
	}
	if e.Get.IsUndefined() {
		return value.Undefined, rt.typeError("'%s' was defined without a getter", privDesc(n))
	}
	return rt.Call(e.Get, o, nil)
}

// privSet is o.#n = v.
func (rt *Runtime) privSet(o, n, v value.Value) *Throw {
	e, th := rt.private(o, n, "write")
	if th != nil {
		return th
	}
	switch e.Kind {
	case object.PrivateField:
		e.Value = v
		return nil
	case object.PrivateMethod:
		return rt.typeError("Private method '%s' is not writable", privDesc(n))
	}
	if e.Set.IsUndefined() {
		return rt.typeError("'%s' was defined without a setter", privDesc(n))
	}
	_, th = rt.Call(e.Set, o, []value.Value{v})
	return th
}

// privIn is #n in o.
func (rt *Runtime) privIn(ov, n value.Value) (value.Value, *Throw) {
	o := object.Of(ov)
	if o == nil {
		return value.Undefined, rt.typeError("Cannot use 'in' operator to search for '%s' in %s", privDesc(n), rt.describe(ov))
	}
	return value.Bool(o.Private(atom.SymbolOf(n)) != nil), nil
}

// privAdd adds private element e to o.
func (rt *Runtime) privAdd(ov value.Value, e object.PrivateElement) *Throw {
	o := object.Of(ov)
	if o.Private(e.Name) != nil {
		return rt.typeError("Cannot initialize %s twice on the same object", privDesc(e.Name.Value()))
	}
	if !o.Extensible() {
		return rt.typeError("Cannot define private field %s on a non-extensible object", privDesc(e.Name.Value()))
	}
	o.AddPrivate(e)
	return nil
}
