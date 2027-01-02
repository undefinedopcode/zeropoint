package style

import (
	"bytes"
	"reflect"
	"unsafe"
)

// lookFields are the fields of a Style that are only ever painted with: whatever
// they are, the layout's the same (fields of Inherited and Reset by name,
// and what's in them).
var lookFields = map[string]bool{
	"Custom": true, "Color": true, "FillColor": true, "TextShadow": true, "TextStrokeColor": true, "Emphasis.Color": true,
	"Cursor": true, "CursorImages": true, "CursorPics": true, "PointerEvents": true, "AccentColor": true, "CaretColor": true,
	"Background": true, "BoxShadow": true, "Outline": true, "OutlineOffset": true, "TextDecoration": true, "Opacity": true,
	"Border.Color": true, "currentColors": true,
	"AuthorBox": true, // (but for a control, which Restyle asks of itself)
}

// restOfStyle are the bytes of a Style, from and to, that its other fields
// are in (not what's between fields, which is anything), and wordsOfStyle
// where those that are strings are: what they say counts, not where it's kept.
var restOfStyle, wordsOfStyle = func() (out [][2]uintptr, words []uintptr) {
	var walk func(t reflect.Type, at uintptr, path string)
	walk = func(t reflect.Type, at uintptr, path string) {
		if path != "" && lookFields[path] {
			return
		}
		switch {
		case t.Kind() == reflect.Struct:
			for i := range t.NumField() {
				f := t.Field(i)
				name := f.Name
				if f.Anonymous && path == "" && (name == "Inherited" || name == "Reset") {
					name = ""
				} else if path != "" {
					name = path + "." + name
				}
				walk(f.Type, at+f.Offset, name)
			}
		case t.Kind() == reflect.Array && t.Elem().Kind() == reflect.Struct:
			for i := range t.Len() {
				walk(t.Elem(), at+uintptr(i)*t.Elem().Size(), path)
			}
		case t.Kind() == reflect.String:
			words = append(words, at)
		default:
			if n := len(out); n > 0 && out[n-1][1] == at {
				out[n-1][1] = at + t.Size()
			} else if t.Size() > 0 {
				out = append(out, [2]uintptr{at, at + t.Size()})
			}
		}
	}
	walk(reflect.TypeFor[Style](), 0, "")
	return out, words
}()

// LooksApart says whether a and b are seen at once to differ in nothing but
// what's only painted with. false says nothing: what they point to may be as
// alike.
func LooksApart(a, b *Style) bool {
	p, q := unsafe.Pointer(a), unsafe.Pointer(b)
	for _, r := range restOfStyle {
		if !bytes.Equal(unsafe.Slice((*byte)(unsafe.Add(p, r[0])), r[1]-r[0]), unsafe.Slice((*byte)(unsafe.Add(q, r[0])), r[1]-r[0])) {
			return false
		}
	}
	for _, at := range wordsOfStyle {
		if *(*string)(unsafe.Add(p, at)) != *(*string)(unsafe.Add(q, at)) {
			return false
		}
	}
	return true
}
