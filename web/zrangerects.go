package web

import (
	"math"
	"slices"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// inView is z's page as it's scrolled now, for asking where n shows (nil:
// there's none). The page is laid out.
func (e *scriptEnv) inView(n *dom.Node) *layout.View {
	z := e.z
	if z.page == nil {
		return nil
	}
	pg := e.layoutOf(n)
	if pg == nil {
		pg = z.page
	}
	return z.page.View(pg, z.scrollX, z.scrollY, z.viewed.h)
}

// viewRect is n's border box in its window's view, as it's drawn
// (getBoundingClientRect).
func (e *scriptEnv) viewRect(n *dom.Node) ([4]float32, bool) {
	if o := e.envOf(n); o != e {
		return o.viewRect(n)
	}
	r, ok := e.rect(n)
	if !ok && n.Namespace == "svg" {
		return e.svgRect(n)
	}
	if !ok {
		return r, false
	}
	if v := e.inView(n); v != nil {
		if _, all, ok := e.inlineBounds(v, n); ok {
			return all, true
		}
		if at, ok := v.Rect(n); ok {
			return at, true
		}
	}
	return r, true
}

// svgRect is viewRect for a part of an <svg>: its box as it's drawn.
func (e *scriptEnv) svgRect(n *dom.Node) ([4]float32, bool) {
	if n.Parent == nil || !svgRendered(n.Tag) {
		return [4]float32{}, false
	}
	shown := false
	for p := n; p != nil; p = p.Parent {
		if c := style.Of(p); c == nil || c.Display.Kind == style.DisplayNone {
			return [4]float32{}, false
		}
		if p.Namespace != "svg" || !svgRendered(p.Tag) || !svgChosen(p) {
			return [4]float32{}, false
		}
		if _, ok := e.rect(p); ok && isSVGTag(p, "svg") {
			shown = true
			break
		}
	}
	box := e.svgBBox(n)
	if !shown || box.empty() {
		return [4]float32{}, shown
	}
	m, b := e.svgCTM(n, true), emptyBounds()
	for _, p := range [4]icon.Point{{X: box[0], Y: box[1]}, {X: box[2], Y: box[1]}, {X: box[0], Y: box[3]}, {X: box[2], Y: box[3]}} {
		q := m.Apply(p)
		b.add(q.X, q.Y)
	}
	return [4]float32{float32(b[0]), float32(b[1]), float32(b[2] - b[0]), float32(b[3] - b[1])}, true
}

// clientRects are element n's boxes in the viewport, one for each piece
// of an inline one, or of one in columns (getClientRects).
func (e *scriptEnv) clientRects(n *dom.Node) [][4]float32 {
	if o := e.envOf(n); o != e {
		return o.clientRects(n)
	}
	r, ok := e.viewRect(n)
	if !ok {
		return nil
	}
	out := [][4]float32{r}
	if c := style.Of(n); c != nil && c.Display.Kind != style.DisplayInline && c.Display.Kind != style.DisplayRuby {
		if v := e.inView(n); v != nil { // (one for each column it's in)
			if rs := v.Boxes(n); len(rs) > 1 {
				out = rs
			}
		}
	} else if c != nil {
		if v := e.inView(n); v != nil {
			if rs := v.Boxes(n); len(rs) > 1 {
				out = rs
			}
			if len(out) <= 64 && culled(n, c.Style) {
				if rs := e.inlineRects(v, n, nil); len(rs) > 0 {
					out = rs
				}
			}
		}
	}
	return out
}

// culled says whether inline n's box is no box of its own in Blink:
// nothing of it shows but what's in it, all in its font and on its
// baseline. Its rectangles are then those of what's in it.
func culled(n *dom.Node, s *style.Style) bool {
	if s.Display.Kind != style.DisplayInline && s.Display.Kind != style.DisplayRuby ||
		s.Position != "" && s.Position != "static" || s.Opacity != 1 || len(s.Filters) > 0 || len(s.ClipPath) > 0 ||
		len(s.BoxShadow) > 0 || s.Outlined() || !s.Background.Color.Invisible() || len(s.Background.Layers) > 0 || len(s.Mask) > 0 ||
		s.ViewTransitionName != "" && s.ViewTransitionName != "none" || s.AnchorName != "" && s.AnchorName != "none" {
		return false
	}
	for i := range 4 {
		if s.Border[i].Width != 0 || s.Padding[i] != (style.Length{}) || s.Margin[i] != (style.Length{}) {
			return false
		}
	}
	// alike says whether what's in it, inline, leaves it culled.
	alike := func(in *style.Style) bool {
		return sameFont(&in.Font, &s.Font) && (in.VerticalAlign == (style.VerticalAlign{}) || in.VerticalAlign.Keyword == "baseline") &&
			in.Margin[1] == (style.Length{}) && in.Margin[3] == (style.Length{})
	}
	if c := style.Of(n); c != nil && c.Style == s {
		for _, p := range []*style.Style{c.Before, c.After} {
			if p != nil && p.Display.Kind != style.DisplayNone && !p.OutOfFlow() && (p.Display.Kind != style.DisplayInline || !alike(p)) {
				return false
			}
		}
	}
	for c := n.FirstChild; c != nil; c = c.Next {
		cs := style.Of(c)
		if c.Type != dom.ElementNode || cs == nil || cs.Display.Kind == style.DisplayNone || cs.OutOfFlow() || cs.Float != "" && cs.Float != "none" || c.Tag == "br" {
			continue
		}
		switch cs.Display.Kind {
		case style.DisplayInline, style.DisplayRuby, style.DisplayContents:
			if !alike(cs.Style) || atomicInline(c) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// inlineBounds is where the first of culled inline n's rectangles is, and
// what's round all of them; ok false if it isn't culled, or nothing in it has
// a box that's otherwise than n's is.
func (e *scriptEnv) inlineBounds(v *layout.View, n *dom.Node) (first, all [4]float32, ok bool) {
	var apart func(n *dom.Node) bool // (in n, which may be culled)
	apart = func(n *dom.Node) bool {
		for c := n.FirstChild; c != nil; c = c.Next {
			if c.Type != dom.ElementNode || c.Tag == "br" {
				continue
			}
			s := style.Of(c)
			if s == nil || s.Display.Kind == style.DisplayNone || s.OutOfFlow() {
				continue
			}
			if !culled(c, s.Style) || apart(c) {
				return true
			}
		}
		return false
	}
	c := style.Of(n)
	if c == nil || n.FirstElement() == nil && c.Before == nil && c.After == nil || !culled(n, c.Style) || c.Before == nil && c.After == nil && !apart(n) {
		return
	}
	rs := e.inlineRects(v, n, nil)
	if len(rs) == 0 {
		return
	}
	return rs[0], around(rs, false), true
}

// around is what's round rs: the empty ones left out, if any isn't; or with
// them, but for those with neither width nor height.
func around(rs [][4]float32, empty bool) [4]float32 {
	all := rs[0]
	for _, r := range rs[1:] {
		if !empty && (all[2] <= 0 || all[3] <= 0) || all[2] <= 0 && all[3] <= 0 {
			all = r
		} else if empty && (r[2] > 0 || r[3] > 0) || r[2] > 0 && r[3] > 0 {
			x0, y0 := min(all[0], r[0]), min(all[1], r[1])
			all = [4]float32{x0, y0, max(all[0]+all[2], r[0]+r[2]) - x0, max(all[1]+all[3], r[1]+r[3]) - y0}
		}
	}
	return all
}

// inlineSize is how large inline n is, by all its pieces, empty ones too
// (offsetWidth and offsetHeight).
func (e *scriptEnv) inlineSize(v *layout.View, n *dom.Node) (w, h float32, ok bool) {
	rs := v.Boxes(n)
	if _, _, ok := e.inlineBounds(v, n); ok {
		rs = e.inlineRects(v, n, nil)
	}
	if len(rs) == 0 {
		return 0, 0, false
	}
	r := around(rs, true)
	return r[2], r[3], true
}

// sameFont says whether text in a and b sits on a line alike.
func sameFont(a, b *style.Font) bool {
	return a.Size == b.Size && slices.Equal(a.Families, b.Families) // (bold and italic too)
}

// atomicInline says whether n is a thing on a line that text can't be in.
func atomicInline(n *dom.Node) bool {
	switch n.Tag {
	case "img", "svg", "canvas", "video", "audio", "iframe", "object", "embed", "input", "textarea", "select", "button", "meter", "progress", "math":
		return true
	}
	return false
}

// inlineRects adds to out the rectangles of what's in inline n, which is
// culled.
func (e *scriptEnv) inlineRects(v *layout.View, n *dom.Node, out [][4]float32) [][4]float32 {
	if c := style.Of(n); c != nil && c.Before != nil {
		out = append(out, v.Generated(n, "before")...)
	}
	for c := n.FirstChild; c != nil; c = c.Next {
		if c.Type == dom.TextNode {
			out = append(out, v.Text(c, 0, math.MaxInt32)...)
			continue
		}
		cs := style.Of(c)
		if c.Type != dom.ElementNode || cs == nil || cs.Display.Kind == style.DisplayNone || cs.OutOfFlow() || cs.Float != "" && cs.Float != "none" || c.Tag == "rt" {
			continue
		}
		if cs.Display.Kind == style.DisplayContents || c.Tag != "br" && c.FirstChild != nil && culled(c, cs.Style) {
			out = e.inlineRects(v, c, out)
			continue
		}
		out = append(out, v.Boxes(c)...)
	}
	if c := style.Of(n); c != nil && c.After != nil {
		out = append(out, v.Generated(n, "after")...)
	}
	return out
}

// rangeRects are a range's rectangles in the viewport (Range's
// getClientRects): the boxes of the elements wholly in it (whose parents
// aren't), and of its text.
func (e *scriptEnv) rangeRects(r *dom.Range) [][4]float32 {
	if o := e.envOf(r.SC); o != e {
		return o.rangeRects(r)
	}
	e.z.scriptLayout()
	if e.z.page == nil {
		return nil
	}
	v := e.z.page.View(e.z.page, e.z.scrollX, e.z.scrollY, e.z.viewed.h)
	text := func(n *dom.Node, a, b int) [][4]float32 {
		if p := n.Parent; p != nil && p.Namespace == "svg" {
			return e.svgTextRects(n, a, b)
		}
		return v.Text(n, a, b)
	}
	if r.SC == r.EC && r.SC.Type == dom.TextNode {
		return text(r.SC, r.SO, r.EO)
	}
	if r.SC == r.EC && r.SO == r.EO {
		return nil
	}
	var out [][4]float32
	// The nodes in the range, in order: start is the first at or after
	// its start, end the first after its end.
	child := func(n *dom.Node, i int) *dom.Node {
		c := n.FirstChild
		for ; c != nil && i > 0; i-- {
			c = c.Next
		}
		return c
	}
	after := func(n *dom.Node) *dom.Node { // (what's next that isn't in n)
		for ; n != nil; n = n.Parent {
			if n.Next != nil {
				return n.Next
			}
		}
		return nil
	}
	start, end := r.SC, r.EC
	if start.FirstChild != nil || start.Type == dom.ElementNode {
		if start = child(r.SC, r.SO); start == nil {
			start = after(r.SC)
		}
	}
	if end.Type != dom.TextNode {
		if end = child(r.EC, r.EO); end == nil {
			end = after(r.EC)
		}
	}
	holds := func(n *dom.Node) bool { // (the range's end is in n)
		for p := r.EC; p != nil; p = p.Parent {
			if p == n {
				return true
			}
		}
		return false
	}
	var whole *dom.Node // the element wholly in it that we're in
	in := func(n *dom.Node) bool {
		for p := n.Parent; p != nil; p = p.Parent {
			if p == whole {
				return true
			}
		}
		return false
	}
	for n := start; n != nil && (n != end || n == r.EC); {
		switch n.Type {
		case dom.TextNode:
			a, b := 0, dom.Length(n)
			if n == r.SC {
				a = r.SO
			}
			if n == r.EC {
				b = r.EO
			}
			if a < b || n == r.SC || n == r.EC {
				out = append(out, text(n, a, b)...)
			}
		case dom.ElementNode:
			if (whole == nil || !in(n)) && !holds(n) {
				// (one with no box of its own leaves it to those in it)
				if c := style.Of(n); c == nil || c.Display.Kind != style.DisplayContents {
					whole = n
				}
				out = append(out, e.clientRects(n)...)
			}
		}
		if n == r.EC && n.Type == dom.TextNode {
			break
		}
		if n.FirstChild != nil {
			n = n.FirstChild
		} else {
			n = after(n)
		}
	}
	return out
}

// paddingEdge is the left and top of n's padding box in its window's
// view, for offsetX.
func (e *scriptEnv) paddingEdge(n *dom.Node) (at [2]float64, ok bool) {
	r, ok := e.viewRect(n)
	if !ok {
		return at, false
	}
	at = [2]float64{float64(r[0]), float64(r[1])}
	if pg := e.envOf(n).layoutOf(n); pg != nil {
		if b := pg.BoxOf(n); b != nil {
			if b.Kind == layout.Inline {
				// (text's is from the block it's in, as Chrome has it)
				for p := dom.FlatParentElement(n); p != nil; p = dom.FlatParentElement(p) {
					if pb := pg.BoxOf(p); pb != nil && pb.Kind != layout.Inline {
						if r, ok := e.viewRect(p); ok {
							at = [2]float64{float64(r[0]), float64(r[1])}
						}
						break
					}
				}
			}
			w := layout.Borders(b)
			at[0], at[1] = at[0]+float64(w[3]), at[1]+float64(w[0])
		}
	}
	return at, true
}

// edgeOf is paddingEdge, for eventKinds (which layout's own events refer
// to: set in init, or it'd be a cycle).
var edgeOf func(*scriptEnv, *dom.Node) ([2]float64, bool)

// localOf is a place in the view as it is in n's padding box, if n is (in)
// something transformed; layerAt is where n's layer (in Chrome's sense: that
// of what's round it that is placed, or drawn apart) is in the page.
var (
	localOf func(e *scriptEnv, n *dom.Node, x, y float64) ([2]float64, bool)
	layerAt func(*scriptEnv, *dom.Node) ([2]float64, bool)
)

func init() {
	edgeOf = (*scriptEnv).paddingEdge
	localOf = func(e *scriptEnv, n *dom.Node, x, y float64) (at [2]float64, ok bool) {
		e = e.envOf(n)
		if e.z.page == nil {
			return at, false
		}
		at[0], at[1], ok = e.inView(n).Local(n, x, y)
		return at, ok
	}
	layerAt = func(e *scriptEnv, n *dom.Node) (at [2]float64, ok bool) {
		e = e.envOf(n)
		if _, ok := e.viewRect(n); !ok {
			return at, false
		}
		l := e.inView(n).LayerOf(n)
		if l == nil {
			return at, true
		}
		if b := e.inView(n).BoxOf(l); b != nil && b.Kind == layout.Inline { // (the block's it's in)
			for l = dom.FlatParentElement(l); l != nil; l = dom.FlatParentElement(l) {
				if b := e.inView(n).BoxOf(l); b != nil && b.Kind != layout.Inline {
					break
				}
			}
		}
		if l == nil {
			return at, true
		}
		r, ok := e.viewRect(l)
		return [2]float64{float64(r[0] + e.z.viewX()), float64(r[1] + e.z.scrollY)}, ok
	}
}

// inLayer is a mouse event's layerX (axis 0) or layerY.
func inLayer(axis int) func(*scriptEnv, *jsEvent) any {
	return func(e *scriptEnv, x *jsEvent) any {
		at := evNum(x, [2]string{"clientX", "clientY"}[axis])
		if k := [2]string{"pageX", "pageY"}[axis]; x.init[k] != nil {
			at = evNum(x, k)
		}
		if n, ok := seenTarget(x).(*dom.Node); ok && n != nil && n.Type == dom.ElementNode {
			if l, ok := layerAt(e, n); ok {
				at -= l[axis]
			}
		}
		return max(math.MinInt32, min(math.Floor(at), math.MaxInt32))
	}
}

// inTarget is a mouse event's offsetX (axis 0) or offsetY: where it is in
// its target's padding box.
func inTarget(axis int) func(*scriptEnv, *jsEvent) any {
	return func(e *scriptEnv, x *jsEvent) any {
		if x.init[placelessKey] != nil {
			return 0.0
		}
		at := evNum(x, [2]string{"clientX", "clientY"}[axis])
		if n, ok := seenTarget(x).(*dom.Node); ok && n != nil && n.Type == dom.ElementNode {
			if in, ok := localOf(e, n, evNum(x, "clientX"), evNum(x, "clientY")); ok {
				at = float64(float32(in[axis]))
			} else if edge, ok := edgeOf(e, n); ok {
				at = float64(float32(at) - float32(edge[axis]))
			}
		}
		if wholePlaces(x) {
			return math.Round(at)
		}
		return at
	}
}
