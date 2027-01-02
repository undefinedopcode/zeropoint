package layout

import (
	"hash/maphash"
	"reflect"
	"unsafe"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// What a style is made of, by offset, as hashStyle takes it: plain are the
// bytes, from and to, of numbers and bools (not what's between fields, which
// is anything), words its strings, and refs what points elsewhere.
var stylePlain, styleWords, styleRefs = func() (plain [][2]uintptr, words []uintptr, refs []styleRef) {
	var walk func(t reflect.Type, at uintptr)
	walk = func(t reflect.Type, at uintptr) {
		switch t.Kind() {
		case reflect.Struct:
			for i := range t.NumField() {
				walk(t.Field(i).Type, at+t.Field(i).Offset)
			}
		case reflect.Array:
			for i := range t.Len() {
				walk(t.Elem(), at+uintptr(i)*t.Elem().Size())
			}
		case reflect.String:
			words = append(words, at)
		case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface, reflect.Func, reflect.Chan, reflect.UnsafePointer:
			if t != customsType { // (layout reads none)
				refs = append(refs, styleRef{at, t, t.Kind()})
			}
		default:
			if n := len(plain); n > 0 && plain[n-1][1] == at {
				plain[n-1][1] = at + t.Size()
			} else {
				plain = append(plain, [2]uintptr{at, at + t.Size()})
			}
		}
	}
	walk(reflect.TypeFor[style.Style](), 0)
	return
}()

type styleRef struct {
	at   uintptr
	t    reflect.Type
	kind reflect.Kind
}

// hashStyle is a hash of s's values, as hashValue's is but by its bytes: a
// style is some hundred fields, and a page's first layout hashes them all.
func hashStyle(s *style.Style) uint64 {
	p := unsafe.Pointer(s)
	h := uint64(0x5717e)
	for _, r := range stylePlain {
		h = mix(h, maphash.Bytes(memoSeed, unsafe.Slice((*byte)(unsafe.Add(p, r[0])), r[1]-r[0])))
	}
	for _, at := range styleWords {
		if w := *(*string)(unsafe.Add(p, at)); w == "" {
			h = mix(h, 1)
		} else {
			h = mixStr(h, w)
		}
	}
	for _, r := range styleRefs {
		at := unsafe.Add(p, r.at)
		switch r.kind {
		case reflect.Slice:
			if (*[3]uintptr)(at)[1] == 0 { // (none, or nothing in it)
				h = mix(h, 1)
				continue
			}
		case reflect.Interface:
			if (*[2]uintptr)(at)[0] == 0 {
				h = mix(h, 5)
				continue
			}
		case reflect.Pointer, reflect.Map:
			if *(*uintptr)(at) == 0 {
				h = mix(h, 3)
				continue
			}
		}
		h = hashValue(h, reflect.NewAt(r.t, at).Elem())
	}
	return h
}
