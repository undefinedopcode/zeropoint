package interp

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/compiler"
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// dynamicImport is import(specifier, options) in code of the module from
// (nil: a script's): a new %Promise%, rejected with what the specifier
// and options checks throw, else settled by importModule.
func (rt *Runtime) dynamicImport(from *compiler.ModuleInfo, spec, opts value.Value) value.Value {
	o, p := rt.newPromise(rt.promiseProto)
	reject := func(th *Throw) value.Value {
		rt.settle(p, pRejected, th.Value)
		return o.Value()
	}
	s, th := rt.ToString(spec)
	if th != nil {
		return reject(th)
	}
	typ := ""
	if !opts.IsUndefined() {
		oo := object.Of(opts)
		if oo == nil {
			return reject(rt.typeError("The second argument to import() must be an object"))
		}
		with, th := rt.Get(opts, rt.key("with"))
		if th != nil {
			return reject(th)
		}
		if !with.IsUndefined() {
			wo := object.Of(with)
			if wo == nil {
				return reject(rt.typeError("The 'with' option must be an object"))
			}
			keys, th := rt.enumerableOwnKeys(wo)
			if th != nil {
				return reject(th)
			}
			other := ""
			for _, k := range keys {
				v, th := rt.Get(with, k)
				if th != nil {
					return reject(th)
				}
				if v.HeapKind() != value.KindString {
					return reject(rt.typeError("Import attribute value must be a string"))
				}
				if n := rt.keyString(k).String(); n != "type" {
					other = n
				} else {
					typ = atom.StringOf(v).String()
				}
			}
			if other != "" {
				return reject(rt.typeError("Invalid attribute key \"%s\".", other))
			}
		}
	}
	rt.importModule(from, compiler.Request(s.String(), typ), o, p)
	return o.Value()
}
