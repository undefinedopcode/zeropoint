package sobek

// Built-in functions as the spec has them (zeropoint): a host's
// functions are named by the property they're on, and print as
// "function name() { [native code] }", whether written in Go or in a
// script the host runs to set the global object up (MarkBuiltin).

import (
	"github.com/undefinedopcode/zeropoint/web/internal/sobek/unistring"
)

// goFuncName is a Go function's name in JS until it's put on a property:
// none (its Go symbol isn't a name a page should see).
func goFuncName(uintptr) unistring.String { return "" }

// nameAnon names a native function that has no name yet: the property
// it's being put on.
func nameAnon(v Value, name string) {
	o, ok := v.(*Object)
	if !ok {
		return
	}
	switch o.self.(type) {
	case *nativeFuncObject, *wrappedFuncObject:
	default:
		return
	}
	if n := o.self.getStr("name", nil); n != nil && n.String() != "" {
		return
	}
	o.self.defineOwnPropertyStr("name", PropertyDescriptor{Value: newStringValue(name),
		Writable: FLAG_FALSE, Enumerable: FLAG_FALSE, Configurable: FLAG_TRUE}, false)
}

// MarkBuiltin says the functions of scripts run with this name are the
// host's built-ins: Function.prototype.toString gives them as native
// code, as for a browser's own functions written in JS.
func (r *Runtime) MarkBuiltin(name string) {
	if r.builtins == nil {
		r.builtins = map[string]bool{}
	}
	r.builtins[name] = true
}
