package web

// Custom highlights (CSS.highlights): the ranges scripts registered, by
// name, made text places for the page to paint as ::highlight(name) says.

import (
	_ "embed"
	"slices"
	"sort"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// scriptHighlights is their script.
//
//go:embed zscript_highlight.js
var scriptHighlights string

// customHighlight is a registered highlight. Its ranges are scripts'
// live ones, or copies of static ones.
type customHighlight struct {
	name     string
	priority int
	ranges   []*dom.Range
	// composing: it's what an input method's writing.
	composing bool
}

// highlightState is a document's highlights; gen counts their changes.
type highlightState struct {
	list []customHighlight
	has  map[*dom.Range]bool
	gen  int
}

// setHighlights makes list (in the order registered) the document's.
func (e *scriptEnv) setHighlights(list []customHighlight) {
	sort.SliceStable(list, func(i, j int) bool { return list[i].priority < list[j].priority })
	has := map[*dom.Range]bool{}
	for _, h := range list {
		for _, r := range h.ranges {
			has[r] = true
		}
	}
	e.hl.list, e.hl.has = list, has
	e.hl.gen++
	e.z.restyled()
}

// rangeMoved is told a script set range r.
func (e *scriptEnv) rangeMoved(r *dom.Range) {
	if r == e.ed.sel {
		e.ed.fromScript = true
		e.selectionChanged()
	}
	if e.hl.has[r] {
		e.hl.gen++
		e.z.restyled()
	}
}

// customHighlights gives the page the highlights, where they are in it.
func (z *Zero) customHighlights() {
	if z.page == nil {
		return
	}
	var list []customHighlight
	gen := z.target.gen
	if e := z.scriptsOn(); e != nil {
		list = e.hl.list
		if r := e.ed.comp; r != nil {
			list = append(list[:len(list):len(list)], customHighlight{ranges: []*dom.Range{r}, composing: true})
		}
		gen += e.hl.gen
	}
	if gen == z.page.HighlightGen {
		return
	}
	z.page.HighlightGen = gen
	list = append(list[:len(list):len(list)], customHighlight{ranges: z.target.ranges})
	var hs []layout.Highlight
	for i, h := range list {
		l := layout.Highlight{Name: h.name, Composing: h.composing, Target: i == len(list)-1}
		if rs := h.ranges; len(rs) > 0 && !h.composing {
			l.Holds = func(n *dom.Node) bool {
				return slices.ContainsFunc(rs, func(r *dom.Range) bool { return rangeHolds(r, n) })
			}
		}
		for _, r := range h.ranges {
			if r.SC == r.EC && r.SO == r.EO || !r.SC.Connected() || !r.EC.Connected() || r.SC.Doc() != z.cur.dom ||
				r.SO > dom.Length(r.SC) || r.EO > dom.Length(r.EC) {
				continue
			}
			a, ok1 := z.boundaryText(r.SC, r.SO, true)
			b, ok2 := z.boundaryText(r.EC, r.EO, false)
			if ok1 && ok2 && a.Before(b) {
				l.Ranges = append(l.Ranges, layout.TextRange{From: a, To: b})
			}
		}
		hs = append(hs, l)
	}
	z.page.SetHighlights(hs)
}

// rangeHolds says whether n is in r, whole.
func rangeHolds(r *dom.Range, n *dom.Node) bool {
	// child is the child of p that n is in, or is; nil if it isn't in p.
	child := func(p *dom.Node) *dom.Node {
		for x := n; x != nil; x = x.Parent {
			if x.Parent == p {
				return x
			}
		}
		return nil
	}
	if n.Contains(r.SC) || n.Contains(r.EC) || !r.SC.Connected() || !r.EC.Connected() {
		return false
	}
	if c := child(r.SC); c != nil {
		if dom.Index(c) < r.SO {
			return false
		}
	} else if !r.SC.Precedes(n) {
		return false
	}
	if c := child(r.EC); c != nil {
		return dom.Index(c) < r.EO
	}
	return n.Precedes(r.EC)
}

// selectionHolds says whether the selection has element n in it, whole.
func (z *Zero) selectionHolds(n *dom.Node) bool {
	if e := z.scriptsOn(); e != nil {
		return e.ed.sel != nil && rangeHolds(e.ed.sel, n)
	}
	a, b, ok := z.page.TextEnds(z.page.Selected)
	return ok && a.Precedes(n) && n.Precedes(b)
}
