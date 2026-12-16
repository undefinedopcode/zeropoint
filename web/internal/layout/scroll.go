package layout

import "github.com/undefinedopcode/zeropoint/web/internal/dom"

// Scroll containers: boxes with overflow other than visible show what's
// in them scrolled by an offset the engine keeps (by element, so it
// survives relayout), within the range their content gives.

// scrollOf is a box's scroll offset, kept in its range.
func (pg *Page) scrollOf(b *Box) (x, y float32) {
	if pg.Scroll == nil || b.Node == nil {
		return 0, 0
	}
	o, ok := pg.Scroll[b.Node]
	if !ok {
		return 0, 0
	}
	mx, my := pg.ScrollRange(b)
	return max(0, min(o[0], mx)), max(0, min(o[1], my))
}

// ScrollRange is how far a box's content can scroll across and down: how
// far it reaches past the padding box (0 if it doesn't scroll).
func (pg *Page) ScrollRange(b *Box) (x, y float32) {
	if r, ok := pg.ranges[b]; ok {
		return r[0], r[1]
	}
	s := b.Style
	if b.Kind == Inline || b.Replaced != nil || s.OverflowX == "visible" && s.OverflowY == "visible" {
		return 0, 0
	}
	x, y = Reach(b)
	if s.OverflowX == "hidden" || s.OverflowX == "clip" || s.OverflowX == "visible" {
		x = 0 // scrolled only by script (and clip: not at all)
	}
	if s.OverflowY == "hidden" || s.OverflowY == "clip" || s.OverflowY == "visible" {
		y = 0
	}
	if pg.ranges == nil {
		pg.ranges = map[*Box][2]float32{}
	}
	pg.ranges[b] = [2]float32{x, y}
	return x, y
}

// Reach is how far a box's content reaches past its padding box, across
// and down, whatever its overflow (scrollWidth and scrollHeight).
func Reach(b *Box) (x, y float32) {
	px, py, pw, ph := paddingBox(b)
	right, bottom := px+pw, py+ph
	var walk func(x *Box, top bool)
	walk = func(x *Box, top bool) {
		if !top {
			right, bottom = max(right, x.X+x.W+x.M[1]+b.P[1]), max(bottom, x.Y+x.H+x.M[2]+b.P[2])
			cs := x.Style
			if cs.OverflowX != "visible" || cs.OverflowY != "visible" || x.cols != nil {
				return
			}
		}
		for _, ln := range x.Lines {
			bottom = max(bottom, ln.Y+ln.H+b.P[2])
			for i := range ln.Frags {
				f := &ln.Frags[i]
				right = max(right, f.X+f.W+b.P[1])
				if f.Kind == FragAtomic {
					walk(f.Box, false)
				}
			}
		}
		for _, c := range x.Children {
			switch {
			case c.Kind == Block && c.Style.Position != "fixed":
				walk(c, false)
			case c.Kind == Inline:
				for _, k := range c.Children {
					if k.Kind == Block && k.Style.Position != "fixed" {
						walk(k, false)
					}
				}
			}
		}
	}
	walk(b, true)
	return max(0, right-(px+pw)), max(0, bottom-(py+ph))
}

// ScrollBy scrolls the innermost scroll container round box b that can
// move by (dx, dy), and reports whether one did (if not, the page
// scrolls).
func (pg *Page) ScrollBy(b *Box, dx, dy float32) bool {
	_, _, ok := pg.ScrollWith(b, dx, dy)
	return ok
}

// ScrollWith is ScrollBy, giving the element whose box scrolled and its
// offset before.
func (pg *Page) ScrollWith(b *Box, dx, dy float32) (*dom.Node, [2]float32, bool) {
	for ; b != nil; b = b.Parent {
		if b.Node == nil || b == pg.Root {
			continue
		}
		mx, my := pg.ScrollRange(b)
		if mx <= 0 && my <= 0 {
			continue
		}
		x, y := pg.scrollOf(b)
		nx, ny := max(0, min(x+dx, mx)), max(0, min(y+dy, my))
		if nx == x && ny == y {
			// At its end: what's round it scrolls, unless its
			// overscroll-behavior keeps it here.
			if dy != 0 && my > 0 && b.Style.Contains(1) || dx != 0 && mx > 0 && b.Style.Contains(0) {
				return b.Node, [2]float32{x, y}, true
			}
			continue
		}
		if pg.Scroll == nil {
			pg.Scroll = map[*dom.Node][2]float32{}
		}
		pg.Scroll[b.Node] = [2]float32{nx, ny}
		return b.Node, [2]float32{x, y}, true
	}
	return nil, [2]float32{}, false
}

// SetScrollY scrolls an element's box down to y (0 at least; its range
// keeps it from going further when it's used), and reports whether it
// moved.
func (pg *Page) SetScrollY(n *dom.Node, y float32) bool {
	if pg.Scroll == nil {
		pg.Scroll = map[*dom.Node][2]float32{}
	}
	o := pg.Scroll[n]
	y = max(0, y)
	if y == o[1] {
		return false
	}
	pg.Scroll[n] = [2]float32{o[0], y}
	return true
}
