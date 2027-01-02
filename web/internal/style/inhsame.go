package style

import (
	"bytes"
	"reflect"
	"unsafe"
)

// parts are what a struct is made of, by offset: plain are the bytes, from
// and to, of numbers and bools (not what's between fields, which is
// anything), words its strings, and refs what points elsewhere, with its
// type.
type parts struct {
	plain [][2]uintptr
	words []uintptr
	refs  []partRef
}

type partRef struct {
	at uintptr
	t  reflect.Type
}

// partsOf are those of a t, but for its field called but.
func partsOf(t reflect.Type, but string) (ps parts) {
	whole := t
	var walk func(t reflect.Type, at uintptr)
	walk = func(t reflect.Type, at uintptr) {
		switch t.Kind() {
		case reflect.Struct:
			for i := range t.NumField() {
				if f := t.Field(i); t != whole || f.Name != but {
					walk(f.Type, at+f.Offset)
				}
			}
		case reflect.Array:
			for i := range t.Len() {
				walk(t.Elem(), at+uintptr(i)*t.Elem().Size())
			}
		case reflect.String:
			ps.words = append(ps.words, at)
		case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface, reflect.Func, reflect.Chan, reflect.UnsafePointer:
			ps.refs = append(ps.refs, partRef{at, t})
		default:
			if n := len(ps.plain); n > 0 && ps.plain[n-1][1] == at {
				ps.plain[n-1][1] = at + t.Size()
			} else {
				ps.plain = append(ps.plain, [2]uintptr{at, at + t.Size()})
			}
		}
	}
	walk(t, 0)
	return ps
}

// same says whether what's at p and at q, which these are the parts of, are
// alike, as reflect.DeepEqual has it (but 0 and -0 aren't).
func (ps *parts) same(p, q unsafe.Pointer) bool {
	same := func(from, to uintptr) bool {
		return bytes.Equal(unsafe.Slice((*byte)(unsafe.Add(p, from)), to-from), unsafe.Slice((*byte)(unsafe.Add(q, from)), to-from))
	}
	for _, r := range ps.plain {
		if !same(r[0], r[1]) {
			return false
		}
	}
	for _, at := range ps.words {
		if *(*string)(unsafe.Add(p, at)) != *(*string)(unsafe.Add(q, at)) {
			return false
		}
	}
	for _, r := range ps.refs {
		// (what's the same one is alike; another may be too)
		if !same(r.at, r.at+r.t.Size()) &&
			!reflect.DeepEqual(reflect.NewAt(r.t, unsafe.Add(p, r.at)).Interface(), reflect.NewAt(r.t, unsafe.Add(q, r.at)).Interface()) {
			return false
		}
	}
	return true
}

var inhParts, styleParts = partsOf(reflect.TypeFor[Inherited](), "Custom"), partsOf(reflect.TypeFor[Style](), "")

// inheritedSame says whether two elements' inherited values are the same
// (what their children inherit), but for their custom properties (which
// pages have thousands of).
func inheritedSame(a, b *Inherited) bool {
	return inhParts.same(unsafe.Pointer(a), unsafe.Pointer(b))
}

// Alike says whether two styles are alike in everything.
func Alike(a, b *Style) bool {
	return a == b || styleParts.same(unsafe.Pointer(a), unsafe.Pointer(b))
}
