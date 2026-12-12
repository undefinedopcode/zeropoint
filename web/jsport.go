//go:build !sobek

package web

import "github.com/undefinedopcode/zeropoint/web/internal/js"

// callable is a JS function as Go calls it.
type callable func(this js.Value, args ...js.Value) (js.Value, error)

// assertFunction is v as a callable, if it's a function.
func assertFunction(v js.Value) (callable, bool) {
	o := v.Object()
	if o == nil || !o.IsFunction() {
		return nil, false
	}
	return o.Call, true
}

// viewKind is an ArrayBufferView's element type (notView: not a view).
type viewKind = js.TypedArrayKind

const (
	notView          viewKind = 254
	viewInt8                  = js.Int8Array
	viewUint8                 = js.Uint8Array
	viewUint8Clamped          = js.Uint8ClampedArray
	viewInt16                 = js.Int16Array
	viewUint16                = js.Uint16Array
	viewInt32                 = js.Int32Array
	viewUint32                = js.Uint32Array
	viewFloat16               = js.Float16Array
	viewFloat32               = js.Float32Array
	viewFloat64               = js.Float64Array
	viewBigInt64              = js.BigInt64Array
	viewBigUint64             = js.BigUint64Array
	viewDataView              = js.DataView
)

// viewBytes is an ArrayBufferView's bytes (its buffer's own memory) and
// element type; notView if v isn't one.
func viewBytes(v js.Value) ([]byte, viewKind) {
	if o := v.Object(); o != nil {
		if b, k, ok := o.ViewData(); ok {
			return b, k
		}
	}
	return nil, notView
}

// ctorFunc is a constructor written in Go: f gets This, the new object
// (its prototype new.target's prototype property), and NewTarget, and
// returns the object made (nil: This). Called without new, f gets the
// call's this, if an object, else a new object, and no NewTarget.
func ctorFunc(vm *js.Runtime, f func(c js.Call) *js.Object) js.Value {
	return vm.NewConstructor("", 0, func(c js.Call) js.Value {
		if c.This.Object() == nil {
			c.This = vm.NewObject().Value()
		}
		if o := f(c); o != nil {
			return o.Value()
		}
		return c.This
	}, nil).Value()
}

// hostProxy is a proxy for o whose get and has, for string keys (array
// indices among them), ask get and has first: their ok false (or a nil
// get or has) passes the lookup on to o, as an ordinary one.
func (e *scriptEnv) hostProxy(o *js.Object, get func(t *js.Object, k string) (js.Value, bool), has func(t *js.Object, k string) (bool, bool)) *js.Object {
	h := e.vm.NewObject()
	if get != nil {
		h.SetMethod("get", 3, func(c js.Call) js.Value {
			t, k := c.Arg(0).Object(), c.Arg(1)
			if k.IsString() {
				if v, ok := get(t, k.String()); ok {
					return v
				}
			}
			return t.GetProperty(k, c.Arg(2))
		})
	}
	if has != nil {
		h.SetMethod("has", 2, func(c js.Call) js.Value {
			t, k := c.Arg(0).Object(), c.Arg(1)
			if k.IsString() {
				if v, ok := has(t, k.String()); ok {
					return js.Bool(v)
				}
			}
			return js.Bool(t.HasProperty(k))
		})
	}
	return e.vm.NewProxy(o, h)
}

// jsonOf is JSON.stringify(o) (ok false if it throws or gives nothing).
func jsonOf(o *js.Object) (s string, ok bool) {
	r := o.Runtime()
	ex := r.Try(func() {
		f := r.Global().Get("JSON").Object()
		if f == nil {
			return
		}
		v, err := r.Call(f.Get("stringify"), f.Value(), o.Value())
		if err == nil && v.IsString() {
			s, ok = v.String(), true
		}
	})
	return s, ok && ex == nil
}
