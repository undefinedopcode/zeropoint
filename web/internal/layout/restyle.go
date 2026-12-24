package layout

import (
	"reflect"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Restyle takes elements' new styles into the laid-out page, if they
// change only how it's painted (colours, backgrounds, shadows,
// decorations, opacity, transforms…): the boxes take the new styles, and
// it reports true. If any changes the layout, it changes nothing and
// reports false: lay the page out again.
func (pg *Page) Restyle(changes []style.Change) bool {
	if pg.Root == nil {
		return false
	}
	// Elements may share a style: what changes is an element's.
	swap := map[swapKey]*style.Style{}
	deco, pseudo := false, false
	var svgs map[*dom.Node]bool // those to draw again
	for _, c := range changes {
		if c.Node.Namespace == "svg" && c.Node.Pseudo == nil && !unchanged(c) {
			root, inner := pg.svgOf(c.Node)
			if root == nil {
				return false
			}
			if svgs == nil {
				svgs = map[*dom.Node]bool{}
			}
			if svgs[root] = true; inner {
				continue // (it has no box: it's in the picture)
			}
		}
		if c.Props != nil {
			// What changed is known: no comparing whole styles.
			d, ok := paintProps(c.Props, c.Old.Style, c.New.Style)
			if !ok {
				return false
			}
			swap[swapKey{c.Node, c.Old.Style}] = c.New.Style
			deco = deco || d
			continue
		}
		if !paintOnly(c.Old.Style, c.New.Style) {
			return false
		}
		swap[swapKey{c.Node, c.Old.Style}] = c.New.Style
		deco = deco || !reflect.DeepEqual(c.Old.TextDecoration, c.New.TextDecoration) ||
			c.Old.Color != c.New.Color || !reflect.DeepEqual(c.Old.Font, c.New.Font)
		for _, p := range [][2]*style.Style{{c.Old.Before, c.New.Before}, {c.Old.After, c.New.After}, {c.Old.Marker, c.New.Marker}} {
			if (p[0] == nil) != (p[1] == nil) {
				return false
			}
			if p[0] != nil {
				if !paintOnly(p[0], p[1]) || !reflect.DeepEqual(p[0].Content, p[1].Content) {
					return false
				}
				swap[swapKey{nil, p[0]}] = p[1]
				pseudo = true
			}
		}
	}
	defer func() {
		for n := range svgs {
			for _, b := range pg.styledBy(n) {
				if r := b.Replaced; r != nil {
					nr := *r
					nr.URL, b.svgRefs = inlineSVG(n, b.Style)
					b.Replaced = &nr
					pg.restyled(b)
				}
			}
		}
	}()
	// step gives b its element's new style; it reports whether b's
	// style changed.
	step := func(b *Box, parentSwapped bool) (swapped bool) {
		if b.Style != nil {
			l, c, z, fd := layer(b), makesContext(b), zOf(b), b.Kind == Inline && fades(b.Style)
			defer func() {
				if swapped && fd != (b.Kind == Inline && fades(b.Style)) {
					unlayered(b)
				}
				if swapped && (l != layer(b) || c != makesContext(b) || z != zOf(b) || fd != (b.Kind == Inline && fades(b.Style))) {
					pg.orders = nil // (it paints elsewhere in the order)
				}
			}()
		}
		// An element restyled more than once since the layout has a
		// chain of changes: its box takes the last.
		for k, i := boxKey(b), 0; i <= len(changes); i++ {
			s, ok := swap[k]
			if !ok || s == k.s {
				break
			}
			b.Style, swapped = s, true
			pg.restyled(b)
			k.s = s
		}
		if !swapped && parentSwapped && b.Anonymous && b.Pseudo == "" && b.Kind != Text && b.Parent != nil && b.Style != nil {
			// An anonymous wrapper inherits from its parent.
			ns := *b.Style
			ns.Inherited = b.Parent.Style.Inherited
			b.Style, swapped = &ns, true
			pg.restyled(b)
		}
		return swapped
	}
	if !deco && !pseudo {
		// Only the restyled elements' boxes change (and the anonymous
		// wrappers in them): those, found by element, not the whole tree
		// (an animation's step restyles one element of thousands).
		var down func(b *Box)
		down = func(b *Box) {
			for _, k := range b.Children {
				if step(k, true) {
					down(k)
				}
			}
		}
		for _, c := range changes {
			for _, b := range pg.styledBy(c.Node) {
				if step(b, false) {
					down(b)
				}
			}
		}
		return true
	}
	var walk func(b *Box, d []Deco, parentSwapped bool)
	walk = func(b *Box, d []Deco, parentSwapped bool) {
		swapped := step(b, parentSwapped)
		if b.Pseudo == "marker" {
			d = nil
		}
		if deco {
			if b.Kind == Text {
				b.Deco = d
			} else if b.Style != nil && (!b.Anonymous || b.Pseudo != "") {
				s := b.Style
				if b.Pseudo == "" && (b.Kind == Atomic || s.OutOfFlow() || s.Float != "none") {
					d = nil
				}
				if !s.TextDecoration.None() {
					d = append(d[:len(d):len(d)], decoOf(s.TextDecoration, s.Font.Size))
				}
			}
		}
		for _, k := range b.Children {
			walk(k, d, swapped)
		}
	}
	walk(pg.Root, nil, false)
	return true
}

// unchanged says whether c came to the style there was (a rule reached
// the element, and gave it nothing new).
func unchanged(c style.Change) bool {
	if c.Props != nil {
		return len(c.Props) == 0
	}
	return reflect.DeepEqual(c.Old.Style, c.New.Style)
}

// unlayered forgets whether there are layers in inline box b, and in
// those in it: what they hold is a layer if one of them fades it.
func unlayered(b *Box) {
	b.layers = 0
	for _, c := range b.Children {
		if c.Kind == Inline {
			unlayered(c)
		}
	}
}

// svgOf is the <svg> with a box that n, in it, is drawn in, and whether
// n's only drawn (not that <svg> itself). nil: n may be drawn elsewhere
// too, or has boxes in it.
func (pg *Page) svgOf(n *dom.Node) (root *dom.Node, inner bool) {
	for x := n; x != nil && x.Namespace == "svg"; x = x.Parent {
		if root = x; x.HasAttr("id") && x.Tag != "svg" {
			return nil, false // (something may refer to it)
		}
	}
	bs := pg.styledBy(root)
	if len(bs) == 0 || root.Tag != "svg" {
		return nil, false
	}
	for _, b := range bs {
		if b.Replaced == nil || len(b.Children) > 0 {
			return nil, false
		}
	}
	return root, n != root
}

type swapKey struct {
	n *dom.Node
	s *style.Style
}

// boxKey is whose style a box has: its element's (a text box, its
// parent's), or a pseudo-element's (nil: theirs aren't shared).
func boxKey(b *Box) swapKey {
	switch {
	case b.Pseudo != "" || b.Node == nil:
		return swapKey{nil, b.Style}
	case b.Node.Type == dom.TextNode:
		return swapKey{b.Node.Parent, b.Style}
	}
	return swapKey{b.Node, b.Style}
}

// transformed marks, in paintOnly's copies, a style with a transform or
// a filter.
var transformed = &style.Customs{}

// paintOnly says whether two styles differ only in what painting reads.
func paintOnly(a, b *style.Style) bool {
	if a == b {
		return true
	}
	x, y := *a, *b
	for _, s := range []*style.Style{&x, &y} {
		s.Custom = nil
		s.Color, s.FillColor, s.TextShadow = style.Color{}, nil, nil
		s.TextUnderlineOffset, s.TextUnderlinePosition = style.Length{}, ""
		s.Visibility, s.Cursor, s.PointerEvents = "", "", ""
		s.AccentColor, s.CaretColor = nil, nil
		s.Background, s.BoxShadow, s.Outline, s.OutlineOffset = style.Background{}, nil, style.BorderSide{}, 0
		s.TextDecoration = style.TextDecoration{}
		s.Opacity, s.ZIndex, s.ZAuto = 0, 0, false
		// Holding what's fixed inside, or not, counts (transforms,
		// filters).
		if HoldsFixed(s) {
			s.Custom = transformed
		}
		s.Transforms, s.Transform, s.Translate, s.Rotate, s.Scale, s.TransformOwn, s.Individual = nil, nil, nil, nil, nil, 0, [3]*style.TransformFn{}
		s.TransformOriginX, s.TransformOriginY, s.TransformOrigin = style.Length{}, style.Length{}, nil
		s.TransformOriginZ, s.Perspective, s.PerspectiveOrigin, s.Preserve3D, s.BackfaceHidden, s.TransformBox = 0, 0, nil, false, false, ""
		s.Multicol.Rule = style.BorderSide{}
		s.ScrollMargin, s.ScrollPadding, s.SnapType, s.SnapAlign, s.SnapStop = [4]float32{}, [4]style.Length{}, style.SnapType{}, [2]string{}, false
		s.Filters, s.Filter, s.BackdropFilter = nil, nil, nil
		s.ClipInset, s.ClipShape, s.ClipPath, s.Clip, s.Mask = nil, nil, nil, nil, nil
		s.Motion = style.Motion{}
		s.ForgetCurrentColors()
		for i := range s.Border {
			s.Border[i].Color = style.Color{}
			if s.Border[i].Style != "none" && s.Border[i].Style != "hidden" {
				s.Border[i].Style = "solid" // the width counts, not how it's drawn
			}
		}
		for i := range s.Radius {
			s.Radius[i] = [2]style.Length{}
		}
	}
	return reflect.DeepEqual(x, y)
}

// paintProps says whether styles a and b, differing only in props, differ
// only in what painting reads (as paintOnly), and whether in a text
// decoration's look.
func paintProps(props []string, a, b *style.Style) (deco, ok bool) {
	for _, p := range props {
		switch {
		case paintProp[p]:
		case strings.HasPrefix(p, "background-"), strings.HasPrefix(p, "mask"), strings.HasPrefix(p, "outline-"):
		case strings.HasPrefix(p, "border-") && (strings.HasSuffix(p, "-color") || strings.HasSuffix(p, "-radius")):
		case strings.HasPrefix(p, "text-decoration"):
			deco = true
		default:
			return false, false
		}
		if p == "color" {
			deco = true
		}
	}
	// Having a transform or a filter or not counts (paintOnly).
	if HoldsFixed(a) != HoldsFixed(b) {
		return false, false
	}
	return deco, true
}

// paintProp are the properties (besides those paintProps takes by
// prefix) paintOnly leaves out.
var paintProp = map[string]bool{
	"color": true, "fill": true, "text-shadow": true, "text-underline-offset": true, "text-underline-position": true,
	"visibility": true, "cursor": true, "pointer-events": true, "accent-color": true, "caret-color": true,
	"box-shadow": true, "outline-offset": true, "opacity": true, "z-index": true,
	"transform": true, "translate": true, "rotate": true, "scale": true, "transform-origin": true, "perspective": true, "perspective-origin": true, "transform-style": true, "backface-visibility": true, "transform-box": true,
	"column-rule-color": true, "column-rule-style": true, "column-rule-width": true,
	"filter": true, "backdrop-filter": true, "clip-path": true, "clip": true,
}
