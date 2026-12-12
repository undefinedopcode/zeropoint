package interp

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// dynamicImport is import(specifier, options): a new %Promise%. There
// are no modules to load yet, so once the specifier and options check
// out it's rejected with a TypeError; before then, with what they threw.
func (rt *Runtime) dynamicImport(spec, opts value.Value) value.Value {
	o, p := rt.newPromise(rt.promiseProto)
	reject := func(th *Throw) value.Value {
		rt.settle(p, pRejected, th.Value)
		return o.Value()
	}
	s, th := rt.ToString(spec)
	if th != nil {
		return reject(th)
	}
	if !opts.IsUndefined() {
		oo := object.Of(opts)
		if oo == nil {
			return reject(rt.typeError("The second argument of import() must be an object"))
		}
		with, th := rt.Get(opts, rt.key("with"))
		if th != nil {
			return reject(th)
		}
		if !with.IsUndefined() {
			wo := object.Of(with)
			if wo == nil {
				return reject(rt.typeError("The 'with' option of import() must be an object"))
			}
			keys, th := rt.enumerableOwnKeys(wo)
			if th != nil {
				return reject(th)
			}
			for _, k := range keys {
				v, th := rt.Get(with, k)
				if th != nil {
					return reject(th)
				}
				if v.HeapKind() != value.KindString {
					return reject(rt.typeError("Import attribute values must be strings"))
				}
			}
		}
	}
	return reject(rt.typeError("Cannot import '%s': modules are not supported", s.String()))
}
