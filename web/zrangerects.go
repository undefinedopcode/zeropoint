package web

import (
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

// clientRects are element n's boxes in the viewport, one for each piece
// of an inline one (getClientRects).
func (e *scriptEnv) clientRects(n *dom.Node) [][4]float32 {
	if o := e.envOf(n); o != e {
		return o.clientRects(n)
	}
	r, ok := e.rect(n)
	if !ok {
		return nil
	}
	out := [][4]float32{r}
	if c := style.Of(n); c != nil && c.Display.Kind == style.DisplayInline {
		if ps := e.pieces(); ps != nil {
			if rs := ps.Boxes(n); len(rs) > 1 {
				out = append([][4]float32(nil), rs...)
			}
		}
	}
	return e.inView(out)
}

func (e *scriptEnv) inView(rs [][4]float32) [][4]float32 {
	for i := range rs {
		rs[i][0] -= e.z.scrollX
		rs[i][1] -= e.z.scrollY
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
	text := func(n *dom.Node, a, b int) [][4]float32 { return e.inView(ps.Text(n, a, b)) }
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
