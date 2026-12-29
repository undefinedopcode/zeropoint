package web

import (
	"strings"
	"unicode/utf16"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"

	zp "github.com/undefinedopcode/zeropoint"
)

// What the user types in a text field, as the page hears of it. The
// field's control (the toolkit's) has the key first and writes at once;
// its page, on a thread of its own, then hears of the key, of what it's
// about to do (beforeinput) and of what it did (input). What the page
// refuses, by preventDefault or by putting another value there, is taken
// out of the control again: its value gets a new edition (zp.El.Edition),
// which the control has whatever was typed in it.

// typedIn says whether f is a field text's typed in.
func (f *zfield) typedIn() bool {
	return f != nil && f.date == "" && (f.kind == fieldText || f.kind == fieldPassword || f.kind == fieldTextArea)
}

// setText sets v's text otherwise than by the user's typing.
func (v *zvalue) setText(s string) {
	if v.text != s {
		v.text = s
		v.edition++
	}
}

// refuse has the control of f show f's value again, its caret as before.
func (z *Zero) refuse(f *zfield, was *zp.TextEdit) {
	fm := z.form
	fm.value(f).edition++
	fm.gen++
	if was != nil && was.Was == fm.value(f).text {
		fm.selReq = &zp.SelectionChanged{ID: f.id, Anchor: was.Anchor, Caret: was.Caret}
		if e := z.scriptsOn(); e != nil {
			e.userSelected(f.n, was.Anchor, was.Caret)
		}
	}
	z.restyled()
}

// movedKey does a key that types whose keydown moved the focus from
// element from to something else that's typed in: it goes there, as a
// code's boxes, one for each digit, go by. (Only the key's own handlers
// have run: the control there hasn't heard of it.)
func (z *Zero) movedKey(from *dom.Node, k zp.WebKey) bool {
	if z.focusEl == from || z.focusEl == nil || k.Key == zp.KeyEnter || k.Key == zp.KeyTab {
		return false
	}
	g := z.fieldAt(z.focusEl)
	if g == nil && z.fieldAt(from) != nil {
		return z.editKey(k)
	}
	if !g.typedIn() || !z.fieldKey(g, k) {
		return false
	}
	fm := z.form
	fm.typed = k
	if !z.typeInto(g, k) || z.form != fm {
		return true
	}
	// Its control has it from the page.
	v := fm.value(g)
	v.edition++
	fm.gen++
	if e := z.scriptsOn(); e != nil && z.focusEl == g.n {
		_, a, b := e.fieldState(g.n)
		fm.selReq = &zp.SelectionChanged{ID: g.id, Anchor: u16ToRunes(v.text, a), Caret: u16ToRunes(v.text, b)}
	}
	z.restyled()
	return true
}

// fieldShown says whether field n's there to be typed in: Chrome's leave
// what's typed in one that a handler has just hidden.
func (z *Zero) fieldShown(n *dom.Node) bool {
	z.scriptStyled()
	return rendered(n)
}

// typedKind is what a key does to a text field, as InputEvent's inputType
// has it: insertText if it's no key that edits.
func typedKind(k zp.WebKey) string {
	ctrl, shift := k.Mods&zp.ModCtrl != 0, k.Mods&zp.ModShift != 0
	word := map[bool]string{false: "Content", true: "Word"}[ctrl]
	switch {
	case !k.Pressed:
		return "insertText"
	case k.Pasting:
		return "insertFromPaste"
	case k.Key == zp.KeyDelete && shift && !ctrl:
		return "deleteByCut"
	case k.Key == zp.KeyBackspace:
		return "delete" + word + "Backward"
	case k.Key == zp.KeyDelete:
		return "delete" + word + "Forward"
	case k.Key == zp.KeyEnter:
		return "insertLineBreak"
	case ctrl:
		switch k.Key {
		case 'x', 'X':
			return "deleteByCut"
		case 'z', 'Z':
			if shift {
				return "historyRedo"
			}
			return "historyUndo"
		case 'y', 'Y':
			return "historyRedo"
		}
	}
	return "insertText"
}

