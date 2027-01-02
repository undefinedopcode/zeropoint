package style

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// What scripts move things with are a few properties in the style
// attribute, of their own for each element, over what the rules give many
// alike. Those few that nothing else in a style goes by are put in a copy
// of what the rules alone give, which is shared as any style is.

// loneProps are those properties: each is computed last, from its value
// alone, and sets nothing another is computed from.
var loneProps = map[string]bool{"transform": true, "translate": true, "rotate": true, "scale": true, "opacity": true, "z-index": true,
	"top": true, "right": true, "bottom": true, "left": true,
	"width": true, "height": true, "min-width": true, "min-height": true, "max-width": true, "max-height": true,
	"margin-top": true, "margin-right": true, "margin-bottom": true, "margin-left": true}

// loneValue says whether v goes by nothing but itself: no units of fonts,
// views or containers, and no functions of what's about it.
func loneValue(v []css.Token) bool {
	for _, t := range v {
		switch t.Kind {
		case css.Dimension:
			switch strings.ToLower(t.Unit) {
			case "px", "deg", "rad", "turn":
			default:
				return false
			}
		case css.Function:
			switch f := strings.ToLower(t.Value); f {
			case "calc", "min", "max", "clamp":
			default:
				if _, ok := transformArgs[f]; !ok {
					return false
				}
			}
		}
	}
	return true
}

// inlined is the style of n, es its declarations, made from what its rules
// alone give (base), if all its own are as above; else nil.
func (st *Styler) inlined(n *dom.Node, es []entry, parent *Style, parentEl *Computed, root bool) (s, base *Style) {
	if root || st.forcing || st.only != nil || st.pseudoName != "" || n.Pseudo != nil || n.Namespace != "" {
		return nil, nil
	}
	rules := len(es)
	for rules > 0 && es[rules-1].own {
		rules--
	}
	if rules == len(es) {
		return nil, nil
	}
	for i := range es[:rules] {
		if es[i].own || es[i].d.important {
			return nil, nil
		}
	}
	for i := rules; i < len(es); i++ {
		d := es[i].d
		if !es[i].inline || d.important || d.pending || d.perEl || d.logical || strings.HasPrefix(d.name, "--") {
			return nil, nil
		}
		for _, l := range d.ltr {
			if !loneProps[l.name] || isWide(kw(l.value)) || !loneValue(l.value) {
				return nil, nil
			}
		}
	}
	if _, ok := st.shareKeyOf(n, es[:rules], parent, root); !ok {
		return nil, nil
	}
	seen := st.seesFor(func(saw sight) { base.saw |= saw })
	base = st.ruled(n, es[:rules], parent, parentEl, root)
	seen()
	if base.EffectiveZoom() != 1 || base.PositionTryFallbacks != "none" {
		return nil, nil
	}
	s = new(Style)
	*s = *base
	c := &computer{s: s, parent: parent, u: units{scale: float64(st.env.Scale), zoom: 1, em: float64(s.Font.Size), el: n}}
	moved := false
	for i := rules; i < len(es); i++ {
		c.base = es[i].base
		for _, l := range es[i].d.ltr {
			if !props[l.name].apply(c, l.value) {
				return nil, nil
			}
			switch l.name {
			case "transform", "translate", "rotate", "scale":
				moved = true
			}
		}
	}
	if moved {
		c.transformValues()
	}
	return s, base
}

// Inlays compares styles made by inlined, each of whose bases many have.
type Inlays struct {
	a, b *Style // the last two bases compared
	same bool
}

// PaintedApart says whether a and b are known to be alike but for
// transform, translate, rotate, scale, opacity and z-index.
func (m *Inlays) PaintedApart(a, b *Computed) bool {
	if a.inlaid[0] == nil || b.inlaid[0] == nil || a.inlaid[1] != a.Style || b.inlaid[1] != b.Style {
		return false
	}
	x, y := a.Style, b.Style
	if x.Width != y.Width || x.Height != y.Height || x.Inset != y.Inset || x.Margin != y.Margin || x.SVGSized != y.SVGSized ||
		x.MinWidth != y.MinWidth || x.MinHeight != y.MinHeight || x.MaxWidth != y.MaxWidth || x.MaxHeight != y.MaxHeight {
		return false
	}
	if p, q := a.inlaid[0], b.inlaid[0]; m.a != p || m.b != q {
		m.a, m.b, m.same = p, q, Alike(p, q)
	}
	return m.same
}
