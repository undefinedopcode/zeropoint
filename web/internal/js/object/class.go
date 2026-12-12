package object

import "github.com/undefinedopcode/zeropoint/web/internal/js/atom"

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

	// OwnsKey reports that o alone answers for key: [[Get]], [[Set]]
	// and [[HasProperty]] don't look along the prototype chain for it
	// (a typed array's numeric keys). Get finds undefined for such a
	// key that GetOwnProperty doesn't have; Set returns SetCallSetter
	// with a marker accessor naming o (Accessor.Proxy, not a Proxy)
	// for the runtime to do the set.
	OwnsKey func(o *Object, key atom.Atom) bool
}
