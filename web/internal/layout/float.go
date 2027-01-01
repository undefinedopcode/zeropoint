package layout

import "math"

// Floats. Each block formatting context keeps the floats placed in it,
// in its root's coordinates (the root's border box at 0, 0): blocks in
// it are laid out knowing where they are in that space, so their lines
// can shorten beside floats, and boxes that clear or start formatting
// contexts of their own can move below them.

const eps = 0.01

// floats are the floats of a block formatting context.
type floats struct {
	list []flt
}

// flt is a placed float's margin box.
type flt struct {
	right          bool
	initial        bool // an initial letter's
	x0, y0, x1, y1 float32
	shape          *floatShape // what lines go round by, if that's not all of it
}

// band is the room left between the floats beside y to y+h, within
// l to r (h 0: at y alone).
func (fs *floats) band(y, h, l, r float32) (float32, float32) {
	if fs == nil {
		return l, r
	}
	for _, f := range fs.list {
		if !overlaps(f, y, h) {
			continue
		}
		if f.right {
			r = min(r, f.x0)
		} else {
			l = max(l, f.x1)
		}
	}
	return l, r
}

func overlaps(f flt, y, h float32) bool {
	if f.x1 <= f.x0 {
		return false // no width: nothing beside it moves
	}
	if h <= 0 {
		return f.y0 <= y && y < f.y1
	}
	return f.y0 < y+h && y < f.y1
}

// next is the first float bottom below y: where the room beside y next
// changes (-1 if it doesn't).
func (fs *floats) next(y float32) float32 {
	if fs == nil {
		return -1
	}
	n := float32(-1)
	for _, f := range fs.list {
		if f.y1 > y+eps && (n < 0 || f.y1 < n) {
			n = f.y1
		}
	}
	return n
}

// clearY is the bottom of the floats on the sides clear names (left,
// right or both).
func (fs *floats) clearY(clear string) float32 {
	y := float32(-1e9)
	if fs == nil {
		return y
	}
	for _, f := range fs.list {
		if !f.initial && clears(clear, f.right) {
			y = max(y, f.y1)
		}
	}
	return y
}

// Sides of floats (Box.meets).
const (
	metLeft = 1 << iota
	metRight
)

// clears says whether what has clear goes below floats at the left, or
// at the right.
func clears(clear string, right bool) bool {
	switch clear {
	case "both":
		return true
	case "left", "inline-start":
		return !right
	case "right", "inline-end":
		return right
	}
	return false
}

// bottom is how far down the floats reach (0 with none).
func (fs *floats) bottom() float32 {
	var y float32
	for _, f := range fs.list {
		y = max(y, f.y1)
	}
	return y
}

// place puts a float with a margin box w by h as high as it can go at
// or below y, as far left (or right) as it can go within l to r, and
// returns its margin box's top left. A float's top is never above an
// earlier one's.
func (fs *floats) place(right bool, w, h, y, l, r float32) (float32, float32) {
	for _, f := range fs.list {
		y = max(y, f.y0)
	}
	if !finite(w) || !finite(h) || !finite(y) || !finite(l) || !finite(r) {
		// Nothing to fit it against: where it asked.
		fs.list = append(fs.list, flt{right: right, x0: l, y0: y, x1: l + w, y1: y + h})
		return l, y
	}
	for tries := 0; ; tries++ {
		bl, br := fs.band(y, max(h, eps), l, r)
		free := bl <= l+eps && br >= r-eps
		if br-bl >= w-eps || free || tries > len(fs.list)+1 {
			x := bl
			if right {
				x = br - w
			}
			fs.list = append(fs.list, flt{right: right, x0: x, y0: y, x1: x + w, y1: y + h})
			return x, y
		}
		n := fs.next(y)
		if n < 0 {
			n = y + 1 // can't happen: something is in the way
		}
		y = n
	}
}

// float lays out and places a float whose containing block's content
// box is l to r in the context, at or below y; ox, oy are its parent's
// border box in the context, which its position is relative to.
func (l *Layout) float(f *Box, cbW, cbH float32, fc *floats, y, cl, cr, ox, oy float32) {
	l.block(f, cbW, cbH, false, nil, 0, 0)
	fw, fh := f.W+f.M[1]+f.M[3], f.H+f.M[0]+f.M[2]
	if c := f.Style.Clear; c != "none" && c != "" {
		y = max(y, fc.clearY(c))
	}
	if f.Node != nil {
		y += l.FloatDown[f.Node]
	}
	y = fc.pastInitial(f.Style.Float == "right", y)
	x, y := fc.place(f.Style.Float == "right", fw, max(0, fh), y, cl, cr)
	f.X, f.Y = x-ox+f.M[3], y-oy+f.M[0]
	fc.list[len(fc.list)-1].shape = l.shapeOf(f, cbW)
}

