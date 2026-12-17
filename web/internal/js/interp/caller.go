package interp

import (
	"github.com/undefinedopcode/zeropoint/web/internal/js/object"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// Function.prototype's caller and arguments, as V8's: for a sloppy
// function (not an arrow, method, generator, async function or class),
// the function that called its innermost call running now, and that
// call's arguments; null when it isn't running (or its caller is strict,
// a builtin, or a script's top level). For any other function, or not a
// function, a TypeError, as the spec's %ThrowTypeError% does.

const restrictedProps = "'caller', 'callee', and 'arguments' properties may not be accessed on strict mode functions or the arguments objects for calls to them"

// sloppyFn says whether f is a function whose caller and arguments are
// told: a sloppy plain function's.
func sloppyFn(f *Function) bool {
	if f == nil || f.code == nil || f.alt != nil && f.alt.bound != nil {
		return false
	}
	c := f.code
	return !c.Strict && !c.Arrow && !c.Method && !c.Generator && !c.Async && c.Class == 0 && !c.Script && c.Mod == nil
}

func (rt *Runtime) setupCallerAccessors(fp *object.Object) {
	need := func(this value.Value) (*Function, *Throw) {
		f := fnOfValue(this)
		if !sloppyFn(f) {
			return nil, rt.typeError(restrictedProps)
		}
		return f, nil
	}
	set := func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		_, th := need(this) // (a sloppy function's are not set: nothing happens)
		return value.Undefined, th
	}
	getC := rt.NewNative("get caller", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		f, th := need(this)
		if th != nil {
			return value.Undefined, th
		}
		return rt.callerOf(f), nil
	})
	getA := rt.NewNative("get arguments", 0, func(rt *Runtime, this value.Value, _ []value.Value) (value.Value, *Throw) {
		f, th := need(this)
		if th != nil {
			return value.Undefined, th
		}
		for i := len(rt.frames) - 1; i >= 0; i-- {
			if rt.frames[i].fn == f && rt.frames[i].flags&frAsyncInit == 0 {
				return rt.argumentsCopy(&rt.frames[i]).Value(), nil
			}
		}
		return value.Null, nil
	})
	setC, setA := rt.NewNative("set caller", 1, set), rt.NewNative("set arguments", 1, set)
	fp.DefineOwnProperty(rt.atoms.caller, object.Property{Getter: getC.Value(), Setter: setC.Value(), Flags: object.IsAccessor | object.Configurable})
	fp.DefineOwnProperty(rt.atoms.arguments, object.Property{Getter: getA.Value(), Setter: setA.Value(), Flags: object.IsAccessor | object.Configurable})
}

// callerOf is what f.caller is: the function that made f's innermost
// call running (eval's code, and Function.prototype.call, apply and bound
// functions passed through), or null.
func (rt *Runtime) callerOf(f *Function) value.Value {
	i := len(rt.frames) - 1
	for ; i >= 0 && rt.frames[i].fn != f; i-- {
	}
	if i < 0 || rt.frames[i].flags&frTail != 0 {
		return value.Null // (a tail call's: from a strict function)
	}
	for i--; i >= 0; i-- {
		// (a builtin between them: a caller V8 doesn't tell)
		if !rt.nativesPassed(i) {
			return value.Null
		}
		fr := &rt.frames[i]
		if fr.flags&frAsyncInit != 0 {
			continue
		}
		c := fr.f
		if c.File != nil && c.File.Origin() != "" && (c.Script || c.Name != nil && c.Name.String() == "eval" && c.SourceStart == 0) {
			continue // (eval's code: its caller's)
		}
		if c.Script || c.Mod != nil || c.Strict || fr.fn == nil {
			return value.Null
		}
		return fr.fn.Value()
	}
	return value.Null
}

// nativesPassed says whether the natives (if any) running between frame
// i and the one above it are ones a caller passes through: eval, call,
// apply, bound functions.
func (rt *Runtime) nativesPassed(i int) bool {
	ok := func(fn *Function) bool {
		return fn == nil || fn == rt.evalFn || fn == rt.reflectApply || fn.alt != nil && (fn.alt.hidden || fn.alt.bound != nil)
	}
	if at, in := rt.inNative(&rt.frames[i]); in && !ok(at.fn) {
		return false
	}
	for _, n := range rt.natives {
		if int(n.frames) == i+1 && !ok(n.fn) {
			return false
		}
	}
	return true
}

// argumentsCopy is f.arguments for fr, f's call: a new, unmapped
// arguments object of what it was called with (its parameters' values
// now, if it keeps no arguments of its own).
func (rt *Runtime) argumentsCopy(fr *frame) *object.Object {
	var args []value.Value
	if fr.nargs > 0 {
		args = rt.stack[fr.base-fr.nargs : fr.base]
	} else {
		args = rt.stack[fr.base : int(fr.base)+fr.f.NParams]
	}
	o := object.New(rt.Realm, rt.ObjectProto)
	for i, v := range args {
		o.SetIndex(uint32(i), v)
	}
	o.DefineOwnProperty(rt.atoms.length, object.Property{Value: value.Int(int32(len(args))), Flags: object.Writable | object.Configurable})
	o.DefineOwnProperty(rt.atoms.callee, object.Property{Value: fr.fn.Value(), Flags: object.Writable | object.Configurable})
	o.DefineOwnProperty(rt.sym.iterator.Atom(), object.Property{Value: rt.arrayValues.Value(), Flags: object.Writable | object.Configurable})
	o.SetHost(argumentsTag{})
	return o
}
