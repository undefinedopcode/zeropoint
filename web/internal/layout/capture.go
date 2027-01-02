package layout

import (
	"fmt"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// A view transition's capture: painting with Page.Grab set takes each
// element with a view-transition-name (that makes a stacking context, as
// the name has every block do) out of the picture, whole: a list of its
// own, with what named elements in it had taken out too, not clipped by
// or in the effects of what it's in.

// Grab is what a capture takes.
type Grab struct {
	// Within, if set, is the element the transition is of: only it and
	// what's in it are taken.
	Within *dom.Node
	// Names, if set, are the elements to take, and what they're called.
	Names map[*dom.Node]string
	Items []*Grabbed // in paint order
}

// Grabbed is a named element's picture.
type Grabbed struct {
	Name string
	Node *dom.Node
	// Pic is what it paints (its effects, but not its transform), as if
	// its border box, W by H, were at X, Y (device pixels).
	Pic        *render.List
	X, Y, W, H float32
	// M maps Pic to where it was shown: the transforms it's in, and its
	// own ([a b c d e f], as render.Layer.Transform).
	M [6]float32
}

// TransitionName is what box b is called in a view transition ("": it
// isn't named): its view-transition-name, or one of its own for auto and
// match-element (auto's from its id, if it has one).
func TransitionName(b *Box) string {
	if b.Style == nil || b.Node == nil || b.Anonymous || b.Pseudo != "" {
		return ""
	}
	switch n := b.Style.ViewTransitionName; n {
	case "", "none":
		return ""
	case "auto":
		if id := b.Node.Attr("id"); id != "" {
			return "-ua-id-" + id
		}
		return fmt.Sprintf("-ua-auto-%p", b.Node)
	case "match-element":
		return fmt.Sprintf("-ua-auto-%p", b.Node)
	default:
		return n
	}
}

// Take is the picture of box b by itself, whatever kind of box it is, as
// Paint would paint it with the page scrolled to sy; nil if there's none
// to be had.
func (pg *Page) Take(p *zp.Painter, sy float32, images PaintImages, b *Box) *Grabbed {
	pg.settled()
	w, h := p.Size()
	pg.scale = p.Scale()
	sy = pg.ScrollDrawn(sy)
	pt := &painter{p: p, t: canvasx.Of(p), pg: pg, sy: sy, dy: -sy, sx: pg.SX, dx: -pg.SX, vw: w, vh: h, images: images}
	if pt.t.List == nil || b == pg.Root {
		return nil
	}
	pt.canvas = pg.Canvas()
	pt.grab, pt.xf, pt.rx = &Grab{Names: map[*dom.Node]string{b.Node: "it"}}, identityH, identityH
	pt.seen = paintings.Add(1)
	if !pt.capture(b) {
		return nil
	}
	return pt.grab.Items[0]
}

// capture takes b for the capture under way, if it's named.
func (pt *painter) capture(b *Box) bool {
	if b == pt.pg.Root || pt.cap == b {
		return false // (the root's is the rest of the picture)
	}
	name := TransitionName(b)
	in := pt.grab.Within
	if in != nil && in == b.Node {
		name = "root" // (the scope's own)
	}
	if ns := pt.grab.Names; ns != nil {
		name = ns[b.Node]
		if b.Anonymous || b.Pseudo != "" {
			name = ""
		}
	}
	if name == "" || in != nil && !in.Contains(b.Node) {
		return false
	}
	it := &Grabbed{Name: name, Node: b.Node}
	pt.grab.Items = append(pt.grab.Items, it)
	l, t, k := pt.t.List, pt.t, pt.t.Scale
	cap0, cull0, hclips0, xf0 := pt.cap, pt.cull, pt.hclips, pt.xf
	pt.cap, pt.hclips = b, nil
	mark := l.Mark()
	l.ResetClip(render.NoClip)
	var fdx, fdy float32
	pt.frame(b, func() { fdx, fdy = pt.dx, pt.dy })
	it.X, it.Y, it.W, it.H = t.X+(b.X+fdx)*k, t.Y+(b.Y+fdy)*k, b.W*k, b.H*k
	full := pt.xf
	if m, translate, ok := transformOf(b); ok && !translate {
		dev := homog{float64(k), 0, float64(t.X + fdx*k), 0, float64(k), float64(t.Y + fdy*k), 0, 0, 1}
		full = full.mul(dev.mul(m).mul(dev.inv())).norm()
	}
	it.M = [6]float32{1, 0, 0, 1, 0, 0}
	if full.affine() {
		s := full[8]
		it.M = [6]float32{float32(full[0] / s), float32(full[3] / s), float32(full[1] / s), float32(full[4] / s), float32(full[2] / s), float32(full[5] / s)}
	}
	// As much of it as could come into view: the view and a screen round
	// it, as it is before it's turned.
	c := [4]float32{0, 0, pt.vw, pt.vh}
	v := homog{1 / float64(k), 0, -float64(t.X / k), 0, 1 / float64(k), -float64(t.Y / k), 0, 0, 1} // device to view
	if u, ok := unturnedView(v.mul(full).mul(v.inv()), 0, 0, [4]float32{0, 0, pt.vw, pt.vh}); ok {
		c = u
	}
	c = [4]float32{c[0] - pt.vw, c[1] - pt.vh, c[2] + pt.vw, c[3] + pt.vh}
	pt.cull = &c
	l.ResetClip(render.Clip{Rect: render.Rect{X: t.X + c[0]*k, Y: t.Y + c[1]*k, W: (c[2] - c[0]) * k, H: (c[3] - c[1]) * k}})
	pt.xf = full
	pt.stackingIn(b)
	l.PopClip()
	l.PopClip()
	it.Pic = l.Cut(mark)
	pt.cap, pt.cull, pt.hclips, pt.xf = cap0, cull0, hclips0, xf0
	return true
}