// besideFloats lays out c, which floats don't reach into (it starts a
// formatting context), at y in the context or below, its containing
// block's content box w wide from cl: beside the floats there, or down
// past them if it doesn't fit. It returns where its border box goes.
//
// Its margins are from the content box's edges, so they go under the
// floats, and only what's wider than those narrows it; its border box is
// what must fit; and auto margins share what's left beside the floats.
func (l *Layout) besideFloats(c *Box, w, cbH float32, fc *floats, cl, y float32) (float32, float32) {
	cr := cl + w
	h := float32(eps)
	for {
		bl, br := fc.band(y, h, cl, cr)
		var x float32
		if bl <= cl+eps && br >= cr-eps {
			l.block(c, w, cbH, false, fc, cl, y)
			x = cl + c.M[3]
		} else {
			edges(c, w)
			x0, x1 := max(bl, cl+c.M[3]), min(br, cr-c.M[1])
			room := max(0, x1-x0)
			have := max(0, room+c.M[1]+c.M[3])
			c.beside = &have
			l.block(c, w, cbH, false, fc, cl, y)
			c.beside = nil
			x = x0 + shareRoom(c, x1-x0-c.W)
			if c.W > br-bl+eps || bl > cl+eps && x < bl-eps || br < cr-eps && x+c.W > br+eps {
				if n := fc.next(y); n > y {
					y, h = n, eps
					continue
				}
			}
		}
		if nl, nr := fc.band(y, max(h, c.H), cl, cr); (nl != bl || nr != br) && c.H > h {
			h = c.H // (as tall as it is, others are beside it)
			continue
		}
		return x, y
	}
}

// shareRoom is how far along c goes in what's left of the room beside
// floats, by its auto margins (which it sets), or how its parent aligns
// blocks.
func shareRoom(c *Box, left float32) float32 {
	var align string
	rtl := false
	if p := c.Parent; p != nil && p.Style != nil {
		align, rtl = p.Style.TextAlign, p.Style.Direction == "rtl"
	}
	j := justifiedIn(c)
	la, ra := c.Style.Margin[3].IsAuto(), c.Style.Margin[1].IsAuto()
	switch {
	case left < 0 && j.says:
		return j.share(left)
	case left < 0 && rtl && align != "-webkit-left":
		return left // (sticking out on the left)
	case left <= 0:
	case la && ra:
		c.M[1], c.M[3] = left/2, left/2
		return left / 2
	case la:
		c.M[3] = left
		return left
	case ra:
		c.M[1] = left
	case j.says || j.stretch:
		return j.share(left)
	case align == "-webkit-center":
		return left / 2
	case align == "-webkit-right", rtl && align != "-webkit-left":
		return left
	}
	return 0
}

// isFloat says whether a box is floated (and not positioned out of flow,
// which wins).
func isFloat(b *Box) bool {
	return b.Style.Float != "none" && b.Style.Float != "" && !b.Style.OutOfFlow() && !flexItem(b)
}

// leadStrut is the margins collapsing at c's top, as far as can be told
// before laying it out: its own, and its first children's through it.
func (l *Layout) leadStrut(c *Box, cbW float32) mstrut {
	s := c.strut(0)
	for x := c; ; {
		st := x.Style
		if bfcRoot(x, false) || x.Replaced != nil || sideW(st, 0) > 0 || st.Padding[0].Resolve(cbW) > 0 ||
			l.inlineContent(x) {
			return s
		}
		var first *Box
		for _, k := range x.Children {
			if k.Kind == Block && !outOfFlow(k) {
				first = k
				break
			}
		}
		if first == nil {
			return s
		}
		s = s.join(strutOf(first.Style.Margin[0].Resolve(cbW), first.Style, 0))
		x = first
	}
}

// flexItem says whether b is a flex or grid item (which float doesn't
// apply to).
func flexItem(b *Box) bool {
	p := b.Parent
	return p != nil && p.Style != nil && (isFlex(p) || isGrid(p) || isMath(p))
}

func finite(v float32) bool { return v == v && v < math.MaxFloat32 && v > -math.MaxFloat32 }
