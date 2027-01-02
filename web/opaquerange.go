package web

import (
	"strings"
	"unicode/utf16"
	"weak"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// OpaqueRange: a range of a text field's value (createValueRange), that
// follows what's done to it as a Range does a text's, till its field is
// taken out of the page or it's disconnected.

// opaqueRange is one; from and to are in UTF-16 units. gone: it's of
// nothing now.
type opaqueRange struct {
	n        *dom.Node
	from, to int
	gone     bool
}

// opaqueSet are a field's ranges, and its value and type as they have them.
type opaqueSet struct {
	text, typ string
	in        bool // it was in the page
	rs        []weak.Pointer[opaqueRange]
}

// opaqueKind is what type of field n is, "" if it has no ranges.
func opaqueKind(n *dom.Node) string {
	switch {
	case n.Is(atom.Textarea):
		return "textarea"
	case n.Is(atom.Input) && selectable(n):
		return inputType(n)
	}
	return ""
}

func (e *scriptEnv) newOpaque(n *dom.Node, from, to int) *opaqueRange {
	if e.opaque == nil {
		e.opaque = map[*dom.Node]*opaqueSet{}
	}
	e.opaqueEdited(n, nil)
	s := e.opaque[n]
	if s == nil {
		text, _, _ := e.fieldState(n)
		s = &opaqueSet{text: text, typ: opaqueKind(n), in: n.Connected()}
		e.opaque[n] = s
	}
	s.in = s.in || n.Connected()
	r := &opaqueRange{n: n, from: from, to: to}
	kept := s.rs[:0]
	for _, p := range s.rs { // (without those no script has any more)
		if p.Value() != nil {
			kept = append(kept, p)
		}
	}
	s.rs = append(kept, weak.Make(r))
	return r
}

// valueEdit is part of a text replaced: del units at at by ins.
type valueEdit struct{ at, del, ins int }

// opaqueEdited brings n's ranges up to date with its value: changed by ed,
// or (nil) given another, if it's another.
func (e *scriptEnv) opaqueEdited(n *dom.Node, ed *valueEdit) {
	s := e.opaque[n]
	if s == nil {
		return
	}
	if s.typ != opaqueKind(n) || s.in && !n.Connected() {
		e.opaqueGone(n)
		return
	}
	text, _, _ := e.fieldState(n)
	if ed == nil {
		if text == s.text {
			return
		}
		ed = &valueEdit{0, u16len(s.text), u16len(text)}
	}
	s.text = text
	move := func(x *int) {
		switch {
		case *x > ed.at+ed.del:
			*x += ed.ins - ed.del
		case *x > ed.at:
			*x = ed.at
		}
	}
	for _, p := range s.rs {
		if r := p.Value(); r != nil && !r.gone {
			move(&r.from)
			move(&r.to)
		}
	}
}

// opaqueGone has n's ranges be of nothing.
func (e *scriptEnv) opaqueGone(n *dom.Node) {
	if s := e.opaque[n]; s != nil {
		for _, p := range s.rs {
			if r := p.Value(); r != nil {
				r.from, r.to, r.gone = 0, 0, true
			}
		}
		delete(e.opaque, n)
	}
}

// opaqueLeft looks for fields with ranges among what was taken out of the page.
func (e *scriptEnv) opaqueLeft() {
	for n, s := range e.opaque {
		if s.in && !n.Connected() {
			e.opaqueGone(n)
		}
	}
}

// opaqueRects are where r's text shows: round all of it, and each piece of
// it, a line's each. With nothing in it, it's where a caret would be.
func (e *scriptEnv) opaqueRects(r *opaqueRange) (around [4]float32, pieces [][4]float32) {
	o := e.envOf(r.n)
	o.opaqueEdited(r.n, nil)
	if r.gone || !r.n.Connected() {
		return
	}
	if _, ok := o.viewRect(r.n); !ok { // (laid out, if it must be)
		return
	}
	pg := o.layoutOf(r.n)
	if pg == nil {
		return
	}
	b, z := pg.BoxOf(r.n), o.z
	if b == nil {
		return
	}
	view := pg.View(pg, z.scrollX, z.scrollY, z.viewed.h)
	m, ok := view.Affine(r.n)
	if !ok {
		return
	}
	ft, text := o.fieldText(z, r.n, b)
	units := func(i int) int { return u16ToRunes(text, i) }
	if r.n.Is(atom.Input) && strings.EqualFold(r.n.Attr("type"), "password") {
		v, _, _ := o.fieldState(r.n)
		units = func(i int) int { return u16ToRunes(v, i) }
	}
	from, to := units(r.from), units(r.to)
	at := z.scrolls[r.n]
	dx, dy := -at[0], -at[1]
	if r.n.Is(atom.Input) { // (in the middle of its box)
		_, ch := layout.ContentSize(b)
		_, h, _ := ft.Extent(z.laid.ts, text)
		dy += (ch - h) / 2
	}
	put := func(p [4]float32) [4]float32 {
		x, y := float64(p[0]+dx), float64(p[1]+dy)
		return [4]float32{float32(m[0]*x + m[2]*y + m[4]), float32(m[1]*x + m[3]*y + m[5]), p[2] * float32(m[0]), p[3] * float32(m[3])}
	}
	if from >= to {
		x, y, h := ft.Caret(z.laid.ts, text, to)
		return put([4]float32{x, y, 0, h}), nil
	}
	for i, p := range ft.Pieces(z.laid.ts, text, from, to) {
		p = put(p)
		pieces = append(pieces, p)
		if i == 0 {
			around = p
			continue
		}
		x0, y0 := min(around[0], p[0]), min(around[1], p[1])
		around = [4]float32{x0, y0, max(around[0]+around[2], p[0]+p[2]) - x0, max(around[1]+around[3], p[1]+p[3]) - y0}
	}
	return around, pieces
}

// diffEdit is what was done to was to make it now, caret (in runes of now,
// or -1) after it.
func diffEdit(was, now string, caret int) *valueEdit {
	old := []rune(was)
	a, b, put := textDiff(old, []rune(now), caret)
	return &valueEdit{u16len(string(old[:a])), u16len(string(old[a:b])), len(utf16.Encode(put))}
}

// setupOpaque gives zscript_ifaces.js its operations on ranges, each kept in
// its object: opaqueNew(object, field, from, to), which throws what Chrome
// does; opaqueOf(object) → whether it's one; opaqueAt(object, end);
// opaqueDrop(object); opaqueRects(object, all); opaqueField(object).
func (e *scriptEnv) setupOpaque(host *js.Object) {
	of := func(v js.Value) *opaqueRange {
		if o := v.Object(); o != nil {
			if r, ok := o.Embedded().(*opaqueRange); ok {
				return r
			}
		}
		panic(e.vm.TypeError("Illegal invocation"))
	}
	host.SetOperation("opaqueNew", 4, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(1))
		if n == nil || !n.Is(atom.Input) && !n.Is(atom.Textarea) {
			panic(e.vm.TypeError("Illegal invocation"))
		}
		fail := "Failed to execute 'createValueRange' on '" + map[bool]string{true: "HTMLInputElement", false: "HTMLTextAreaElement"}[n.Is(atom.Input)] + "': "
		if opaqueKind(n) == "" {
			panic(e.domErr("NotSupportedError", fail+"<input> element must be of a text field type: text, search, url, tel, or password."))
		}
		o := e.envOf(n)
		v, _, _ := o.fieldState(n)
		from, to := c.Arg(2).ToNumber(), c.Arg(3).ToNumber()
		if size := float64(u16len(v)); from > size || to > size {
			panic(e.domErr("IndexSizeError", fail+"Start or end offset exceeds value length."))
		}
		c.Arg(0).Object().Embed(o.newOpaque(n, int(from), int(max(from, to))))
		return js.Undefined
	})
	host.SetOperation("opaqueOf", 1, func(c js.Call) js.Value {
		if o := c.Arg(0).Object(); o != nil {
			_, ok := o.Embedded().(*opaqueRange)
			return js.Bool(ok)
		}
		return js.False
	})
	host.SetOperation("opaqueAt", 2, func(c js.Call) js.Value {
		r := of(c.Arg(0))
		e.envOf(r.n).opaqueEdited(r.n, nil)
		if c.Arg(1).Truthy() {
			return js.Int(r.to)
		}
		return js.Int(r.from)
	})
	host.SetOperation("opaqueField", 1, func(c js.Call) js.Value {
		if r := of(c.Arg(0)); !r.gone {
			return e.wrap(r.n)
		}
		return js.Null
	})
	host.SetOperation("opaqueDrop", 1, func(c js.Call) js.Value {
		r := of(c.Arg(0))
		r.from, r.to, r.gone = 0, 0, true
		return js.Undefined
	})
	host.SetOperation("opaqueRects", 2, func(c js.Call) js.Value {
		around, pieces := e.opaqueRects(of(c.Arg(0)))
		if c.Arg(1).Truthy() {
			return e.value(e.rectsOf(pieces))
		}
		return e.value(e.domRect(around[0], around[1], around[2], around[3]))
	})
}
