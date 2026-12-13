package js

import (
	"fmt"
	"math"
	"reflect"
	"strings"
)

// Converting between Go values and JS ones, by reflection: for host code
// that isn't hot. Bindings should build Values directly.

// ToValue is a Go value as JS: nil null; a Value or *Object itself;
// booleans, numbers and strings; a Func or func(Call) Value a function;
// slices and arrays new arrays (a nil slice an empty one); maps with string keys and structs new
// objects (a struct's exported fields, named by their json tags; one
// behind a pointer has the pointer embedded, which Export gives back); an
// error an Error. Anything else panics with a TypeError.
func (r *Runtime) ToValue(x any) Value {
	if r.foreign() {
		return inRealm(r, func() Value { return r.ToValue(x) })
	}
	switch v := x.(type) {
	case nil:
		return Null
	case Value:
		return v
	case *Object:
		return v.Value()
	case bool:
		return Bool(v)
	case int:
		return Int(v)
	case int32:
		return Int(int(v))
	case int64:
		return Float(float64(v))
	case uint8:
		return Int(int(v))
	case uint16:
		return Int(int(v))
	case uint32:
		return Float(float64(v))
	case uint64:
		return Float(float64(v))
	case float32:
		return Float(float64(v))
	case float64:
		return Float(v)
	case string:
		return Str(v)
	case Func:
		return r.NewFunction("", 0, v).Value()
	case func(Call) Value:
		return r.NewFunction("", 0, v).Value()
	case []Value:
		return r.NewArray(v...).Value()
	case []string:
		return r.NewStrings(v).Value()
	case error:
		return r.NewError("Error", v.Error()).Value()
	}
	return r.reflectValue(reflect.ValueOf(x))
}

func (r *Runtime) reflectValue(rv reflect.Value) Value {
	switch rv.Kind() {
	case reflect.Pointer, reflect.Interface:
		if rv.IsNil() {
			return Null
		}
		if rv.Kind() == reflect.Pointer && rv.Elem().Kind() == reflect.Struct {
			// Its fields, and the pointer, for Export to give back (a
			// handle on Go's value through script code).
			v := r.reflectValue(rv.Elem())
			v.Object().Embed(rv.Interface())
			return v
		}
		return r.ToValue(rv.Elem().Interface())
	case reflect.Bool:
		return Bool(rv.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return Float(float64(rv.Int()))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return Float(float64(rv.Uint()))
	case reflect.Float32, reflect.Float64:
		return Float(rv.Float())
	case reflect.String:
		return Str(rv.String())
	case reflect.Slice, reflect.Array:
		// (a nil slice too: an empty array)
		vals := make([]Value, rv.Len())
		for i := range vals {
			vals[i] = r.ToValue(rv.Index(i).Interface())
		}
		return r.NewArray(vals...).Value()
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			break
		}
		if rv.IsNil() {
			return Null
		}
		o := r.NewObject()
		it := rv.MapRange()
		for it.Next() {
			o.Define(it.Key().String(), r.ToValue(it.Value().Interface()), Default)
		}
		return o.Value()
	case reflect.Struct:
		o := r.NewObject()
		t := rv.Type()
		for i := 0; i < t.NumField(); i++ {
			name, ok := fieldName(t.Field(i))
			if ok {
				o.Define(name, r.ToValue(rv.Field(i).Interface()), Default)
			}
		}
		return o.Value()
	case reflect.Func:
		if rv.IsNil() {
			return Null
		}
		return r.goFunc(rv).Value()
	}
	panic(r.TypeError("can't convert a Go %s to a JS value", rv.Type()))
}

var errorType = reflect.TypeOf((*error)(nil)).Elem()

