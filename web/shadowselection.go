package web

import (
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// A selection with an end in a shadow tree. Scripts' Range is in one tree,
// so when the ends are in two it's collapsed, at the later one; where the
// selection really is (ed.composed) is what's highlighted, and what
// getComposedRanges tells.

// composeSel has ed.composed follow a selection just made.
func (e *scriptEnv) composeSel() {
	r := e.ed.sel
	e.ed.composed, e.ed.unback = nil, false
	if r != nil && (r.SC.RootOf().IsShadowRoot() || r.EC.RootOf().IsShadowRoot()) {
		e.compose(r.SC, r.SO, r.EC, r.EO)
	}
}

func (e *scriptEnv) compose(sc *dom.Node, so int, ec *dom.Node, eo int) {
	c := dom.NewRange(sc)
	c.Composed = true
	c.Set(sc, so, ec, eo)
	e.ed.composed = c
}

// The ends of a range that a script sets.
const (
	bothEnds = iota
	startEnd
	endEnd
)

// setRange sets range r for a script, that set the end said; the
// selection's composed range has its other end stay where it is, unless
// it's on the wrong side of it.
func (e *scriptEnv) setRange(r *dom.Range, sc *dom.Node, so int, ec *dom.Node, eo int, end int) {
	if r == e.ed.sel {
		c, was := *r, *r
		if e.ed.composed != nil {
			c = *e.ed.composed
		}
		r.Set(sc, so, ec, eo)
		e.composeSel()
		switch end {
		case startEnd:
			c.SC, c.SO = sc, so
			if o, ok := dom.ComposedOrder(sc, so, was.EC, was.EO); !ok || o > 0 {
				c.EC, c.EO = sc, so
			}
		case endEnd:
			c.EC, c.EO = ec, eo
			if o, ok := dom.ComposedOrder(was.SC, was.SO, ec, eo); !ok || o > 0 {
				c.SC, c.SO = ec, eo
			}
		}
		if end != bothEnds && (c.SC != sc || c.SO != so || c.EC != ec || c.EO != eo) {
			e.compose(c.SC, c.SO, c.EC, c.EO)
		}
		e.ed.back, e.ed.unback = false, true
	}
	r.Set(sc, so, ec, eo)
	e.rangeMoved(r)
}

// composedSel is the selection across trees, nil if it's all in the
// document's own (or gone).
func (e *scriptEnv) composedSel() *dom.Range {
	if c := e.ed.composed; e.ed.sel != nil && c != nil && c.SC.Connected() && c.EC.Connected() {
		return c
	}
	return nil
}

// acrossTrees is the text of the selection, if r is it and its ends are in
// different trees.
func (e *scriptEnv) acrossTrees(r *dom.Range) (string, bool) {
	c := e.composedSel()
	if c == nil || r != e.ed.sel || c.SC == r.SC && c.SO == r.SO && c.EC == r.EC && c.EO == r.EO {
		return "", false
	}
	z := e.z
	z.scriptLayout()
	if z.page == nil {
		return "", true
	}
	a, ok1 := z.boundaryText(c.SC, c.SO, true)
	b, ok2 := z.boundaryText(c.EC, c.EO, false)
	if !ok1 || !ok2 || !a.Before(b) {
		return "", true
	}
	return z.page.Text(layout.TextRange{From: a, To: b}), true
}

func (e *scriptEnv) setupShadowSelection() {
	vm, host := e.vm, e.hostObj
	// selComposed() is [start, offset, end, offset] of the selection, with
	// an end in a shadow tree (undefined: it has none).
	host.SetOperation("selComposed", 0, func(js.Call) js.Value {
		if c := e.composedSel(); c != nil {
			return vm.ToValue([]any{e.wrap(c.SC), c.SO, e.wrap(c.EC), c.EO})
		}
		return js.Undefined
	})
	// selCompose(start, offset, end, offset): it's across trees, as selSet
	// was told of it.
	host.SetOperation("selCompose", 4, func(c js.Call) js.Value {
		a, b := e.nodeOf(c.Arg(0)), e.nodeOf(c.Arg(2))
		if a != nil && b != nil {
			e.compose(a, int(c.Arg(1).ToInteger()), b, int(c.Arg(3).ToInteger()))
			e.selectionChanged()
		}
		return js.Undefined
	})
	// pointOrder(a, offset, b, offset): -1, 0 or 1, in any trees.
	host.SetOperation("pointOrder", 4, func(c js.Call) js.Value {
		a, b := e.nodeOf(c.Arg(0)), e.nodeOf(c.Arg(2))
		if a == nil || b == nil {
			return js.Int(0)
		}
		o, _ := dom.ComposedOrder(a, int(c.Arg(1).ToInteger()), b, int(c.Arg(3).ToInteger()))
		return js.Int(o)
	})
}
