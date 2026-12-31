package web

import (
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// getComputedStyle(element, "::pseudo").

// noPseudo is a second argument that's no pseudo-element: nothing has a
// value.
const noPseudo = "\x00"

// pseudoArg is getComputedStyle's second argument: "" for the element's
// own style, a pseudo-element ("before", or a view transition's as
// dom.PseudoElement's Selector has it), or noPseudo.
func pseudoArg(s string) string {
	if !strings.HasPrefix(s, ":") {
		return ""
	}
	p, ok := parsePseudo(s)
	if !ok {
		return noPseudo
	}
	return p
}

func parsePseudo(s string) (string, bool) {
	cs, err := css.ParseSelectorString(s)
	if err != nil || len(cs) != 1 || strings.TrimRight(s, " \t\r\n\f") != s && strings.Count(s, "(") <= strings.Count(s, ")") {
		return "", false
	}
	c := cs[0]
	if len(c.Compounds) != 1 || c.Pseudo == "" || c.Lead != 0 {
		return "", false
	}
	if cp := c.Compounds[0]; cp.Tag != "" || cp.Any || len(cp.Simple) > 0 {
		return "", false
	}
	if a := c.PT; a.Any && c.Pseudo != "scroll-button" || len(a.Classes) > 0 || a.Only {
		return "", false // (a script names one)
	}
	if strings.HasPrefix(c.Pseudo, "view-transition") {
		return (&dom.PseudoElement{Name: c.Pseudo, Arg: c.PT.Name}).Selector(), true
	}
	if c.Pseudo == "highlight" {
		return "highlight(" + c.PT.Name + ")", true
	}
	if c.Pseudo == "part" || c.Pseudo == "slotted" {
		return "", false // (elements, of a shadow tree)
	}
	if c.Pseudo == "picker" {
		return "picker(select)", true
	}
	if c.PartState != nil {
		return "", false
	}
	if c.Pseudo == "scroll-button" {
		return "scroll-button(" + c.PT.Name + ")", true
	}
	return c.Pseudo, true
}

// pseudoStyle is the style of cs's pseudo-element, and its box if it has
// one.
func (cs *computedStyle) pseudoStyle() (*style.Style, *layout.Box) {
	z := cs.e.envOf(cs.n).z
	z.scriptStyled()
	c := style.Of(cs.n)
	if c == nil || cs.pseudo == noPseudo || z.cur == nil {
		return nil, nil
	}
	name, vt := strings.CutPrefix(cs.pseudo, "::")
	if !vt {
		if name == "scroll-button()" { // (*: the first there is)
			name = "scroll-button(up)"
		}
		if name == "column::scroll-marker" {
			return nil, nil // (there's one for each column)
		}
		s := c.GeneratedStyle(name)
		if strings.HasPrefix(name, "scroll-") {
			if z.page == nil {
				return s, nil
			}
			if name == "scroll-marker" && !z.grouped(cs.n) {
				return nil, nil
			}
			b := z.page.PartBox(partNode(cs.n, name))
			if b != nil && b.Kind == layout.Inline {
				b = nil
			}
			return s, b
		}
		if !slices.Contains(generatedNames[:], name) && name != "picker(select)" && name != "details-content" || name == "marker" || z.page == nil {
			return s, nil
		}
		if name == "picker(select)" || name == "details-content" {
			if p := dom.Inner(cs.n); p != nil {
				return s, z.page.BoxOf(p)
			}
			return s, nil
		}
		if name == "backdrop" {
			if c.Backdrop == nil {
				return s, nil // (it isn't in the top layer)
			}
			return c.Backdrop, z.page.Backdrop(cs.n)
		}
		b := z.page.BoxOf(cs.n)
		for p := cs.n; b == nil && p != nil && style.Of(p) != nil && style.Of(p).Display.Kind == style.DisplayContents; {
			p = dom.FlatParentElement(p) // (its boxes are in what it's in)
			b = z.page.BoxOf(p)
		}
		if b != nil {
			for _, k := range b.Children {
				if k.Pseudo == name && (k.Node == nil || k.Node == cs.n) && (k.Kind == layout.Block || k.Kind == layout.Atomic) {
					return s, k
				}
			}
		}
		return s, nil
	}
	if n := z.vtNode(cs.n, cs.pseudo); n != nil && style.Of(n) != nil {
		if pg, _, _ := z.vtPage(); pg != nil {
			return style.Of(n).Style, pg.BoxOf(n)
		}
		return style.Of(n).Style, nil
	}
	// Not there: as the sheets would have it.
	name, arg, _ := strings.Cut(strings.TrimSuffix(name, ")"), "(")
	parent, s := cs.n, c.Style
	for _, p := range []string{"view-transition", "view-transition-group", "view-transition-image-pair", name} {
		a := arg
		if p == "view-transition" {
			a = ""
		}
		parent = dom.NewPseudo(parent, &dom.PseudoElement{Of: cs.n, Name: p, Arg: a})
		s = z.cur.styler.PseudoStyle(parent, s)
		if p == name {
			break
		}
	}
	return s, nil
}

func (cs *computedStyle) pseudoValue(prop string) string {
	switch prop {
	case "width", "height", "inline-size", "block-size", "min-width", "min-height", "margin-left", "margin-right", "top", "right", "bottom", "left":
		if slices.Contains(generatedNames[:], cs.pseudo) || strings.HasPrefix(cs.pseudo, "scroll-") || cs.pseudo == "picker(select)" || cs.pseudo == "details-content" {
			cs.e.rect(cs.n) // (laid out)
		}
	}
	s, b := cs.pseudoStyle()
	if s == nil {
		return ""
	}
	if strings.HasPrefix(prop, "--") {
		v, _ := s.Custom.Get(prop)
		return strings.TrimSpace(css.Serialize(v))
	}
	prop = style.Physical(prop, s.LogicalDir())
	if b != nil && b.Pseudo != "backdrop" && b.AnchorStyle() != nil {
		s = b.AnchorStyle() // (its anchor functions as they came out)
	}
	var w, h, cw, ch float32
	if b != nil && s.Display.Kind != style.DisplayNone {
		w, h, cw, ch = layout.Sizes(b)
		switch v := float32(0); prop {
		case "width", "height":
			if prop == "width" {
				v = w
			} else {
				v = h
			}
			if s.BoxSizing != "border-box" {
				v = map[string]float32{"width": cw, "height": ch}[prop]
			}
			return px32(max(0, v) / s.EffectiveZoom())
		case "top", "right", "bottom", "left":
			if pg := cs.e.envOf(cs.n).z.page; b.Pseudo == "backdrop" && pg != nil {
				v = map[string]float32{"top": b.Y - b.M[0], "left": b.X - b.M[3], "right": pg.W - b.X - b.W - b.M[1], "bottom": pg.H - b.Y - b.H - b.M[2]}[prop]
				return px32(v / s.EffectiveZoom())
			}
		case "margin-top", "margin-right", "margin-bottom", "margin-left":
			// (what auto came to)
			i := map[string]int{"margin-top": 0, "margin-right": 1, "margin-bottom": 2, "margin-left": 3}[prop]
			if s.Margin[i].IsAuto() {
				return px32(b.M[i] / s.EffectiveZoom())
			}
		}
	}
	v, _ := style.ValueIn(s, prop, w, h, b != nil)
	if c := style.Of(cs.n); v == "auto" && (prop == "min-width" || prop == "min-height") &&
		!(b != nil && c != nil && style.FlexOrGrid(c.Style) && s.Position != "absolute" && s.Position != "fixed") {
		return "0px"
	}
	if v == "" {
		v, _ = style.ShorthandValue(prop, s.LogicalDir(), cs.value)
	}
	return v
}

// pseudoSelector is pseudo-element s (KeyframeEffect's pseudoElement) as
// it reads back.
func pseudoSelector(s string) (string, bool) {
	p, ok := parsePseudo(s)
	if !ok {
		return "", false
	}
	return "::" + strings.TrimPrefix(p, "::"), true
}
