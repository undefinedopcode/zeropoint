package style

import (
	"reflect"
	"testing"
)

// Every field of what's inherited counts, but the custom properties, by what
// it says and not where it's kept.
func TestInheritedSame(t *testing.T) {
	set := func(v reflect.Value) { // v, otherwise
		switch v.Kind() {
		case reflect.String:
			v.SetString(string([]byte("other")))
		case reflect.Bool:
			v.SetBool(!v.Bool())
		case reflect.Float32, reflect.Float64:
			v.SetFloat(v.Float() + 3)
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			v.SetInt(v.Int() + 1)
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			v.SetUint(v.Uint() + 1)
		case reflect.Pointer:
			v.Set(reflect.New(v.Type().Elem()))
		case reflect.Slice:
			v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		case reflect.Map:
			v.Set(reflect.MakeMap(v.Type()))
		default:
			t.Fatalf("a %v", v.Type())
		}
	}
	n := 0
	var walk func(get func(*Inherited) reflect.Value, path string)
	walk = func(get func(*Inherited) reflect.Value, path string) {
		v := get(&Inherited{})
		switch v.Kind() {
		case reflect.Struct:
			for i := range v.NumField() {
				walk(func(x *Inherited) reflect.Value { return get(x).Field(i) }, path+"."+v.Type().Field(i).Name)
			}
			return
		case reflect.Array:
			walk(func(x *Inherited) reflect.Value { return get(x).Index(v.Len() - 1) }, path+"[]")
			return
		}
		if !v.CanSet() {
			t.Logf("%s can't be set here", path)
			return
		}
		n++
		a, b, c := &Inherited{}, &Inherited{}, &Inherited{}
		set(get(a))
		set(get(b))
		if !inheritedSame(a, b) {
			t.Errorf("%s: alike, kept apart, but not the same", path)
		}
		if custom := path == ".Custom"; inheritedSame(a, c) != custom || inheritedSame(c, a) != custom {
			t.Errorf("%s: otherwise, but the same", path)
		}
	}
	walk(func(x *Inherited) reflect.Value { return reflect.ValueOf(x).Elem() }, "")
	if n < 60 {
		t.Errorf("only %d fields", n)
	}
}
