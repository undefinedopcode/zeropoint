package web

import (
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// Intersection Observer's geometry: how much of an element shows in a
// root (an element that holds it, a document's viewport, or the top
// window's), what the scrollers and frames between them clip away. The
// prelude keeps the observers, and asks once a frame.

// ioMargin is one side of a margin: px, or a percentage of what it's on.
type ioMargin struct {
	v   float32
	pct bool
}

// seenIn is what an intersection comes to, in the viewport of the
// target's document (root: of the root's).
type seenIn struct {
	in     bool // they meet, if only at an edge
	target [4]float32
	inter  [4]float32
	root   [4]float32
	rooted bool // the root's rectangle may be told
}

// grow is r with margins added outside it: top, right, bottom, left.
func grow(r [4]float32, m [4]ioMargin) [4]float32 {
	of := func(i int, size float32) float32 {
		if m[i].pct {
			return m[i].v * size / 100
		}
		return m[i].v
	}
	t, rt, b, l := of(0, r[3]), of(1, r[2]), of(2, r[3]), of(3, r[2])
	return [4]float32{r[0] - l, r[1] - t, r[2] + l + rt, r[3] + t + b}
}

// meet is where a and b overlap, false if they don't even touch.
func meet(a, b [4]float32) ([4]float32, bool) {
	x0, y0 := max(a[0], b[0]), max(a[1], b[1])
	x1, y1 := min(a[0]+a[2], b[0]+b[2]), min(a[1]+a[3], b[1]+b[3])
	if x1 < x0 || y1 < y0 {
		return [4]float32{}, false
	}
	return [4]float32{x0, y0, x1 - x0, y1 - y0}, true
}

// innerRect is the padding box of n (its box b) in its window's view: the
// border box less its borders, scaled as it's drawn.
func (e *scriptEnv) innerRect(n *dom.Node, b *layout.Box) ([4]float32, bool) {
	r, ok := e.viewRect(n)
	if !ok || b.W <= 0 || b.H <= 0 {
		return r, ok
	}
	bs := layout.Borders(b)
	kx, ky := float32(1), float32(1)
	if w, h, ok := e.size(n); ok && w > 0 && h > 0 {
		kx, ky = r[2]/w, r[3]/h
	}
	return [4]float32{r[0] + bs[3]*kx, r[1] + bs[0]*ky, max(0, r[2]-(bs[1]+bs[3])*kx), max(0, r[3]-(bs[0]+bs[2])*ky)}, true
}

// propagated says whether n's overflow is the viewport's, not its own.
func propagated(n *dom.Node, b *layout.Box) bool {
	if n.Is(atom.Html) {
		return true
	}
	if !n.Is(atom.Body) || b.Parent == nil {
		return false
	}
	x, y, _ := layout.Clips(b.Parent)
	return !x && !y
}

// seen works out how target shows in root: an element, a document's root
// node, or nil for the top window's viewport. margin grows the root,
// scroll the scrollers on the way to it.
func (e *scriptEnv) seen(target, root *dom.Node, margin, scroll [4]ioMargin) seenIn {
	var s seenIn
	o := e.envOf(target)
	if o.z == nil || o.z.page == nil {
		return s
	}
	view := func(z *Zero) [4]float32 { return [4]float32{0, 0, z.viewed.w, z.viewed.h} }
	// The root's rectangle, if the target's window may know it: its own
	// document's, or one of the same origin.
	elRoot := root != nil && root.Type == dom.ElementNode
	switch {
	case elRoot:
		ro := e.envOf(root)
		if pg := ro.layoutOf(root); pg != nil {
			if b := pg.BoxOf(root); b != nil {
				x, y, _ := layout.Clips(b)
				var ok bool
				if (x || y) && !propagated(root, b) {
					s.root, ok = ro.innerRect(root, b)
				} else {
					s.root, ok = ro.viewRect(root)
				}
				s.rooted = ok
			}
		}
		s.root = grow(s.root, margin)
	case root != nil && e.envOf(root) != o:
		s.rooted = true
		return s // (another window's: nothing to compare)
	case root != nil:
		s.root, s.rooted = grow(view(e.envOf(root).z), margin), true
	default:
		top := o.z
		s.rooted = true
		for top.host != nil {
			top = top.host.parent
			if !o.sameOrigin(top) {
				s.rooted = false
			}
		}
		s.root = view(top)
		if s.rooted {
			s.root = grow(s.root, margin)
		}
	}

	if target.Type == dom.ElementNode && skippedIn(dom.FlatParent(target)) {
		return s // (in a closed <details>, say)
	}
	r, ok := o.viewRect(target)
	if !ok || elRoot && e.envOf(root) != o { // (nothing to compare)
		s.root = [4]float32{}
		return s
	}
	s.target = r
	in := r
	var dx, dy float32 // from the target's window's view to where we are
	at := target
	clip := func(c [4]float32) bool {
		in, ok = meet(in, c)
		return ok
	}
	for {
		var b *layout.Box
		// (What has no box of its own, such as a part of an <svg>, is in
		// that of what holds it.)
		if pg := o.layoutOf(at); pg != nil {
			n := at
			for n != nil && b == nil {
				if b = pg.BoxOf(n); b == nil {
					n = n.Parent
				}
			}
			if b != nil && n == at {
				b = layout.Holder(b)
			}
		}
		for ; b != nil; b = layout.Holder(b) {
			n := b.Node
			if n == nil || b.Anonymous || b.Pseudo != "" {
				continue
			}
			if n == root {
				if !clip(s.root) {
					return s
				}
				s.in, s.inter = true, [4]float32{in[0] - dx, in[1] - dy, in[2], in[3]}
				return s
			}
			if b.Style != nil && b.Style.ClipShape != nil {
				z := o.z
				if c, ok := z.page.View(z.page, z.scrollX, z.scrollY, z.viewed.h).ClipAround(b); ok {
					if _, _, scrolls := layout.Clips(b); scrolls {
						c = grow(c, scroll)
					}
					if !clip(c) {
						return s
					}
				}
			}
			cx, cy, scrolls := layout.Clips(b)
			if !cx && !cy || propagated(n, b) {
				continue
			}
			c, ok := o.innerRect(n, b)
			if !ok {
				continue
			}
			if scrolls {
				c = grow(c, scroll)
			}
			const far = 1e7
			if !cx {
				c[0], c[2] = -far, 2*far
			}
			if !cy {
				c[1], c[3] = -far, 2*far
			}
			if !clip(c) {
				return s
			}
		}
		if elRoot {
			return s // (the root doesn't hold it)
		}
		z := o.z
		if z.host == nil || root != nil && e.envOf(root) == o {
			if root != nil && e.envOf(root) != o || !clip(grow(s.root, scroll)) {
				return s
			}
			s.in, s.inter = true, [4]float32{in[0] - dx, in[1] - dy, in[2], in[3]}
			return s
		}
		// Out of the frame, into the window it's in.
		if !clip(grow(view(z), scroll)) {
			return s
		}
		p, el := z.host.parent, z.host.el
		if p == nil || p.js == nil || p.page == nil || el == nil {
			return s
		}
		b = p.page.BoxOf(el)
		fr, ok := p.js.innerRect(el, b0(b))
		if b == nil || !ok {
			return s
		}
		x, y := fr[0]+b.P[3], fr[1]+b.P[0]
		in[0], in[1], dx, dy = in[0]+x, in[1]+y, dx+x, dy+y
		o, at = p.js, el
	}
}

// b0 is b, or a box of nothing.
func b0(b *layout.Box) *layout.Box {
	if b == nil {
		return &layout.Box{}
	}
	return b
}

// seenList is seen for scripts: whether they meet, the target's rectangle,
// the intersection's and the root's, and whether the last may be told.
// margins are eight sides', of the root and of scrollers: each a number,
// and 1 if it's a percentage.
func (e *scriptEnv) seenList(target, root *dom.Node, margins []float64) []float64 {
	var m [2][4]ioMargin
	for i := 0; i+1 < len(margins) && i < 16; i += 2 {
		m[i/8][i/2%4] = ioMargin{float32(margins[i]), margins[i+1] != 0}
	}
	s := e.seen(target, root, m[0], m[1])
	out := make([]float64, 0, 14)
	flag := func(b bool) {
		if b {
			out = append(out, 1)
		} else {
			out = append(out, 0)
		}
	}
	flag(s.in)
	for _, r := range [3][4]float32{s.target, s.inter, s.root} {
		out = append(out, float64(r[0]), float64(r[1]), float64(r[2]), float64(r[3]))
	}
	flag(s.rooted)
	return out
}
