package object

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Class makes objects exotic: Proxy, arguments, typed arrays, String
// objects, module namespaces and host objects set the hooks they need,
// each replacing the ordinary internal method (which a hook can still
// call: OrdinaryGetOwnProperty and the like). Ordinary objects have no
// class and never pay for the hooks; inline caches don't hold objects
// that have one.
type Class struct {
	Name string

	GetOwnProperty    func(o *Object, key atom.Atom) (Property, bool)
	DefineOwnProperty func(o *Object, key atom.Atom, p Property) bool
	Delete            func(o *Object, key atom.Atom) bool
	OwnKeys           func(o *Object) []atom.Atom

	// GetIndex, if set, is GetOwnProperty's value of element i, quicker
	// (false: ask GetOwnProperty).
	GetIndex func(o *Object, i uint32) (value.Value, bool)

	// Last says that but for elements, GetOwnProperty finds more than an
	// ordinary object's only where nothing's found on o nor along its
	// prototypes: what is found may be cached (IC).
	Last bool

	// OwnsKey reports that o alone answers for key: [[Get]], [[Set]]
	// and [[HasProperty]] don't look along the prototype chain for it
	// (a typed array's numeric keys). Get finds undefined for such a
	// key that GetOwnProperty doesn't have; Set returns SetCallSetter
	// with a marker accessor naming o (Accessor.Proxy, not a Proxy)
	// for the runtime to do the set.
	OwnsKey func(o *Object, key atom.Atom) bool

	// Fill makes the properties of a lazy object (see SetLazy).
	Fill func(o *Object)
}

// Lazy reports that o's properties aren't made yet (see SetLazy).
func (o *Object) Lazy() bool { c := o.Class(); return c != nil && c.Fill != nil }

// SetLazy makes o an ordinary object whose own properties fill makes, the
// first time anything looks at them.
func (o *Object) SetLazy(fill func()) {
	full := func(o *Object) {
		if o.flags&classed != 0 {
			o.SetClass(nil)
			fill()
		}
	}
	o.SetClass(&Class{
		GetOwnProperty:    func(o *Object, key atom.Atom) (Property, bool) { full(o); return o.GetOwnProperty(key) },
		DefineOwnProperty: func(o *Object, key atom.Atom, p Property) bool { full(o); return o.DefineOwnProperty(key, p) },
		Delete:            func(o *Object, key atom.Atom) bool { full(o); return o.Delete(key) },
		OwnKeys:           func(o *Object) []atom.Atom { full(o); return o.OwnKeys() },
		Fill:              full,
	})
}
