package web

import (
	"math"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// pieces are the page's text and inline boxes piece by piece, once the
// document's laid out as it is now (nil: it isn't shown).
func (e *scriptEnv) pieces() *layout.Pieces {
	z := e.z
	z.scriptLayout()
	if z.page == nil {
		return nil
	}
	if z.pieces == nil || z.piecesOf != z.page {
		z.pieces, z.piecesOf = z.page.Pieces(), z.page
	}
	return z.pieces
}

// moved is how far n is drawn in the view from its place in the document
// as laid out (rect): the window's scrolling, and that of the boxes it's
// in, and its (or theirs) being stuck or fixed. The page is laid out.
func (e *scriptEnv) moved(n *dom.Node) (dx, dy float32) {
	z := e.z
	if z.page == nil {
		return -z.scrollX, -z.scrollY
	}
	pg := e.layoutOf(n)
	if pg == nil {
		pg = z.page
	}
	inside := false
	var b *layout.Box
	for p := n; p != nil; p, inside = p.Parent, true {
		if b = pg.BoxOf(p); b == nil && pg != z.page {
			b = z.page.BoxOf(p)
		}
		if b != nil {
			break
		}
	}
	dx, dy = z.page.Moved(b, inside, z.scrollX, z.scrollY, z.viewH)
	return dx - z.scrollX, dy - z.scrollY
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
	dx, dy := e.moved(n)
	r[0], r[1] = r[0]+dx, r[1]+dy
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
		if p.Namespace != "svg" || !svgRendered(p.Tag) {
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
// of an inline one (getClientRects).
func (e *scriptEnv) clientRects(n *dom.Node) [][4]float32 {
	if o := e.envOf(n); o != e {
		return o.clientRects(n)
	}
	r, ok := e.viewRect(n)
	if !ok {
		return nil
	}
	out := [][4]float32{r}
	if c := style.Of(n); c != nil && c.Display.Kind == style.DisplayInline {
		if ps := e.pieces(); ps != nil {
			if rs := ps.Boxes(n); len(rs) > 1 {
				out = e.inView(n, append([][4]float32(nil), rs...))
			}
		}
	}
	return out
}

// inView moves n's rectangles in the document into the view.
func (e *scriptEnv) inView(n *dom.Node, rs [][4]float32) [][4]float32 {
	if len(rs) == 0 {
		return rs
	}
	dx, dy := e.moved(n)
	for i := range rs {
		rs[i][0] += dx
		rs[i][1] += dy
	}
	return rs
}

// rangeRects are a range's rectangles in the viewport (Range's
// getClientRects): the boxes of the elements wholly in it (whose parents
// aren't), and of its text.
func (e *scriptEnv) rangeRects(r *dom.Range) [][4]float32 {
	if o := e.envOf(r.SC); o != e {
		return o.rangeRects(r)
	}
	ps := e.pieces()
	if ps == nil {
		return nil
	}
	text := func(n *dom.Node, a, b int) [][4]float32 {
		if p := n.Parent; p != nil && p.Namespace == "svg" {
			// (an <svg>'s text: all of its element's, whichever part)
			if q, ok := e.svgRect(p); ok && a < b {
				return [][4]float32{q}
			}
			return nil
		}
		return e.inView(n, ps.Text(n, a, b))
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
				whole = n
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
// view.
func (e *scriptEnv) paddingEdge(n *dom.Node) (at [2]float64, ok bool) {
	r, ok := e.viewRect(n)
	if !ok {
		return at, false
	}
	at = [2]float64{float64(r[0]), float64(r[1])}
	if pg := e.envOf(n).layoutOf(n); pg != nil {
		if b := pg.BoxOf(n); b != nil {
			w := layout.Borders(b)
			at[0], at[1] = at[0]+float64(w[3]), at[1]+float64(w[0])
		}
	}
	return at, true
}

// edgeOf is paddingEdge, for eventKinds (which layout's own events refer
// to: set in init, or it'd be a cycle).
var edgeOf func(*scriptEnv, *dom.Node) ([2]float64, bool)

func init() { edgeOf = (*scriptEnv).paddingEdge }

// inTarget is a mouse event's offsetX (axis 0) or offsetY: where it is in
// its target's padding box.
func inTarget(axis int) func(*scriptEnv, *jsEvent) any {
	return func(e *scriptEnv, x *jsEvent) any {
		at := evNum(x, [2]string{"clientX", "clientY"}[axis])
		if n, ok := seenTarget(x).(*dom.Node); ok && n != nil && n.Type == dom.ElementNode {
			if edge, ok := edgeOf(e, n); ok {
				return math.Round(at - edge[axis])
			}
		}
		return at
	}
}
