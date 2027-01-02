package layout

import (
	"reflect"
	"slices"
	"strings"

	"golang.org/x/net/html/atom"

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
	for _, c := range changes {
		if (c.Old.Perspective > 0) != (c.New.Perspective > 0) {
			defer pg.Eyes()
			break
		}
	}
	// Elements may share a style: what changes is an element's.
	swap := map[swapKey]*style.Style{}
	deco := false
	var svgs map[*dom.Node]bool // those to draw again
	var inlays style.Inlays
	type how struct{ painted, deco bool } // whether only painting differs, and how text's decorated
	pairs := map[[2]*style.Style]how{}    // (many elements share theirs)
	apart := func(a, b *style.Style) how {
		h, ok := pairs[[2]*style.Style{a, b}]
		if !ok {
			if h.painted = paintOnly(a, b); h.painted {
				h.deco = !reflect.DeepEqual(a.TextDecoration, b.TextDecoration) || a.Color != b.Color || !reflect.DeepEqual(a.Font, b.Font)
			}
			pairs[[2]*style.Style{a, b}] = h
		}
		return h
	}
	for _, c := range changes {
		if c.Node.Namespace == "svg" && c.Node.Pseudo == nil && (c.Node.Redraw || !unchanged(c)) {
			c.Node.Redraw = false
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
		if pg.relettered(c) {
			return false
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
		if c.Old.AuthorBox != c.New.AuthorBox && controlled(c.Node) {
			return false
		}
		moved := holding(c.Old.Style) == holding(c.New.Style) && inlays.PaintedApart(c.Old, c.New) // (by a script)
		if !c.New.Extras.Same(c.Old.Extras) {
			return false
		}
		if !moved {
			h := apart(c.Old.Style, c.New.Style)
			if !h.painted {
				return false
			}
			deco = deco || h.deco
		}
		swap[swapKey{c.Node, c.Old.Style}] = c.New.Style
		for _, p := range [][2]*style.Style{{c.Old.Before, c.New.Before}, {c.Old.After, c.New.After}, {c.Old.Marker, c.New.Marker},
			{c.Old.Check, c.New.Check}, {c.Old.Icon, c.New.Icon}} {
			if (p[0] == nil) != (p[1] == nil) {
				return false
			}
			if p[0] != nil {
				if !apart(p[0], p[1]).painted || !reflect.DeepEqual(p[0].Content, p[1].Content) {
					return false
				}
				k := swapKey{nil, p[0]}
				if p[0] == c.Old.Marker {
					k.n = c.Node // (items' markers share theirs)
				}
				swap[k] = p[1]
			}
		}
	}
	for _, c := range changes {
		for _, b := range pg.styledBy(c.Node) {
			// (Vertical text's boxes have styles made of their elements',
			// and cells the borders of what's round them.)
			if upright(b) || c.Old.BorderCollapse && c.Old.Border != c.New.Border && inTable(b) {
				return false
			}
		}
	}
	// What's transformed takes its place where it's moved to: in the page,
	// and what scrolls it.
	var moved []*Box
	edge := false
	for _, c := range changes {
		if len(c.Old.Transforms) == 0 && len(c.New.Transforms) == 0 {
			continue
		}
		for _, b := range pg.styledBy(c.Node) {
			moved = append(moved, b)
			edge = edge || pg.atEdge(b)
		}
	}
	if len(moved) > 0 {
		defer func() {
			for _, b := range moved {
				edge = edge || pg.atEdge(b)
				for a := b; a != nil; a = a.Parent {
					delete(pg.ranges, a)
					delete(pg.reaches, a)
				}
			}
			if edge && pg.Paged == nil {
				pg.measure()
			}
		}()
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
			l, c := layered(b)
			z := zOf(b)
			defer func() {
				l2, c2 := layered(b)
				if swapped && b.Kind == Inline && l != l2 {
					unlayered(b)
				}
				if swapped && (l != l2 || c != c2 || z != zOf(b)) {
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
		if swapped {
			for _, ln := range b.Lines {
				for i := range ln.Frags {
					if f := &ln.Frags[i]; f.extra && f.Box.Node == nil && f.look == nil && f.Box.Parent == b {
						f.Box.Style = b.Style // (what's cut short ends as b's text is)
					}
				}
			}
		}
		return swapped
	}
	if !pg.nodes {
		pg.restyleAll(step, deco)
		return true
	}
	// Only the restyled elements' boxes change (and the anonymous
	// wrappers in them), and those of what's generated in them: found by
	// element, not in the whole tree (an animation's step restyles one
	// element of thousands).
	var down func(b *Box)
	down = func(b *Box) {
		for _, k := range b.Children {
			if step(k, true) {
				down(k)
			}
		}
	}
	var whole func(b *Box, swapped bool)
	whole = func(b *Box, swapped bool) {
		swapped = step(b, swapped)
		for _, k := range b.Children {
			whole(k, swapped)
		}
	}
	var decos []*Box // that have text whose decorations may have changed
	for _, c := range changes {
		for _, b := range pg.styledBy(c.Node) {
			if step(b, false) {
				down(b)
			}
		}
		generates := c.Props == nil && (c.Old.Before != nil || c.Old.After != nil || c.Old.Marker != nil ||
			c.Old.Check != nil || c.Old.Icon != nil)
		if generates {
			for _, b := range pg.generatedIn(c.Node) {
				if c.New.Marker != nil && remark(b, markerStyle(c.New.Style, c.New.Marker)) {
					pg.restyled(b)
					continue
				}
				whole(b, false)
			}
		}
		if deco && (decorates(c.Old.Style) || decorates(c.New.Style)) || generates &&
			(decorates(c.Old.Before) || decorates(c.New.Before) || decorates(c.Old.After) || decorates(c.New.After)) {
			if h := pg.holder(c.Node); h != nil {
				decos = append(decos, h)
			}
		}
	}
	redecorate(decos)
	if pg.check {
		pg.checkRestyled(swap)
	}
	return true
}

// restyleAll is Restyle's going through all the boxes, where elements
// don't have theirs noted.
func (pg *Page) restyleAll(step func(b *Box, parentSwapped bool) bool, deco bool) {
	ds := decorations{}
	var walk func(b *Box, parentSwapped bool)
	walk = func(b *Box, parentSwapped bool) {
		swapped := step(b, parentSwapped)
		if b.Pseudo == "marker" && b.Node != nil {
			if c := style.Of(b.Node); c != nil && c.Marker != nil && c.Direction == "rtl" {
				remark(b, markerStyle(c.Style, c.Marker)) // (it has one of its own)
				pg.restyled(b)
				return
			}
		}
		if b.Marker != nil {
			walk(b.Marker, false)
		}
		if deco && b.Kind == Text {
			b.Deco = ds.of(b)
		}
		for _, k := range b.Children {
			walk(k, swapped)
		}
	}
	walk(pg.Root, false)
}

// decorates says whether style s decorates its text.
func decorates(s *style.Style) bool { return s != nil && !s.TextDecoration.None() }

// undecorated says whether n, styled s, is an atomic inline: what decorates
// the text it's in doesn't decorate its own. (Controls and images said to be
// display: inline are laid out as inline-blocks, and are decorated.)
func undecorated(n *dom.Node, s *style.Style) bool {
	if k := s.Display.Kind; !s.Display.InlineLevel() || s.Display.Inlined || k == style.DisplayInline && n.Is(atom.Img) {
		return false
	} else {
		return k != style.DisplayInline && k != style.DisplayRuby || n.Is(atom.Input) || n.Is(atom.Fieldset)
	}
}

// decorations are those of the text in elements, by element.
type decorations map[*dom.Node][]Deco

// in is the decorations of text in n (as builder.make has them): its own,
// and those of what it's in.
func (ds decorations) in(n *dom.Node) []Deco {
	if n == nil {
		return nil
	}
	if d, ok := ds[n]; ok {
		return d
	}
	var d []Deco
	switch c, _ := n.Style.(*style.Computed); {
	case c == nil:
	case c.Display.Kind == style.DisplayContents:
		d = ds.in(dom.FlatParentElement(n))
	default:
		s := c.Style
		if !undecorated(n, s) && !s.OutOfFlow() && s.Float == "none" {
			d = ds.in(dom.FlatParentElement(n))
		}
		if decorates(s) {
			d = append(d[:len(d):len(d)], decoOf(s, s.Font.Size))
		}
	}
	ds[n] = d
	return d
}

// of is text box t's.
func (ds decorations) of(t *Box) []Deco {
	if t.Node != nil {
		return ds.in(dom.FlatParentElement(t.Node))
	}
	p := t.Parent
	for p != nil && p.Node == nil {
		p = p.Parent
	}
	switch {
	case p == nil || p.Pseudo == "marker":
		return nil
	case p.Pseudo != "" && decorates(p.Style):
		d := ds.in(p.Node)
		return append(d[:len(d):len(d)], decoOf(p.Style, p.Style.Font.Size))
	}
	return ds.in(p.Node)
}

// redecorate gives the text in boxes the decorations it has now.
func redecorate(boxes []*Box) {
	if len(boxes) == 0 {
		return
	}
	in := make(map[*Box]bool, len(boxes))
	for _, b := range boxes {
		in[b] = true
	}
	ds := decorations{}
	var walk func(b *Box)
	walk = func(b *Box) {
		if b.Kind == Text {
			b.Deco = ds.of(b)
		}
		for _, k := range b.Children {
			walk(k)
		}
	}
next:
	for b := range in {
		for p := b.Parent; p != nil; p = p.Parent {
			if in[p] {
				continue next // (done with it)
			}
		}
		walk(b)
	}
}

// remark gives the marker b is, or holds, style s; false if there's none.
func remark(b *Box, s *style.Style) (is bool) {
	is = b.Pseudo == "marker"
	if is {
		b.Style = s
	}
	for _, k := range b.Children {
		if is && k.Kind != Text { // (an image)
			ns := *k.Style
			ns.Inherited = s.Inherited
			k.Style = &ns
		} else if is {
			k.Style = s
		} else if remark(k, s) {
			return true
		}
	}
	return is
}

// generatedIn are the boxes of n's ::before, ::after and ::marker.
func (pg *Page) generatedIn(n *dom.Node) []*Box {
	h := pg.holder(n)
	if h == nil {
		return nil
	}
	var out []*Box
	asked := pg.index.asked // (there's no map of these to go to instead)
	pg.inside(h, func(b *Box) bool {
		if b.Node == n {
			if b.Pseudo != "" {
				out = append(out, b)
			}
			if b.Marker != nil {
				out = append(out, b.Marker)
			}
		}
		return false
	})
	pg.index.asked = asked
	return out
}

// checkRestyled checks that no box was left with a style swap has
// another for, nor text with decorations other than those round it.
func (pg *Page) checkRestyled(swap map[swapKey]*style.Style) {
	last := func(k swapKey) bool { // (nor what's swapped for something again)
		_, again := swap[swapKey{k.n, swap[k]}]
		return !again
	}
	ds := decorations{}
	var walk func(b *Box)
	walk = func(b *Box) {
		if k := boxKey(b); swap[k] != nil && swap[k] != k.s && last(k) {
			mismatch("Restyle", b, "its old style", "another")
		}
		if b.Marker != nil {
			walk(b.Marker)
		}
		if b.Kind == Text && b.Parent.Kind != Text {
			if d := ds.of(b); !slices.Equal(b.Deco, d) {
				mismatch("Restyle's decorations", b.Parent, b.Deco, d)
			}
		}
		for _, k := range b.Children {
			walk(k)
		}
	}
	walk(pg.Root)
}

// inTable says whether b is a table, or a part of one.
func inTable(b *Box) bool {
	k := dk(b)
	return b.tg != nil || b.coll != nil || isRowGroup(k) || k == style.DisplayTableRow || k == style.DisplayTableCell || isColumn(k)
}

// upright says whether b is in vertical text.
func upright(b *Box) bool {
	for ; b != nil; b = b.Parent {
		if b.vwrap || b.vstyle != nil || b.vprin != nil {
			return true
		}
	}
	return false
}

// unchanged says whether c came to the style there was (a rule reached
// the element, and gave it nothing new).
func unchanged(c style.Change) bool {
	if c.Props != nil {
		return len(c.Props) == 0
	}
	return style.Alike(c.Old.Style, c.New.Style)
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

// boxKey is whose style a box has: its element's (a text box, that of
// what it's in, its slot if it has one), or a pseudo-element's (nil: theirs aren't
// shared, but for markers', which are their items').
func boxKey(b *Box) swapKey {
	for p := b; p != nil && (p.Node == nil || p.Pseudo != ""); p = p.Parent {
		if p.Pseudo == "marker" {
			return swapKey{p.Node, b.Style}
		} else if p.Pseudo != "" {
			break
		}
	}
	switch {
	case b.Pseudo != "" || b.Node == nil:
		return swapKey{nil, b.Style}
	case b.Node.Type == dom.TextNode:
		return swapKey{dom.FlatParentElement(b.Node), b.Style}
	}
	return swapKey{b.Node, b.Style}
}

// controlled says whether n is a control, whose look is the browser's till
// the page gives it a box of its own.
func controlled(n *dom.Node) bool {
	return n.Is(atom.Button) || n.Is(atom.Input) || n.Is(atom.Select) || n.Is(atom.Textarea) || n.Pseudo != nil || isGauge(n)
}

// paintOnly says whether two styles differ only in what painting reads.
func paintOnly(a, b *style.Style) bool {
	return a == b || style.LooksApart(a, b) || paintOnlyPlain(a, b)
}

// paintOnlyPlain is paintOnly by comparing all there is to them.
func paintOnlyPlain(a, b *style.Style) bool {
	x, y := *a, *b
	for _, s := range []*style.Style{&x, &y} {
		s.Custom = nil
		s.Color, s.FillColor, s.TextShadow = style.Color{}, nil, nil
		s.TextStroke, s.TextStrokeColor, s.Emphasis.Color = 0, nil, nil
		s.TextUnderlineOffset, s.TextUnderlinePosition = style.Length{}, ""
		if !shuts(s) {
			s.Visibility = ""
		}
		s.Cursor, s.CursorImages, s.CursorPics, s.PointerEvents = "", "", nil, ""
		s.AccentColor, s.CaretColor = nil, nil
		s.Background, s.BoxShadow, s.Outline, s.OutlineOffset = style.Background{}, nil, style.BorderSide{}, 0
		s.TextDecoration = style.TextDecoration{}
		s.Opacity, s.ZIndex, s.ZAuto, s.Raised, s.AuthorBox = 0, 0, false, false, false
		// Holding what's fixed inside, or not, counts (transforms,
		// filters).
		s.ZIndex = holding(s)
		s.Offset = nil
		s.Transforms, s.Transform, s.Translate, s.Rotate, s.Scale, s.TransformOwn, s.Individual = nil, nil, nil, nil, nil, 0, [3]*style.TransformFn{}
		s.TransformOriginX, s.TransformOriginY, s.TransformOrigin = style.Length{}, style.Length{}, nil
		s.TransformOriginZ, s.Perspective, s.PerspectiveOrigin, s.Preserve3D, s.BackfaceHidden, s.TransformBox = 0, 0, nil, false, false, ""
		if s.HasRules() { // (its gaps are noted for them)
			s.Rules = &style.GapRules{Row: style.GapRule{Style: []style.Repeat[string]{}}}
		} else {
			s.Rules = nil
		}
		s.ScrollMargin, s.ScrollPadding, s.SnapType, s.SnapAlign, s.SnapStop = [4]float32{}, [4]style.Length{}, style.SnapType{}, [2]string{}, false
		s.Filters, s.Filter, s.BackdropFilter, s.Backdrops = nil, nil, nil, nil
		s.SVGOwn = nil
		s.ClipRect, s.ClipShape, s.ClipPath, s.Clip, s.Mask = nil, nil, nil, nil, nil
		s.Motion = style.Motion{}
		s.PlainBorder()
		s.ForgetCurrentColors()
		for i := range s.Border {
			s.Border[i].Color = style.Color{}
			if s.Border[i].Style != "none" && s.Border[i].Style != "hidden" {
				s.Border[i].Style = "solid" // the width counts, not how it's drawn
			}
		}
		if s.Outside == nil { // (which may go by them)
			for i := range s.Radius {
				s.Radius[i] = [2]style.Length{}
			}
			s.SquareCorners()
		}
	}
	return style.Alike(&x, &y)
}

// paintProps says whether styles a and b, differing only in props, differ
// only in what painting reads (as paintOnly), and whether in a text
// decoration's look.
func paintProps(props []string, a, b *style.Style) (deco, ok bool) {
	for _, p := range props {
		switch {
		case paintProp[p]:
		case strings.HasPrefix(p, "column-rule"), strings.HasPrefix(p, "row-rule"), p == "rule-overlap":
		case strings.HasPrefix(p, "background-"), strings.HasPrefix(p, "mask"), strings.HasPrefix(p, "outline-"):
		case strings.HasPrefix(p, "border-") && (strings.HasSuffix(p, "-color") || strings.HasSuffix(p, "-radius") && a.Outside == nil && b.Outside == nil):
		case p == "border-shape":
		case strings.HasPrefix(p, "corner-") && strings.HasSuffix(p, "-shape") && a.Outside == nil && b.Outside == nil:
		case strings.HasPrefix(p, "text-decoration"), strings.HasPrefix(p, "-webkit-text-stroke"), p == "-webkit-text-fill-color":
			deco = true
		default:
			return false, false
		}
		if p == "color" {
			deco = true
		}
	}
	// Having a transform, a filter or rules in gaps or not counts (paintOnly).
	if holding(a) != holding(b) || shuts(a) != shuts(b) || a.HasRules() != b.HasRules() {
		return false, false
	}
	return deco, true
}

// shuts says whether what's styled s, a table's row or column, takes no
// room.
func shuts(s *style.Style) bool {
	return s.Visibility == "collapse" && rowish(s.Display.Kind)
}

// paintProp are the properties (besides those paintProps takes by
// prefix) paintOnly leaves out.
var paintProp = map[string]bool{
	"color": true, "fill": true, "text-shadow": true, "text-emphasis-color": true, "text-underline-offset": true, "text-underline-position": true,
	"visibility": true, "cursor": true, "pointer-events": true, "accent-color": true, "caret-color": true,
	"box-shadow": true, "outline-offset": true, "opacity": true, "z-index": true,
	"transform": true, "translate": true, "rotate": true, "scale": true, "transform-origin": true, "perspective": true, "perspective-origin": true, "transform-style": true, "backface-visibility": true, "transform-box": true,
	"offset-path": true, "offset-distance": true, "offset-rotate": true, "offset-position": true, "offset-anchor": true,
	"filter": true, "backdrop-filter": true, "clip-path": true, "clip": true,
}
