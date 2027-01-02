package layout

import (
	"reflect"
	"testing"
	"unsafe"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Each thing a style holds, changed, changes its hash; a copy's is the same;
// and its custom properties are left out.
func TestHashStyle(t *testing.T) {
	doc := aheadPage(t)
	base := doc.ByID("c1").Style.(*style.Computed).Style
	was := hashStyle(base)
	if c := *base; hashStyle(&c) != was {
		t.Error("a copy hashes otherwise")
	}
	fields := 0
	var walk func(v reflect.Value, at uintptr, name string)
	walk = func(v reflect.Value, at uintptr, name string) {
		switch v.Kind() {
		case reflect.Struct:
			for i := range v.NumField() {
				f := v.Type().Field(i)
				walk(v.Field(i), at+f.Offset, name+"."+f.Name)
			}
			return
		case reflect.Array:
			for i := range v.Len() {
				walk(v.Index(i), at+uintptr(i)*v.Type().Elem().Size(), name)
			}
			return
		}
		c := *base
		f := reflect.NewAt(v.Type(), unsafe.Add(unsafe.Pointer(&c), at)).Elem()
		switch f.Kind() {
		case reflect.Bool:
			f.SetBool(!f.Bool())
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			f.SetInt(f.Int() ^ 1)
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
			f.SetUint(f.Uint() ^ 1)
		case reflect.Float32, reflect.Float64:
			f.SetFloat(f.Float() + 1)
		case reflect.String:
			f.SetString(f.String() + "x")
		case reflect.Slice:
			if f.Len() > 0 {
				f.SetZero()
			} else {
				f.Set(reflect.MakeSlice(f.Type(), 1, 1))
			}
		case reflect.Pointer:
			if f.Type() == customsType {
				f.SetZero()
				if hashStyle(&c) != was {
					t.Errorf("%s counts", name)
				}
				return
			}
			if f.IsNil() {
				f.Set(reflect.New(f.Type().Elem()))
			} else {
				f.SetZero()
			}
		case reflect.Map:
			if f.Len() > 0 {
				f.SetZero()
			} else {
				return // (none to take out)
			}
		default:
			return
		}
		fields++
		if hashStyle(&c) == was {
			t.Errorf("%s (%s) doesn't count", name, f.Type())
		}
	}
	walk(reflect.ValueOf(base).Elem(), 0, "")
	if fields < 200 {
		t.Errorf("only %d fields", fields)
	}
}

func BenchmarkHashStyle(b *testing.B) {
	s := &style.Style{}
	b.Run("bytes", func(b *testing.B) {
		for b.Loop() {
			hashStyle(s)
		}
	})
	b.Run("values", func(b *testing.B) {
		for b.Loop() {
			hashValue(1, reflect.ValueOf(s).Elem())
		}
	})
}
