package style

import (
	"reflect"
	"testing"
)

// Styles are alike as reflect.DeepEqual has it: whatever's in one that isn't
// in the other counts, and not where what it says is kept.
func TestAlike(t *testing.T) {
	st := New(testEnv)
	c, done := st.checker()
	done()
	_ = c
	if a, b := initialStyle(), initialStyle(); !Alike(a, b) || !reflect.DeepEqual(a, b) {
		t.Fatal("two initial styles aren't alike")
	}
	var walk func(get func(*Style) reflect.Value)
	n := 0
	walk = func(get func(*Style) reflect.Value) {
		switch v := get(&Style{}); v.Kind() {
		case reflect.Struct:
			for i := range v.NumField() {
				walk(func(s *Style) reflect.Value { return get(s).Field(i) })
			}
		case reflect.Array:
			for _, i := range []int{0, v.Len() - 1} {
				walk(func(s *Style) reflect.Value { return get(s).Index(i) })
			}
		default:
			if !v.CanSet() {
				return
			}
			n++
			make1 := func() *Style {
				s := initialStyle()
				switch v := get(s); v.Kind() {
				case reflect.String:
					v.SetString(string([]byte("other")))
				case reflect.Bool:
					v.SetBool(!v.Bool())
				case reflect.Float32, reflect.Float64:
					v.SetFloat(v.Float() + 3)
				case reflect.Pointer:
					v.Set(reflect.New(v.Type().Elem()))
				case reflect.Slice:
					v.Set(reflect.MakeSlice(v.Type(), 7, 7))
				case reflect.Map:
					v.Set(reflect.MakeMap(v.Type()))
				default:
					if v.CanInt() {
						v.SetInt(v.Int() + 1)
					} else if v.CanUint() {
						v.SetUint(v.Uint() + 1)
					}
				}
				return s
			}
			for _, p := range [][2]*Style{{make1(), make1()}, {make1(), initialStyle()}, {initialStyle(), make1()}} {
				if got, want := Alike(p[0], p[1]), reflect.DeepEqual(p[0], p[1]); got != want {
					t.Errorf("%v: %v, not %v", v.Type(), got, want)
				}
			}
		}
	}
	walk(func(s *Style) reflect.Value { return reflect.ValueOf(s).Elem() })
	if n < 200 {
		t.Errorf("only %d fields", n)
	}
}
