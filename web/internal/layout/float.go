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
	x0, y0, x1, y1 float32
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
	if f.y1 <= f.y0 {
		return false // no height: nothing beside it moves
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
		if clear == "both" || clear == "left" && !f.right || clear == "right" && f.right ||
			clear == "inline-start" && !f.right || clear == "inline-end" && f.right {
			y = max(y, f.y1)
		}
	}
	return y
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
	x, y := fc.place(f.Style.Float == "right", max(0, fw), max(0, fh), y, cl, cr)
	f.X, f.Y = x-ox+f.M[3], y-oy+f.M[0]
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
	return p != nil && p.Style != nil && (isFlex(p) || isGrid(p))
}

func finite(v float32) bool { return v == v && v < math.MaxFloat32 && v > -math.MaxFloat32 }
