package web

import zp "github.com/undefinedopcode/zeropoint"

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
	fm := in.form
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
	if limit := f.limit(); limit != nil && put != "" {
		if put = limit(string(text[:a]), put, string(text[b:])); put == "" {
			return true
		}
	}
	at := a + len([]rune(put))
	in.ControlEvent(zp.SelectionChanged{ID: f.id, Anchor: at, Caret: at})
	in.ControlEvent(zp.TextChanged{ID: f.id, Text: string(text[:a]) + put + string(text[b:]), Edit: edit})
	return true
}
