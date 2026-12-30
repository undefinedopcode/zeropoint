package web

import (
	"unicode/utf8"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"golang.org/x/net/html/atom"
)

// Input methods writing in a page's own text: what's being edited
// (contenteditable) and EditContexts. What they do comes as a
// WebComposition; the scripts (zscript_editing.js, zscript_editcontext.js)
// make the edits and tell of them, as Chrome does. A form's fields are the
// toolkit's, which tells of what's composed in them (fieldComposes).

// setupComposing gives scripts their operations: setComposeFn(which, step,
// end), composing(on, range) (what's being composed, in the document),
// fireComp(node, type, data).
func (e *scriptEnv) setupComposing() {
	host := e.hostObj
	host.SetOperation("setComposeFn", 3, func(c js.Call) js.Value {
		f := &e.composeFns[int(c.Arg(0).ToInteger())&1]
		f.step, f.end = c.Arg(1), c.Arg(2)
		return js.Undefined
	})
	host.SetOperation("composing", 2, func(c js.Call) js.Value {
		e.ed.composing, e.ed.comp = c.Arg(0).Truthy(), nil
		if o := c.Arg(1).Object(); o != nil {
			e.ed.comp, _ = o.Embedded().(*dom.Range)
		}
		e.hl.gen++
		e.z.restyled()
		return js.Undefined
	})
	host.SetOperation("fireComp", 3, func(c js.Call) js.Value {
		return js.Bool(e.uiEvent(e.nodeOf(c.Arg(0)), "CompositionEvent", c.Arg(1).String(), true, true, map[string]any{"data": c.Arg(2).String()}))
	})
}

// endComposing ends what an input method's composing, what it wrote kept:
// an EditContext's (context), or the document's.
func (e *scriptEnv) endComposing(context bool) {
	if !e.ed.composing {
		return
	}
	if !context && e.z.fieldComposed() {
		return
	}
	f := e.composeFns[0]
	if context {
		f = e.composeFns[1]
	}
	if f.end.Object() != nil {
		e.call(f.end, js.Undefined)
	}
	if !e.ed.composing {
		e.ed.ended++
	}
}

// Compose does what an input method does to the page's text
// (zp.WebComposer).
func (z *Zero) Compose(c zp.WebComposition) {
	if z.th != nil {
		z.post(func() { z.compose(c) })
		return
	}
	z.compose(c)
}

func (z *Zero) compose(c zp.WebComposition) {
	if z.inYield() {
		z.afterYield(func() { z.Compose(c) })
		return
	}
	if f := z.frameFocus; f != nil {
		f.child.Compose(c)
		return
	}
	t, a, b, on := z.inputText()
	e := z.scriptsOn()
	if !on || e == nil {
		return
	}
	f := e.composeFns[0]
	if z.contextOn() != nil {
		f = e.composeFns[1]
	}
	if f.step.Object() == nil {
		return
	}
	if _, h := z.editing(); h != nil {
		z.noteWrote(h)
	} else if h := z.contextOn(); h != nil {
		z.noteWrote(h)
	}
	before := dom.Len16(t[runeAt(t, a-c.DeleteBefore):a])
	after := dom.Len16(t[b:runeAt(t, b+c.DeleteAfter)])
	at := len(c.Preedit)
	if c.Cursor >= 0 {
		at = runeAt(c.Preedit, c.Cursor)
	}
	e.call(f.step, js.Undefined, js.Int(before), js.Int(after), js.Str(c.Commit), js.Str(c.Preedit), js.Int(dom.Len16(c.Preedit[:at])))
}

// runeAt is i as an offset into s: within it, at a character's start.
func runeAt(s string, i int) int {
	i = min(max(0, i), len(s))
	for i > 0 && i < len(s) && !utf8.RuneStart(s[i]) {
		i--
	}
	return i
}

// at16 is where s's u'th UTF-16 unit is in it.
func at16(s string, u int) int {
	for i, r := range s {
		if u <= 0 {
			return i
		}
		if u--; r >= 0x10000 {
			u--
		}
	}
	return len(s)
}

// inputText is the text that's being edited, without what's being
// composed, and what's selected of it, from a to b (in bytes); on: any is.
func (z *Zero) inputText() (t string, a, b int, on bool) {
	var from, to int // what's being composed
	if h := z.contextOn(); h != nil {
		c, ok := h.EditContext.(contextIn)
		s := c.s.Object()
		if !ok || s == nil {
			return
		}
		get := func(k string) int { return int(s.Get(k).ToInteger()) }
		t, a, b, from, to = s.Get("text").String(), get("start"), get("end"), get("from"), get("to")
	} else {
		e, h := z.editing()
		if h == nil {
			return
		}
		if r := e.ed.sel; r.SC.Type == dom.TextNode {
			t, a, b = r.SC.Data, r.SO, r.SO
			if r.EC == r.SC {
				b = r.EO
			}
			if c := e.ed.comp; c != nil && c.SC == r.SC && c.EC == r.SC {
				from, to = c.SO, c.EO
			}
		}
	}
	a, b, from, to = at16(t, min(a, b)), at16(t, max(a, b)), at16(t, from), at16(t, to)
	if from < to {
		t = t[:from] + t[to:]
		a, b = from, from
	}
	return t, a, b, true
}

// textInput describes what's being edited to input methods.
func (z *Zero) textInput() (in zp.WebTextInput) {
	if f := z.frameFocus; f != nil {
		if in = f.child.textInput(); in.On {
			k := f.zoomOr1()
			in.Caret = [4]float32{in.Caret[0]*k + f.vx, in.Caret[1]*k + f.vy, in.Caret[2] * k, in.Caret[3] * k}
		}
		return in
	}
	t, a, b, on := z.inputText()
	if !on {
		return in
	}
	if b-a > 1000 {
		a = b
	}
	from, to := runeAt(t, a-1400), runeAt(t, b+1400)
	return zp.WebTextInput{On: true, Text: t[from:to], Anchor: a - from, Cursor: b - from, Caret: z.inputAt, Ended: z.scriptsOn().ed.ended}
}

// noteCaret notes where what's typed goes, as the page is painted:
// candidate windows open beside it.
func (z *Zero) noteCaret() {
	h := z.contextOn()
	if h != nil {
		if c, ok := h.EditContext.(contextIn); ok && c.s.Object() != nil {
			if at := c.s.Object().Get("at").Object(); at != nil { // (the page said)
				for i := range z.inputAt {
					z.inputAt[i] = float32(at.GetIndex(i).ToNumber())
				}
				return
			}
		}
	}
	if e, host := z.editing(); e != nil && !(h != nil && h.Is(atom.Canvas)) {
		if x, y, ht, ok := z.caretPlace(host, e.ed.sel.EC, e.ed.sel.EO); ok {
			z.inputAt = [4]float32{x - z.scrollX, y - z.scrollY, 1, ht}
			return
		}
	}
	if h != nil {
		if r, ok := z.page.RectOf(h); ok {
			z.inputAt = [4]float32{r[0] - z.scrollX, r[1] - z.scrollY, r[2], r[3]}
		}
	}
}