// textDiff is how now differs from was, in runes: was's a to b became put.
// The caret after the edit says where, if it could be more than one place
// (-1: not known).
func textDiff(was, now []rune, caret int) (a, b int, put []rune) {
	n, tail := min(len(was), len(now)), 0
	most := n
	if caret >= 0 {
		most = min(n, max(0, len(now)-caret))
	}
	for tail < most && was[len(was)-1-tail] == now[len(now)-1-tail] {
		tail++
	}
	for a < n-tail && was[a] == now[a] {
		a++
	}
	return a, len(was) - tail, now[a : len(now)-tail]
}

// fieldTyped does an edit the user made in f's control: the page hears of
// it first, and may refuse it.
func (z *Zero) fieldTyped(f *zfield, c zp.TextChanged) {
	fm, v, js := z.form, z.form.value(f), z.scriptsOn()
	if fm.refused == f {
		fm.refused = nil
		z.refuse(f, c.Edit)
		return
	}
	if f.readOnly {
		return
	}
	was, caret := v.text, -1
	if c.Edit != nil {
		was = c.Edit.Was
	}
	if was == c.Text {
		return
	}
	var sel *textSel // where the control's caret is now
	if js != nil && c.Edit != nil {
		if sel = js.textSels[f.n]; sel != nil && sel.runes {
			caret = sel.end
		}
	}
	old := []rune(was)
	a, b, put := textDiff(old, []rune(c.Text), caret)
	kind := typedKind(fm.typed)
	var data any
	switch kind {
	case "insertText", "insertFromPaste":
		if data = string(put); len(put) == 0 {
			kind, data = "deleteContentBackward", nil
		}
	}
	say := func(event string, cancelable bool) bool {
		return js.uiEvent(f.n, "InputEvent", event, true, cancelable, map[string]any{"inputType": kind, "data": data, "isComposing": false})
	}
	cur := v.text
	if js != nil {
		if !z.fieldShown(f.n) {
			z.refuse(f, c.Edit)
			return
		}
		// (as it's told, the field's what it was)
		if sel != nil && was == cur {
			js.textSels[f.n] = selOf(c.Edit.Anchor, c.Edit.Caret)
		}
		ok := say("beforeinput", true)
		if ok && len(put) > 0 && strings.HasPrefix(kind, "insert") && z.form == fm && z.scriptsOn() == js {
			ok = js.uiEvent(f.n, "TextEvent", "textInput", true, true, map[string]any{"data": string(put)})
		}
		if z.form != fm || z.scriptsOn() != js {
			return
		}
		if !ok || !z.fieldShown(f.n) {
			z.refuse(f, c.Edit)
			return
		}
	}
	switch {
	case v.text != cur:
		// The page changed it as it heard: what's put in goes at its caret.
		now := []rune(v.text)
		_, s, t := js.fieldState(f.n)
		a, b = u16ToRunes(v.text, s), u16ToRunes(v.text, t)
		z.putTyped(f, now, a, b, put)
	case cur != was:
		// The control hadn't yet what the page made of the edits before:
		// this one's done where it'd be in that.
		now := []rune(cur)
		x, y, in := textDiff(old, now, -1)
		at := func(i int) int {
			switch {
			case i <= x:
				return i
			case i >= y:
				return i + len(in) - (y - x)
			}
			return x + len(in)
		}
		z.putTyped(f, now, at(a), max(at(a), at(b)), put)
	default:
		v.text = c.Text
		if sel != nil {
			js.textSels[f.n] = sel
		}
	}
	z.valueMoved(f.n)
	if js == nil {
		return
	}
	validityChanged(f.n)
	js.edited[f.n] = true
	say("input", false)
}

// putTyped puts what was typed in place of runes a to b of now, f's text,
// which its control hasn't.
func (z *Zero) putTyped(f *zfield, now []rune, a, b int, put []rune) {
	in := string(put)
	if limit := f.limit(); limit != nil {
		in = limit(string(now[:a]), in, string(now[b:]))
	}
	v := z.form.value(f)
	v.text = string(now[:a]) + in + string(now[b:])
	v.edition++
	z.form.gen++
	at := a + len([]rune(in))
	z.form.selReq = &zp.SelectionChanged{ID: f.id, Anchor: at, Caret: at}
	if e := z.scriptsOn(); e != nil {
		e.userSelected(f.n, at, at)
	}
	z.restyled()
}

