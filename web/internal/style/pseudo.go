package style

import (
	"sort"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Pseudo-elements with nodes of their own (dom.PseudoElement): a view
// transition's.

// matchedPseudo is matched for p.
func (st *Styler) matchedPseudo(p *dom.PseudoElement) []entry {
	st.pt = p
	es := st.matched(p.Of, p.Name)
	st.pt = nil
	if p.UA == "" {
		return es
	}
	ds := st.prepare(css.ParseDecls(p.UA))
	for i := range ds {
		es = append(es, entry{d: &ds[i], origin: UA, rank: st.rank(UA, false), ctx: 1, layer: st.layerRank(-1, false, false),
			spec: css.Specificity{0, 1, 1}, order: 1 << 30})
	}
	sort.SliceStable(es, func(i, j int) bool { return less(&es[i], &es[j]) })
	return es
}

// StylePseudo styles pseudo-element node n as a child of parent (its
// parent's style), telling OnStyle.
func (st *Styler) StylePseudo(n *dom.Node, parent *Style) *Computed {
	old := Of(n)
	c := &Computed{Style: st.compute(n, st.matched(n, ""), parent, false), el: n, st: st}
	if st.OnStyle != nil {
		st.OnStyle(n, old, c)
	}
	n.Style = c
	n.Dirty &^= dom.StyleDirty | dom.ChildStyleDirty
	return c
}

// PseudoStyle is pseudo-element node n's style as a child of one styled
// parent, not kept.
func (st *Styler) PseudoStyle(n *dom.Node, parent *Style) *Style {
	return st.compute(n, st.matched(n, ""), parent, false)
}

// GeneratedStyle is the style of n's pseudo-element name (::before…),
// whether or not it makes a box.
func (c *Computed) GeneratedStyle(name string) *Style {
	switch name {
	case "before":
		if c.Before != nil {
			return c.Before
		}
	case "after":
		if c.After != nil {
			return c.After
		}
	case "marker":
		if c.Marker != nil {
			return c.Marker
		}
	}
	es := c.st.matched(c.el, name)
	switch name {
	case "selection", "highlight", "target-text", "search-text", "spelling-error", "grammar-error":
		// Highlights take only what doesn't move the text.
		var keep []entry
		for _, e := range es {
			switch n := e.d.name; {
			case n == "color", n == "background-color", n == "background", n == "text-shadow", n == "fill", n == "stroke",
				strings.HasPrefix(n, "text-decoration"), strings.HasPrefix(n, "text-underline"), strings.HasPrefix(n, "text-emphasis"),
				strings.HasPrefix(n, "-webkit-text-"), strings.HasPrefix(n, "stroke-"), strings.HasPrefix(n, "--"):
				keep = append(keep, e)
			}
		}
		es = keep
	}
	return c.st.compute(c.el, es, c.Style, false)
}

// Initial is the style with every property at its initial value.
func (st *Styler) Initial() *Style { return st.initial }

// SetKeyframes gives the styler an engine-made @keyframes rule.
func (st *Styler) SetKeyframes(k css.Keyframes) { st.Keyframes[k.Name] = k }
