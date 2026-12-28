package layout

import (
	"strings"

	zp "github.com/undefinedopcode/zeropoint"
)

// The grip in the corner of a box the reader may resize (resize, on one
// that cuts off its overflow: a textarea, unless the page says not).

// gripSize is how big the corner that takes the pointer is.
const gripSize = 15

// Resizes says whether the reader may make b wider, and taller.
func (pg *Page) Resizes(b *Box) (w, h bool) {
	s := b.Style
	if s == nil || s.Resize == "" || s.Resize == "none" || b.Node == nil || b.Anonymous || b.Pseudo != "" || b.Kind == Inline {
		return false, false
	}
	area := b.Replaced != nil && b.Replaced.Control == "textarea"
	if !area && !pg.cutsOff(b) || s.OverflowX == "visible" && s.OverflowY == "visible" && !area {
		return false, false
	}
	tall := strings.HasPrefix(s.WritingMode, "vertical") || strings.HasPrefix(s.WritingMode, "sideways")
	switch s.Resize {
	case "horizontal":
		return true, false
	case "vertical":
		return false, true
	case "inline":
		return !tall, tall
	case "block":
		return tall, !tall
	}
	return true, true
}

// grip paints b's, over what's in it (and its control: the pointer's the
// page's there); in a hit test for bars it notes it. It reports whether
// there's one.
func (pt *painter) grip(b *Box) bool {
	if pt.pg.Paged != nil || pt.ink || b.Style.Hidden() {
		return false
	}
	if w, h := pt.pg.Resizes(b); !w && !h {
		return false
	}
	x, y, w, h := paddingBox(b)
	if pt.hit == nil {
		x, y, w, h = pt.snap(x, y, w, h)
	}
	gw, gh := min(gripSize, w), min(gripSize, h)
	left := b.Style.Direction == "rtl"
	gx, gy := x+w-gw, y+h-gh
	if left {
		gx = x
	}
	if pt.hit != nil {
		r := vrect{gx + pt.dx, gy + pt.dy, gw, gh}
		if n := len(pt.hclips); n > 0 {
			r = r.and(pt.hclips[n-1])
		}
		if r.has(pt.hit.x, pt.hit.y) {
			pt.hit.bar = &Bar{Node: b.Node, Grip: true, Left: left}
		}
		return true
	}
	pt.addSlot("", pt.dev(gx, gy, gw, gh))
	// Two strokes across the corner, light under dark: seen on anything.
	dot := func(dx, dy float32, c zp.Color) {
		px := x + w - dx
		if left {
			px = x + dx - 1
		}
		pt.p.Rect(px+pt.dx, y+h-dy+pt.dy, 1, 1, c)
	}
	for _, c := range []struct {
		down float32
		c    zp.Color
	}{{1, zp.RGBA(255, 255, 255, 0.6)}, {0, zp.RGBA(0, 0, 0, 0.6)}} {
		for i := range 7 {
			dot(float32(3+i), float32(9-i)-c.down, c.c)
		}
		for i := range 3 {
			dot(float32(3+i), float32(5-i)-c.down, c.c)
		}
	}
	return true
}

// Resized are the width and height (as the style sheet has them: of its
// content, or its border box) that make b's border box w by h, no less
// than its grip.
func (b *Box) Resized(w, h float32) (float32, float32) {
	w, h = max(w, gripSize), max(h, gripSize)
	if b.Style.BoxSizing != "border-box" {
		w -= b.B[1] + b.B[3] + b.P[1] + b.P[3]
		h -= b.B[0] + b.B[2] + b.P[0] + b.P[2]
	}
	return max(0, w), max(0, h)
}
