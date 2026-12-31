package style

import (
	"slices"
	"sort"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"golang.org/x/net/html/atom"
)

// Pseudo-elements with nodes of their own (dom.PseudoElement): a view
// transition's.

// matchedPseudo is matched for n, a pseudo-element's node.
func (st *Styler) matchedPseudo(n *dom.Node) []entry {
	p := n.Pseudo
	st.pt, st.ptn = p, n
	name := p.Name
	if p.Col > 0 {
		name = "column::" + name
	}
	es := st.matched(p.Of, name)
	st.pt, st.ptn = nil, nil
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
	c := &Computed{el: n, st: st}
	seen := st.seesFor(func(saw sight) { c.Style.saw |= saw })
	c.Style = st.compute(n, st.matched(n, ""), parent, false)
	seen()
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
	defer st.seesApart(n)()
	return st.compute(n, st.matched(n, ""), parent, false)
}

// GeneratedStyle is the style of n's pseudo-element name (::before…),
// whether or not it makes a box.
func (c *Computed) GeneratedStyle(name string) *Style {
	defer c.st.seesApart(c.el)()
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
	case "checkmark":
		if c.Check != nil {
			return c.Check
		}
	case "backdrop":
		if c.Backdrop != nil {
			return c.Backdrop
		}
	case "picker-icon":
		if c.Icon != nil {
			return c.Icon
		}
	case "details-content":
		if p := dom.Inner(c.el); p != nil && Of(p) != nil && dom.IsDetailsContent(p) {
			return Of(p).Style
		}
	case "picker(select)":
		if p := pickerOf(c.el); p != nil && Of(p) != nil {
			return Of(p).Style
		}
		if c.el.Is(atom.Select) && dom.ListBox(c.el) {
			return c.st.compute(c.el, nil, c.Style, false)
		}
		p := dom.NewPseudo(c.el, &dom.PseudoElement{Of: c.el, Name: "picker", Arg: "select"})
		return c.st.compute(p, c.st.matched(p, ""), c.Style, false)
	}
	if strings.HasPrefix(name, "scroll-") {
		return c.st.carouselStyle(c.el, name, c.Style)
	}
	if highlightPseudo(name) {
		h := c.Highlight(name, c.Style.Color, nil)
		if h == nil {
			return c.st.compute(c.el, nil, c.Style, false)
		}
		return h.Style
	}
	defer c.st.originIn(c.Style)()
	s := c.st.computePseudo(c.el, name, c.st.matched(c.el, name), c.Style)
	itemized(s, c.Style, name)
	if (name == "before" || name == "after") && s.Content == nil {
		s.ContentNone = true
	}
	return s
}

// highlightPseudo says name is a highlight's pseudo-element:
// "selection", "highlight(name)"…
func highlightPseudo(name string) bool {
	switch name {
	case "selection", "target-text", "search-text", "spelling-error", "grammar-error":
		return true
	}
	return strings.HasPrefix(name, "highlight(")
}

// HighlightStyle is a highlight pseudo-element's style, and what of it
// is given: by the element's rules, or inherited from its parent's (as
// highlights inherit, whatever the property).
type HighlightStyle struct {
	*Style
	Color, Background, Decoration, Shadow, Emphasis bool
}

// HighlightCache keeps highlight styles (while no style changes).
type HighlightCache map[highlightKey]*HighlightStyle

type highlightKey struct {
	n     *dom.Node
	name  string
	below Color
}

// Highlight is c's highlight pseudo-element name's style ("selection",
// "highlight(foo)"…), nil if no rule gives it any. below is the colour
// of the text as it is under it, which is its currentcolor.
func (c *Computed) Highlight(name string, below Color, cache HighlightCache) *HighlightStyle {
	if c.el == nil || c.st == nil {
		return nil
	}
	k := highlightKey{c.el, name, below}
	if h, ok := cache[k]; ok {
		return h
	}
	var up *HighlightStyle
	if p := c.el.ParentElement(); p != nil {
		if pc := Of(p); pc != nil {
			up = pc.Highlight(name, below, cache)
		}
	}
	h := c.highlight(name, below, up)
	if cache != nil {
		cache[k] = h
	}
	return h
}

func (c *Computed) highlight(name string, below Color, up *HighlightStyle) *HighlightStyle {
	st, pseudo := c.st, name
	if base, arg, ok := strings.Cut(strings.TrimSuffix(name, ")"), "("); ok {
		pseudo = base
		old := st.pt
		st.pt = &dom.PseudoElement{Of: c.el, Name: base, Arg: arg}
		defer func() { st.pt = old }()
	}
	defer st.seesFor(func(saw sight) { c.Style.saw |= saw })()
	// Highlights take only what doesn't move the text.
	var keep []entry
	var own HighlightStyle
	defer st.originIn(c.Style)()
	for _, e := range st.matched(c.el, pseudo) {
		n := e.d.name
		if n == "background-color" || n == "color" {
			if v := e.d.value; len(v) == 1 && v[0].Kind == css.Ident && strings.EqualFold(v[0].Value, "revert") {
				// (to the browser's own: as if nothing was said)
				keep = slices.DeleteFunc(keep, func(k entry) bool { return k.d.name == n })
				if n == "color" {
					own.Color = false
				} else {
					own.Background = false
				}
				continue
			}
		}
		switch {
		case n == "color":
			own.Color = true
		case n == "background-color", n == "background":
			own.Background = true
		case n == "text-shadow":
			own.Shadow = true
		case strings.HasPrefix(n, "text-decoration"):
			own.Decoration = true
		case strings.HasPrefix(n, "text-emphasis-color"), n == "text-emphasis":
			own.Emphasis = true
		case n == "fill", n == "stroke", strings.HasPrefix(n, "text-underline"), strings.HasPrefix(n, "text-emphasis"),
			strings.HasPrefix(n, "stroke-"), strings.HasPrefix(n, "--"):
		default:
			continue
		}
		keep = append(keep, e)
	}
	if len(keep) == 0 && up == nil {
		return nil
	}
	parent := c.Style
	if up != nil && up.Color && !own.Color {
		below = up.Style.Color // (currentcolor is the highlight's)
	}
	if parent.Color != below {
		p := *c.Style
		p.Color = below
		parent = &p
	}
	own.Style = st.compute(c.el, keep, parent, false)
	if up != nil {
		s := own.Style
		if !own.Background {
			s.Background = up.Style.Background
		}
		if !own.Decoration {
			s.TextDecoration = up.Style.TextDecoration
		}
		if !own.Shadow {
			s.TextShadow = up.Style.TextShadow
		}
		if !own.Emphasis {
			s.Emphasis.Color = up.Style.Emphasis.Color
		}
		own.Emphasis = own.Emphasis || up.Emphasis
		own.Color = own.Color || up.Color
		own.Background = own.Background || up.Background
		own.Decoration = own.Decoration || up.Decoration
		own.Shadow = own.Shadow || up.Shadow
	}
	return &own
}

// Initial is the style with every property at its initial value.
func (st *Styler) Initial() *Style { return st.initial }

// SetKeyframes gives the styler an engine-made @keyframes rule.
func (st *Styler) SetKeyframes(k css.Keyframes) { st.Keyframes[k.Name] = k }

// PseudoSays says whether the page has a rule giving n's pseudo-element
// name the property prop.
func (c *Computed) PseudoSays(name, prop string) bool {
	defer c.st.originIn(c.Style)()
	for _, e := range c.st.matched(c.el, name) {
		if e.origin != UA && e.d.name == prop {
			return true
		}
	}
	return false
}
