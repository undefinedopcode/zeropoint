package style

import (
	"bytes"
	"reflect"
	"unsafe"
)

// What an Inherited is made of, but for its custom properties, by offset:
// inhPlain are the bytes, from and to, of numbers and bools (not what's
// between fields, which is anything), inhWords its strings, and inhRefs what
// points elsewhere, with its type.
var inhPlain, inhWords, inhRefs = func() (plain [][2]uintptr, words []uintptr, refs []inhRef) {
	var walk func(t reflect.Type, at uintptr)
	walk = func(t reflect.Type, at uintptr) {
		switch t.Kind() {
		case reflect.Struct:
			for i := range t.NumField() {
				if f := t.Field(i); t != reflect.TypeFor[Inherited]() || f.Name != "Custom" {
					walk(f.Type, at+f.Offset)
				}
			}
		case reflect.Array:
			for i := range t.Len() {
				walk(t.Elem(), at+uintptr(i)*t.Elem().Size())
			}
		case reflect.String:
			words = append(words, at)
		case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface, reflect.Func, reflect.Chan, reflect.UnsafePointer:
			refs = append(refs, inhRef{at, t})
		default:
			if n := len(plain); n > 0 && plain[n-1][1] == at {
				plain[n-1][1] = at + t.Size()
			} else {
				plain = append(plain, [2]uintptr{at, at + t.Size()})
			}
		}
	}
	walk(reflect.TypeFor[Inherited](), 0)
	return
}()

type inhRef struct {
	at uintptr
	t  reflect.Type
}

// inheritedSame says whether two elements' inherited values are the same
// (what their children inherit), but for their custom properties (which
// pages have thousands of).
func inheritedSame(a, b *Inherited) bool {
	p, q := unsafe.Pointer(a), unsafe.Pointer(b)
	same := func(from, to uintptr) bool {
		return bytes.Equal(unsafe.Slice((*byte)(unsafe.Add(p, from)), to-from), unsafe.Slice((*byte)(unsafe.Add(q, from)), to-from))
	}
	for _, r := range inhPlain {
		if !same(r[0], r[1]) {
			return false
		}
	}
	for _, at := range inhWords {
		if *(*string)(unsafe.Add(p, at)) != *(*string)(unsafe.Add(q, at)) {
			return false
		}
	}
	for _, r := range inhRefs {
		// (what's the same one is alike; another may be too)
		if !same(r.at, r.at+r.t.Size()) &&
			!reflect.DeepEqual(reflect.NewAt(r.t, unsafe.Add(p, r.at)).Interface(), reflect.NewAt(r.t, unsafe.Add(q, r.at)).Interface()) {
			return false
		}
	}
	return true
}
