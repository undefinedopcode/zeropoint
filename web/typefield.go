package web

import (
	"unicode/utf16"

	zp "github.com/undefinedopcode/zeropoint"
)

// TypeKey is Key for what drives a page with no window round it (a test
// runner): a key goes to the text field that has the focus, if one does,
// as the toolkit's control would have it.
func (z *Zero) TypeKey(k zp.WebKey) bool {
	in := z
	for in.frameFocus != nil {
		in = in.frameFocus.child
	}
	f := in.fieldAt(in.focusEl)
	if f == nil || f.date != "" || f.kind != fieldText && f.kind != fieldPassword && f.kind != fieldTextArea {
		return z.Key(k)
	}
	if in.ControlKey(f.id, k) || !k.Pressed {
		return true
	}
	e := in.scriptsOn()
	if e == nil || in.fieldAt(in.focusEl) != f || f.readOnly || f.disabled {
		return false
	}
	text := utf16.Encode([]rune(in.form.value(f).text))
	_, a, b := e.fieldState(f.n)
	a, b = min(max(0, a), len(text)), min(max(0, b), len(text))
	put := k.Text
	switch {
	case k.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) != 0:
		return false
	case k.Key == zp.KeyBackspace:
		if put = ""; a == b {
			a = max(0, a-1)
		}
	case k.Key == zp.KeyDelete:
		if put = ""; a == b {
			b = min(len(text), b+1)
		}
	case k.Key == zp.KeyEnter:
		if f.kind != fieldTextArea {
			in.ControlEvent(zp.Submit{ID: f.id})
			return true
		}
		put = "\n"
	case put == "" || put < " " || put == "\x7f":
		return false
	}
	if a == b && put == "" {
		return true
	}
	now := string(utf16.Decode(text[:a])) + put + string(utf16.Decode(text[b:]))
	at := a + len(utf16.Encode([]rune(put)))
	in.ControlEvent(zp.SelectionChanged{ID: f.id, Anchor: at, Caret: at})
	in.ControlEvent(zp.TextChanged{ID: f.id, Text: now})
	return true
}