// goFunc is a Go function of any signature as a JS function: its
// arguments are exported to the parameters' types (missing ones are
// undefined's), its results converted (none: undefined; several: an
// array); a last result of type error that isn't nil is thrown, as an
// *Exception's value or an Error.
func (r *Runtime) goFunc(fv reflect.Value) *Object {
	t := fv.Type()
	nin := t.NumIn()
	return r.NewFunction("", nin, func(c Call) Value {
		in := make([]reflect.Value, nin)
		for i := range nin {
			pt := t.In(i)
			if t.IsVariadic() && i == nin-1 {
				et := pt.Elem()
				rest := reflect.MakeSlice(pt, 0, max(c.Len()-i, 0))
				for k := i; k < c.Len(); k++ {
					x := reflect.New(et).Elem()
					if err := r.exportTo(c.Arg(k), x); err != nil {
						panic(r.TypeError("%s", err.Error()))
					}
					rest = reflect.Append(rest, x)
				}
				in[i] = rest
				break
			}
			x := reflect.New(pt).Elem()
			if err := r.exportTo(c.Arg(i), x); err != nil {
				panic(r.TypeError("%s", err.Error()))
			}
			in[i] = x
		}
		var out []reflect.Value
		if t.IsVariadic() {
			out = fv.CallSlice(in)
		} else {
			out = fv.Call(in)
		}
		if n := len(out); n > 0 && t.Out(n-1) == errorType {
			if err, _ := out[n-1].Interface().(error); err != nil {
				if ex, ok := err.(*Exception); ok {
					panic(ex)
				}
				panic(&Exception{val: r.NewError("Error", err.Error()).raw().Value(), r: r})
			}
			out = out[:n-1]
		}
		switch len(out) {
		case 0:
			return Undefined
		case 1:
			return r.ToValue(out[0].Interface())
		}
		vals := make([]Value, len(out))
		for i, x := range out {
			vals[i] = r.ToValue(x.Interface())
		}
		return r.NewArray(vals...).Value()
	})
}

// fieldName is a struct field's JS name: its json tag's, or its own;
// false for unexported fields and json:"-".
func fieldName(f reflect.StructField) (string, bool) {
	if !f.IsExported() {
		return "", false
	}
	tag := f.Tag.Get("json")
	if tag == "-" {
		return "", false
	}
	if name, _, _ := strings.Cut(tag, ","); name != "" {
		return name, true
	}
	return f.Name, true
}

// Export is v as a Go value: nil for undefined and null; bool, float64
// and string; the bytes of an ArrayBuffer or a view of one (shared, not
// copied); an object's embedded Go value (Embed) if it has one; []any
// for an array; map[string]any for another object (its own enumerable
// string keys) but a function, which is its *Object. It
// runs getters (and panics with what they throw).
func (r *Runtime) Export(v Value) any {
	return r.export(v, 0)
}

func (r *Runtime) export(v Value, depth int) any {
	switch {
	case v.IsNullish():
		return nil
	case v.IsBool():
		b, _ := v.AsBool()
		return b
	case v.IsNumber():
		f, _ := v.AsFloat()
		return f
	case v.IsString():
		s, _ := v.AsString()
		return s
	}
	o := v.Object()
	if o == nil || o.IsFunction() || depth > 64 {
		if o != nil {
			return o
		}
		return r.Describe(v)
	}
	if b, ok := o.BufferSource(); ok {
		return b // (an ArrayBuffer's or a view's bytes, shared)
	}
	if x := o.Embedded(); x != nil {
		return x // (the embedder's value)
	}
	if o.IsArray() {
		n := o.Len()
		out := make([]any, n)
		for i := range out {
			out[i] = r.export(o.GetIndex(i), depth+1)
		}
		return out
	}
	m := map[string]any{}
	for _, k := range o.Keys() {
		m[k] = r.export(o.Get(k), depth+1)
	}
	return m
}

