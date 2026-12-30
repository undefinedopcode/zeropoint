package style

import (
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// What a style goes by besides its document. A window being resized
// changes the viewport's size at each step, and most elements' styles
// have nothing of it: only those that do are computed again. The same for
// what's in a container that has another size.

// sight is what a style went by.
type sight uint8

const (
	sawView      sight = 1 << iota // the viewport's size
	sawContainer                   // a container's size (or that it has none)
	inheritsOwn                    // a property that's not inherited, its parent's by the inherit keyword
)

// GoesByView says whether any of s's values (or which it has) goes by the
// viewport's size.
func (s *Style) GoesByView() bool { return s.saw&sawView != 0 }

// sees notes that what's being computed goes by what.
func (st *Styler) sees(what sight) {
	if st.seeing {
		st.saw |= what
	} else {
		st.sawLoose |= what
	}
}

// viewSeer is sees(sawView), for units.
func (st *Styler) viewSeer() func() {
	if st.seesView == nil {
		st.seesView = func() { st.sees(sawView) }
	}
	return st.seesView
}

// seesFor notes, till what it returns is called, what's gone by in saw,
// and gives it to put.
func (st *Styler) seesFor(put func(sight)) (done func()) {
	was, saw := st.seeing, st.saw
	st.seeing, st.saw = true, 0
	return func() {
		put(st.saw)
		st.seeing, st.saw = was, saw
	}
}

// seesApart is seesFor a style of n that isn't kept as n's own (an
// animation's keyframe): whoever has it makes it again when n's restyled.
func (st *Styler) seesApart(n *dom.Node) (done func()) {
	return st.seesFor(func(saw sight) {
		if saw &= sawView | sawContainer; saw == 0 || n == nil {
			return
		}
		if st.apart == nil {
			st.apart = map[*dom.Node]sight{}
		}
		st.apart[n] |= saw
	})
}

// marksWhatSaw marks for restyling what went by any of what in in, and
// says whether there was any.
func (st *Styler) marksWhatSaw(in *dom.Node, what sight) (any bool) {
	in.WalkShadow(func(n *dom.Node) bool {
		if c := Of(n); c != nil && c.Style.saw&what != 0 || st.apart[n]&what != 0 {
			n.MarkStyle(false)
			any = true
		}
		return true
	})
	return any
}

// viewMoved marks for restyling what in doc the viewport's new size can
// change, and is false if it can be anything.
func (st *Styler) viewMoved(doc *dom.Document) bool {
	if st.sawLoose&sawView != 0 {
		st.regRoot = nil // (registered properties' initial values)
		return false
	}
	flipped := st.flipped
	var cs []cand
	for _, r := range flipped {
		if r.tree != nil || r.scope != nil || r.sel.Pseudo == "slotted" || r.sel.Pseudo == "part" {
			return false
		}
		cs = append(cs, cand{r.sel, ancestors(r.sel)})
	}
	for n := range st.apart {
		if !n.Connected() {
			delete(st.apart, n)
		}
	}
	st.marksWhatSaw(doc.Root, sawView)
	if len(cs) > 0 {
		markMatched(doc, candsOf(cs), nil, nil)
	}
	return true
}

// onlySize says whether a and b differ in the viewport's size only.
func onlySize(a, b css.Env) bool {
	a.Width, a.Height = b.Width, b.Height
	return a == b
}

// cands are selectors by their subject's key.
type cands struct {
	tags, ids, classes map[string][]cand
	any                []cand // (keyless: tried on every element)
}

func candsOf(cs []cand) *cands {
	x := &cands{tags: map[string][]cand{}, ids: map[string][]cand{}, classes: map[string][]cand{}}
	for _, c := range cs {
		switch k := c.sel.Key(); {
		case k == "":
			x.any = append(x.any, c) // *, [attr], :root, :hover…
		case k[0] == '#':
			k = dom.LowerASCII(k[1:]) // (in quirks mode any case will do)
			x.ids[k] = append(x.ids[k], c)
		case k[0] == '.':
			k = dom.LowerASCII(k[1:])
			x.classes[k] = append(x.classes[k], c)
		default:
			k = dom.LowerASCII(k)
			x.tags[k] = append(x.tags[k], c)
		}
	}
	return x
}

func (x *cands) none() bool { return len(x.tags)+len(x.ids)+len(x.classes)+len(x.any) == 0 }

// markMatched marks for restyling the elements of doc that any of cs
// matches, or that also says are. each, if set, is given every element.
func markMatched(doc *dom.Document, cs *cands, each func(*dom.Node), also func(*dom.Node) bool) {
	none := cs.none() && also == nil
	// Walked with what's above each element in a filter (as Compute
	// does), so that a rule needing an ancestor none has is passed by
	// without matching up the tree.
	var f ancFilter
	// (Matching is far cheaper than styling: only what a rule matches is
	// restyled, not all its key could.)
	matches := func(n *dom.Node, cs []cand) bool {
		return slices.ContainsFunc(cs, func(c cand) bool {
			for _, h := range c.anc {
				if !f.has(h) {
					return false
				}
			}
			return c.sel.Matches(n)
		})
	}
	hit := func(n *dom.Node) bool {
		if matches(n, cs.tags[dom.LowerASCII(n.Tag)]) || matches(n, cs.any) || also != nil && also(n) {
			return true
		}
		if len(cs.ids) > 0 {
			if id := n.ID(); id != "" && matches(n, cs.ids[dom.LowerASCII(id)]) {
				return true
			}
		}
		if len(cs.classes) > 0 {
			for _, c := range n.Classes() {
				if matches(n, cs.classes[dom.LowerASCII(c)]) {
					return true
				}
			}
		}
		return false
	}
	var walk func(p *dom.Node)
	visit := func(n *dom.Node) {
		if n.Type != dom.ElementNode {
			walk(n)
			return
		}
		if each != nil {
			each(n)
		}
		if none {
			walk(n)
			return
		}
		if hit(n) {
			n.MarkStyle(false)
		}
		f.push(n, 1)
		walk(n)
		f.push(n, -1)
	}
	walk = func(p *dom.Node) {
		for k := p.FirstChild; k != nil; k = k.Next {
			visit(k)
		}
		if sr := p.Shadow(); sr != nil {
			walk(sr)
		}
	}
	walk(doc.Root)
}