// selOf is a selection of a control's, in runes.
func selOf(anchor, caret int) *textSel {
	dir := noDirection
	if caret < anchor {
		dir = "backward"
	} else if caret > anchor {
		dir = "forward"
	}
	return &textSel{min(anchor, caret), max(anchor, caret), dir, true}
}

// fieldKey is a key pressed in text field f, which the page has let pass:
// the clipboard's keys and Enter, of which it hears more. false: the page
// did without what the key does.
func (z *Zero) fieldKey(f *zfield, k zp.WebKey) bool {
	js := z.scriptsOn()
	if js == nil {
		return true
	}
	fm, kind := z.form, ""
	ctrl := k.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper|zp.ModShift) == zp.ModCtrl
	switch {
	case k.Pasting:
		kind = "paste"
	case ctrl && (k.Key == 'x' || k.Key == 'X') || k.Key == zp.KeyDelete && k.Mods == zp.ModShift:
		kind = "cut"
	case ctrl && (k.Key == 'c' || k.Key == 'C' || k.Key == zp.KeyInsert):
		kind = "copy"
	case k.Key == zp.KeyEnter && f.kind != fieldTextArea:
		ok := js.uiEvent(f.n, "InputEvent", "beforeinput", true, true, map[string]any{"inputType": "insertLineBreak", "data": nil, "isComposing": false})
		return ok && z.form == fm
	default:
		return true
	}
	if kind != "paste" && f.kind == fieldPassword {
		return true
	}
	canceled, put, hasPut := js.fieldClip(kind, k.Paste, f.n)
	if canceled && hasPut {
		z.copyText(put)
	}
	return !canceled && z.form == fm
}

// fieldClip has the page hear of the clipboard used in field n: canceled,
// it's done with it itself, and put is what it put there.
func (e *scriptEnv) fieldClip(kind, text string, n *dom.Node) (canceled bool, put string, hasPut bool) {
	if e.clipFn.IsUndefined() {
		return false, "", false
	}
	o := e.call(e.clipFn, js.Undefined, js.Str("field"+kind), js.Str(text), e.wrap(n)).Object()
	if o == nil {
		return false, "", false
	}
	p := o.Get("1")
	return o.Get("0").Truthy(), p.String(), p.IsString()
}

// limit is what may be typed in f (zp.El.Limit), nil for anything: no more
// than its maxlength, and in a number's nothing but a number's characters.
func (f *zfield) limit() func(before, put, after string) string {
	if numberField(f) {
		return limitNumber
	}
	s := strings.TrimLeft(f.n.Attr("maxlength"), " \t\n\f\r")
	most, digits := 0, 0
	for _, c := range strings.TrimPrefix(s, "+") {
		if c < '0' || c > '9' || digits > 9 {
			break
		}
		most, digits = most*10+int(c-'0'), digits+1
	}
	if digits == 0 {
		return nil
	}
	return func(before, put, after string) string {
		room := most - u16len(before) - u16len(after)
		for i, r := range put {
			if room -= utf16.RuneLen(r); room < 0 {
				return put[:i]
			}
		}
		return put
	}
}

// limitNumber leaves of put what Chrome lets into a number field: digits, a
// point, an e, and signs where a number may have them (two at most).
func limitNumber(before, put, after string) string {
	var in strings.Builder
	for _, r := range put {
		left := before + in.String()
		all := left + after
		e := strings.ContainsAny(all, "eE")
		leftE := strings.ContainsAny(left, "eE")
		ok := false
		switch r {
		case 'e', 'E':
			ok = !e
		case '.':
			ok = !strings.Contains(all, ".") && !leftE
		case '+', '-':
			ok = strings.Count(all, "+")+strings.Count(all, "-") < 2
			if ok && e {
				if leftE {
					ok = strings.HasSuffix(strings.ToLower(left), "e") && !strings.HasPrefix(after, "+") && !strings.HasPrefix(after, "-")
				} else {
					ok = left == "" && !strings.HasPrefix(after, "+") && !strings.HasPrefix(after, "-")
				}
			}
		default:
			ok = r >= '0' && r <= '9'
		}
		if ok {
			in.WriteRune(r)
		}
	}
	return in.String()
}