// ExportTo converts v into what dst points to: a bool, number or string
// (by ToBoolean, ToNumber, ToString), a slice (from an array or other
// iterable-by-index object), a map with string keys or a struct (from
// an object's properties; fields named as ToValue names them), a
// pointer (made), an any (Export's), a Value or *Object. Exceptions from
// getters and conversions are returned.
func (r *Runtime) ExportTo(v Value, dst any) (err error) {
	rv := reflect.ValueOf(dst)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return fmt.Errorf("js: ExportTo needs a non-nil pointer, not %T", dst)
	}
	if e := r.Try(func() { err = r.exportTo(v, rv.Elem()) }); e != nil {
		return e
	}
	return err
}

var (
	valueType  = reflect.TypeOf(Value{})
	objectType = reflect.TypeOf((*Object)(nil))
)

func (r *Runtime) exportTo(v Value, dst reflect.Value) error {
	switch dst.Type() {
	case valueType:
		dst.Set(reflect.ValueOf(v))
		return nil
	case objectType:
		dst.Set(reflect.ValueOf(v.Object()))
		return nil
	}
	switch dst.Kind() {
	case reflect.Interface:
		x := r.Export(v)
		if x == nil {
			dst.SetZero()
			return nil
		}
		xv := reflect.ValueOf(x)
		if !xv.Type().AssignableTo(dst.Type()) {
			return fmt.Errorf("js: can't export %T to %s", x, dst.Type())
		}
		dst.Set(xv)
	case reflect.Bool:
		dst.SetBool(v.Truthy())
	case reflect.String:
		dst.SetString(r.ToString(v))
	case reflect.Float32, reflect.Float64:
		dst.SetFloat(r.ToNumber(v))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		f := r.ToNumber(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			f = 0
		}
		dst.SetInt(int64(f))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		f := r.ToNumber(v)
		if math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
			f = 0
		}
		dst.SetUint(uint64(f))
	case reflect.Pointer:
		if v.IsNullish() {
			dst.SetZero()
			return nil
		}
		p := reflect.New(dst.Type().Elem())
		if err := r.exportTo(v, p.Elem()); err != nil {
			return err
		}
		dst.Set(p)
	case reflect.Slice:
		if v.IsNullish() {
			dst.SetZero()
			return nil
		}
		o := v.Object()
		if o == nil {
			return fmt.Errorf("js: can't export %s to %s", r.Describe(v), dst.Type())
		}
		if dst.Type().Elem().Kind() == reflect.Uint8 {
			if b, ok := o.BufferSource(); ok {
				dst.SetBytes(append([]byte(nil), b...))
				return nil
			}
		}
		n := o.Len()
		s := reflect.MakeSlice(dst.Type(), n, n)
		for i := 0; i < n; i++ {
			if err := r.exportTo(o.GetIndex(i), s.Index(i)); err != nil {
				return err
			}
		}
		dst.Set(s)
	case reflect.Map:
		if dst.Type().Key().Kind() != reflect.String {
			return fmt.Errorf("js: can't export to %s", dst.Type())
		}
		if v.IsNullish() {
			dst.SetZero()
			return nil
		}
		o := v.Object()
		if o == nil {
			return fmt.Errorf("js: can't export %s to %s", r.Describe(v), dst.Type())
		}
		m := reflect.MakeMap(dst.Type())
		for _, k := range o.Keys() {
			e := reflect.New(dst.Type().Elem()).Elem()
			if err := r.exportTo(o.Get(k), e); err != nil {
				return err
			}
			m.SetMapIndex(reflect.ValueOf(k).Convert(dst.Type().Key()), e)
		}
		dst.Set(m)
	case reflect.Struct:
		o := v.Object()
		if o == nil {
			if v.IsNullish() {
				return nil
			}
			return fmt.Errorf("js: can't export %s to %s", r.Describe(v), dst.Type())
		}
		t := dst.Type()
		for i := 0; i < t.NumField(); i++ {
			name, ok := fieldName(t.Field(i))
			if !ok {
				continue
			}
			fv := o.Get(name)
			if fv.IsUndefined() {
				continue
			}
			if err := r.exportTo(fv, dst.Field(i)); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("js: can't export to %s", dst.Type())
	}
	return nil
}
