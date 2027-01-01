package web

import (
	"strings"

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
	if f == nil || !f.typedIn() {
		return z.Key(k)
	}
	if in.ControlKey(f.id, k) || !k.Pressed {
		return true
	}
	return in.typeInto(f, k)
}

// typeInto does in text field f what key k does in its control, which
// didn't have it: text, Backspace, Delete, Enter and pasting.
func (z *Zero) typeInto(f *zfield, k zp.WebKey) bool {
	in, fm := z, z.form
	if fm == nil || in.fieldAt(in.focusEl) != f || f.readOnly || f.disabled {
		return false
	}
	was := fm.value(f).text
	text := []rune(was)
	a, b := len(text), len(text)
	if e := in.scriptsOn(); e != nil {
		_, s, t := e.fieldState(f.n)
		a, b = u16ToRunes(was, s), u16ToRunes(was, t)
	}
	edit := &zp.TextEdit{Was: was, Anchor: a, Caret: b}
	put := k.Text
	switch {
	case k.Pasting:
		if put = k.Paste; f.kind != fieldTextArea {
			put = strings.NewReplacer("\r\n", " ", "\n", " ").Replace(put)
		}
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
			in.fieldEvent(zp.Submit{ID: f.id})
			return true
		}
		put = "\n"
	case put == "" || put < " " || put == "\x7f":
		return false
	}
	if limit := f.limit(); limit != nil && put != "" {
		if put = limit(string(text[:a]), put, string(text[b:])); put == "" {
			return true
		}
	}
	at := a + len([]rune(put))
	in.fieldEvent(zp.SelectionChanged{ID: f.id, Anchor: at, Caret: at, Edition: fm.value(f).sels})
	in.fieldEvent(zp.TextChanged{ID: f.id, Text: string(text[:a]) + put + string(text[b:]), Edit: edit})
	return true
}
