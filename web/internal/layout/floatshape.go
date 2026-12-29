package layout

import (
	"math"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// shape-outside: lines beside a float go round a shape in it, not its
// margin box. Where floats go, and what starts a formatting context beside
// them, is by their margin boxes still.

// floatShape is a float's shape, from its margin box's top left: a
// rectangle with elliptical corners, edges, or rows of a picture's.
type floatShape struct {
	x0, y0, x1, y1 float32 // what it's in
	round          corners
	edges          [][4]float32 // instead: a line each
	rows           [][2]float32 // instead: from x to x (from x0), each a pixel down from y0 (none: not x1 > x0)
	margin         float32      // round the edges (the others have it)
}

// span is how far across the shape reaches between y0 and y1, false if it
// doesn't there.
func (s *floatShape) span(y0, y1 float32) (x0, x1 float32, ok bool) {
	m := s.margin
	if y1 > y0+eps { // (what's only met isn't beside it)
		y0, y1 = y0+eps/2, y1-eps/2
	} else {
		y0, y1 = y0+eps/4, y0+eps/2
	}
	if y0 >= s.y1+m || y1 <= s.y0-m {
		return 0, 0, false
	}
	x0, x1 = float32(math.Inf(1)), float32(math.Inf(-1))
	put := func(a, b float32) { x0, x1 = min(x0, a), max(x1, b) }
	// off is how far the margin reaches to the side of a point y down.
	off := func(y float32) (float32, bool) {
		d := max(y0-y, y-y1, 0)
		if d > m {
			return 0, false
		}
		return float32(math.Sqrt(float64(m*m - d*d))), true
	}
	switch {
	case s.edges != nil:
		for _, e := range s.edges {
			ax, ay, bx, by := e[0], e[1], e[2], e[3]
			if ay > by {
				ax, ay, bx, by = bx, by, ax, ay
			}
			if ay > y1+m || by < y0-m {
				continue
			}
			at := func(y float32) {
				if y < ay || y > by {
					return
				}
				x := ax
				if by > ay {
					x += (bx - ax) * (y - ay) / (by - ay)
				}
				if o, ok := off(y); ok {
					put(x-o, x+o)
				}
			}
			at(ay)
			if by == ay {
				if o, ok := off(ay); ok {
					put(bx-o, bx+o)
				}
				continue
			}
			at(by)
			at(max(ay, y0))
			at(min(by, y1))
			if m > 0 { // (where the margin's edge is alongside it)
				k := (bx - ax) / (by - ay)
				d := m * k / float32(math.Sqrt(float64(1+k*k)))
				for _, d := range [2]float32{d, -d} {
					if d > 0 {
						at(y1 + d)
					} else {
						at(y0 + d)
					}
				}
			}
		}
	case s.rows != nil:
		from, to := int(math.Floor(float64(y0-s.y0))), int(math.Floor(float64(y1-s.y0)))
		for i := max(0, from); i <= min(to, len(s.rows)-1); i++ {
			if r := s.rows[i]; r[1] > r[0] {
				put(s.x0+r[0], s.x0+r[1])
			}
		}
	default:
		// The nearer the middle, the wider.
		in := func(top, bottom [2]float32) float32 {
			d, r := float32(0), [2]float32{}
			if t := s.y0 + top[1] - y1; t > 0 {
				d, r = t, top
			} else if b := y0 - (s.y1 - bottom[1]); b > 0 {
				d, r = b, bottom
			}
			if d <= 0 || r[1] <= 0 {
				return 0
			}
			q := float64(min(1, d/r[1]))
			return r[0] * float32(1-math.Sqrt(1-q*q))
		}
		put(s.x0+in(s.round[0], s.round[3]), s.x1-in(s.round[1], s.round[2]))
	}
	return x0, x1, x1 > x0 || x1 == x0 && s.edges != nil && m > 0
}

// lineBand is band for a line: beside the floats' shapes.
func (fs *floats) lineBand(y, h, l, r float32) (float32, float32) {
	if fs == nil {
		return l, r
	}
	for i := range fs.list {
		f := &fs.list[i]
		if !overlaps(*f, y, h) {
			continue
		}
		x0, x1 := f.x0, f.x1
		if f.shape != nil {
			sx0, sx1, ok := f.shape.span(y-f.y0, y+h-f.y0)
			if !ok {
				continue
			}
			x0, x1 = max(x0, f.x0+sx0), min(x1, f.x0+sx1)
			if f.right && x0 >= f.x1 || !f.right && x1 <= f.x0 {
				continue
			}
		}
		if f.right {
			r = min(r, x0)
		} else {
			l = max(l, x1)
		}
	}
	return l, r
}

// lineNext is next for a line: a shape's room changes all the way down.
func (fs *floats) lineNext(y float32) float32 {
	n := fs.next(y)
	for _, f := range fs.list {
		if f.shape != nil && f.y0 <= y && y < f.y1 {
			return min(n, y+1)
		}
	}
	return n
}

// shapeKey is what a float's shape is found by.
type shapeKey struct {
	o            *style.Outside
	w, h, zoom   float32
	m, b, p      [4]float32
	margin, at   float32
	ready        int
	way          int
	lr           bool
	radius       [4][2]style.Length
	curves       [4]float64
	fit          string
	pos          [2]style.Length
	imageW, imgH int
}

// keptShape is a shape a box keeps from layout to layout.
type keptShape struct {
	key   shapeKey
	shape *floatShape
}

// shapeOf is float b's shape, laid out in what's cbW wide: nil if it's its
// margin box.
func (l *Layout) shapeOf(b *Box, cbW float32) *floatShape {
	o := b.Style.Outside
	if o == nil {
		return nil
	}
	s := b.Style
	k := shapeKey{o: o, w: b.W, h: b.H, zoom: s.EffectiveZoom(), m: b.M, b: b.B, p: b.P, margin: s.OutsideMargin.Resolve(cbW), at: s.OutsideAlpha,
		ready: l.shapeReady(b), radius: s.Radius, fit: s.ObjectFit, pos: s.PicturePlace()}
	k.way, k.lr = turnedShape(b)
	k.curves, _ = s.CornerShapes()
	if r := b.Replaced; r != nil && r.URL != "" && l.Images != nil && !IsCanvasURL(r.URL) {
		k.imageW, k.imgH, _ = l.Images(r.URL)
	}
	if b.shape == nil || b.shape.key != k {
		b.shape = &keptShape{k, l.findShape(b, cbW)}
	}
	return b.shape.shape
}

func (l *Layout) findShape(b *Box, cbW float32) *floatShape {
	o := b.Style.Outside
	margin := max(0, b.Style.OutsideMargin.Resolve(cbW))
	if o.Image != nil {
		return l.pictureShape(b, o.Image, margin)
	}
	s := o.Shape
	which := s.Box
	if which == "" {
		which = "margin-box"
	}
	x, y, w, h := clipBox(b, which)
	x, y = x+b.M[3], y+b.M[0]
	way, lr := turnedShape(b)
	if way != 0 {
		w, h = h, w // (as it's seen)
	}
	out := &floatShape{x0: x, y0: y, x1: x + w, y1: y + h}
	switch s.Kind {
	case "box": // (its corners are turned already)
		if way != 0 {
			out.x1, out.y1, w, h = x+h, y+w, h, w
		}
		if ct := contourOf(b, w, h); ct != nil && way == 0 {
			for i := range ct.c { // (so that something's left between corners that meet)
				ct.c[i][0], ct.c[i][1] = ct.c[i][0]*0.995, ct.c[i][1]*0.995
			}
			return pathShape(b, ct.outline([4]float32{}), false, x, y, w, h, 0, false, margin)
		}
		out.round = cornersOf(b, w, h) // (as if it were the border box, as Chrome has it)
		if c := out.round; lr {
			out.round = corners{c[3], c[2], c[1], c[0]} // (it's turned over yet)
		}
		out.grow(margin)
		return out
	case "inset":
		if way == 0 {
			out.x0, out.y0 = x+s.Sides[3].Resolve(w), y+s.Sides[0].Resolve(h)
			out.x1, out.y1 = x+w-s.Sides[1].Resolve(w), y+h-s.Sides[2].Resolve(h)
			if out.x1 < out.x0 { // (past each other: as they meet)
				out.x1 = out.x0
			}
			out.y1 = max(out.y0, out.y1)
			for i := range 4 {
				out.round[i] = [2]float32{max(0, s.Corners[0][i].Resolve(w)), max(0, s.Corners[1][i].Resolve(h))}
			}
			out.round.fit(out.x1-out.x0, out.y1-out.y0)
			out.grow(margin)
			return out
		}
	case "circle", "ellipse":
		if way == 0 {
			cx, cy := x+s.At.X.Resolve(w), y+s.At.Y.Resolve(h)
			rx64, ry64 := s.Radii(float64(w), float64(h))
			rx, ry := float32(rx64), float32(ry64)
			if (rx <= 0 || ry <= 0) && margin == 0 {
				return &floatShape{rows: [][2]float32{}} // (nothing: lines go through it)
			}
			out.x0, out.y0, out.x1, out.y1 = cx-rx, cy-ry, cx+rx, cy+ry
			r := [2]float32{rx, ry}
			out.round = corners{r, r, r, r}
			out.grow(margin)
			return out
		}
	}
	segs, err := icon.ParsePath(s.Path(w, h, float64(b.Style.EffectiveZoom())))
	if err != nil {
		return nil
	}
	out.margin, out.edges = margin, [][4]float32{}
	if s.Kind == "path" || s.Kind == "shape" {
		return pathShape(b, segs, s.EvenOdd, x, y, w, h, way, lr, margin)
	}
	put := func(p icon.Point) [2]float32 {
		px, py := unturned(way, lr, float32(p.X), float32(p.Y), w, h)
		return [2]float32{x + px, y + py}
	}
	for _, e := range straight(segs) {
		a, b := put(e[0]), put(e[1])
		out.edges = append(out.edges, [4]float32{a[0], a[1], b[0], b[1]})
	}
	if len(out.edges) == 0 {
		return &floatShape{rows: [][2]float32{}}
	}
	out.y0, out.y1 = float32(math.Inf(1)), float32(math.Inf(-1))
	for _, e := range out.edges {
		out.y0, out.y1 = min(out.y0, e[1], e[3]), max(out.y1, e[1], e[3])
	}
	return out
}

// turnedShape is turnedIn, for shapes said as b's seen.
func turnedShape(b *Box) (way int, lr bool) {
	if b.vstyle == nil {
		return 0, false
	}
	return turnedIn(b)
}

// grow puts a margin round s, a rectangle.
func (s *floatShape) grow(by float32) {
	if by <= 0 {
		return
	}
	s.x0, s.y0, s.x1, s.y1 = s.x0-by, s.y0-by, s.x1+by, s.y1+by
	for i := range s.round {
		s.round[i][0], s.round[i][1] = s.round[i][0]+by, s.round[i][1]+by
	}
}

// fit scales c down, together, where a w×h box's sides haven't room.
func (c *corners) fit(w, h float32) {
	f := float32(1)
	for _, e := range [4][2]float32{{c[0][0] + c[1][0], w}, {c[3][0] + c[2][0], w}, {c[0][1] + c[3][1], h}, {c[1][1] + c[2][1], h}} {
		if e[0] > e[1] {
			f = min(f, e[1]/e[0])
		}
	}
	for i := range c {
		c[i][0], c[i][1] = c[i][0]*f, c[i][1]*f
	}
}

// unturned is where (px, py) of a w×h box as it's seen is in the flow it's
// in, turned as way and lr say (turnedIn's).
func unturned(way int, lr bool, px, py, w, h float32) (x, y float32) {
	switch {
	case way > 0 && !lr:
		return py, w - px
	case way > 0:
		return py, px
	case way < 0:
		return h - py, px
	}
	return px, py
}

// straight is a path as straight edges, closed.
func straight(segs []icon.Seg) [][2]icon.Point {
	var out [][2]icon.Point
	var at, start icon.Point
	line := func(p icon.Point) {
		if p != at {
			out = append(out, [2]icon.Point{at, p})
		}
		at = p
	}
	for _, s := range segs {
		switch s.Op {
		case icon.MoveTo:
			line(start)
			at, start = s.P[0], s.P[0]
		case icon.LineTo:
			line(s.P[0])
		case icon.CubeTo:
			a := at
			const n = 32
			for i := 1; i <= n; i++ {
				t := float64(i) / n
				u := 1 - t
				line(icon.Point{X: u*u*u*a.X + 3*u*u*t*s.P[0].X + 3*u*t*t*s.P[1].X + t*t*t*s.P[2].X,
					Y: u*u*u*a.Y + 3*u*u*t*s.P[0].Y + 3*u*t*t*s.P[1].Y + t*t*t*s.P[2].Y})
			}
		case icon.Close:
			line(start)
		}
	}
	line(start)
	return out
}

// maxShapeCells is how many pixels a picture or path is looked at in.
const maxShapeCells = 1 << 24

// cells are a shape's rows as they're found: pixels of a w×h box, seen as
// the page's lines go (way and lr: turnedIn's).
type cells struct {
	w, h, way int
	lr        bool
	top       int // rows[0]'s
	rows      [][2]float32
}

func newCells(w, h float32, way int, lr bool, top, bottom int) *cells {
	c := &cells{int(w), int(h), way, lr, top, make([][2]float32, max(0, bottom-top))}
	for i := range c.rows {
		c.rows[i] = [2]float32{float32(math.Inf(1)), float32(math.Inf(-1))}
	}
	return c
}

func (c *cells) add(x, y int) {
	switch {
	case c.way > 0 && !c.lr:
		x, y = y, c.w-1-x
	case c.way > 0:
		x, y = y, x
	case c.way < 0:
		x, y = c.h-1-y, x
	}
	if y -= c.top; y >= 0 && y < len(c.rows) {
		r := &c.rows[y]
		r[0], r[1] = min(r[0], float32(x)), max(r[1], float32(x+1))
	}
}

// shape is the rows with a margin round them, from x, y (whole pixels, as
// Chrome has them).
func (c *cells) shape(x, y, margin float32) *floatShape {
	rows := c.rows
	if m := int(math.Ceil(float64(margin))); m > 0 {
		rows = make([][2]float32, len(c.rows))
		for i := range rows {
			rows[i] = [2]float32{float32(math.Inf(1)), float32(math.Inf(-1))}
		}
		for i, r := range c.rows {
			if r[1] <= r[0] || i > 0 && i < len(rows)-1 && c.rows[i-1] == r && c.rows[i+1] == r {
				// (one like those above and below only matters beside itself)
				if r[1] > r[0] {
					rows[i][0], rows[i][1] = min(rows[i][0], r[0]-float32(m)), max(rows[i][1], r[1]+float32(m))
				}
				continue
			}
			for j := max(0, i-m); j < min(len(rows), i+m+1); j++ {
				d := float64(j - i)
				o := float32(math.Floor(math.Sqrt(float64(m)*float64(m) - d*d)))
				rows[j][0], rows[j][1] = min(rows[j][0], r[0]-o), max(rows[j][1], r[1]+o)
			}
		}
	}
	y += float32(c.top)
	return &floatShape{x0: x, y0: y, x1: x, y1: y + float32(len(rows)), rows: rows}
}

// pathShape is a path's, in the w×h box (as it's seen) at x, y of b.
func pathShape(b *Box, segs []icon.Seg, evenOdd bool, x, y, w, h float32, way int, lr bool, margin float32) *floatShape {
	const far = 1 << 20
	x0, y0, x1, y1 := float64(far), float64(far), -float64(far), -float64(far)
	for _, s := range segs {
		n := map[icon.Op]int{icon.CubeTo: 3, icon.Close: 0}
		k, ok := n[s.Op]
		if !ok {
			k = 1
		}
		for _, p := range s.P[:k] {
			x0, y0, x1, y1 = min(x0, p.X), min(y0, p.Y), max(x1, p.X), max(y1, p.Y)
		}
	}
	// Within the margin box, seen from its own.
	fw, fh := float64(b.W+b.M[1]+b.M[3]), float64(b.H+b.M[0]+b.M[2])
	if way != 0 {
		fw, fh = fh, fw
	}
	x0, y0 = math.Floor(max(x0, -fw)), math.Floor(max(y0, -fh))
	x1, y1 = math.Ceil(min(x1, 2*fw)), math.Ceil(min(y1, 2*fh))
	W, H := int(x1-x0), int(y1-y0)
	if W <= 0 || H <= 0 || W > maxShapeCells/H {
		return &floatShape{rows: [][2]float32{}}
	}
	cv := icon.NewCanvas(W, H)
	cov := cv.Mask()
	cv.CoverageInto(cov, segs, icon.Affine{1, 0, 0, 1, -x0, -y0}, evenOdd)
	// (its margin goes above it, and not below, in Chrome)
	top := -int(math.Ceil(float64(margin)))
	bottom := int(y1)
	if way != 0 {
		top, bottom = min(top, -int(fw)), 2*int(fw)
	}
	c := newCells(w, h, way, lr, top+min(0, int(y0)), bottom)
	for i, v := range cov {
		if v*255 >= 1 {
			c.add(i%W+int(x0), i/W+int(y0))
		}
	}
	return c.shape(x, y, margin)
}

// pictureShape is float b's shape by the picture im: nil if it's not to be
// had (its margin box, then).
func (l *Layout) pictureShape(b *Box, im *style.Image, margin float32) *floatShape {
	x, y, w, h := edgeBox(b, 0, 0, b.W, b.H, "content-box")
	x, y = x+b.M[3], y+b.M[0]
	way, lr := turnedShape(b)
	if way != 0 {
		w, h = h, w
	}
	iw, ih := w, h
	if im.URL != "" {
		if l.Images == nil || l.ShapeImage == nil {
			return nil
		}
		nw, nh, ok := l.Images(im.URL)
		if !ok {
			return nil
		}
		iw, ih = float32(nw), float32(nh)
		if im.Density > 0 {
			iw, ih = iw/im.Density, ih/im.Density
		}
		z := b.Style.EffectiveZoom()
		iw, ih = iw*z, ih*z
		if l.Unsized != nil {
			if q, un := l.Unsized(im.URL); un {
				if iw, ih = w, h; q > 0 {
					iw, ih = min(w, h*q), min(h, w/q)
				}
			}
		}
	}
	ox, oy := float32(0), float32(0)
	if r := b.Replaced; r != nil && r.Control == "" && im.URL != "" {
		// (as big as what the element shows)
		nw, nh := iw, ih
		if l.Images != nil && r.URL != "" {
			if w, h, ok := l.Images(r.URL); ok {
				nw, nh = float32(w), float32(h)
			}
		}
		ox, oy, iw, ih = fitted(b.Style, nw, nh, 0, 0, w, h)
	}
	W, H := int(iw+0.5), int(ih+0.5)
	if W <= 0 || H <= 0 || W > maxShapeCells/H {
		return &floatShape{rows: [][2]float32{}}
	}
	var pix []byte
	pw, ph := W, H
	switch {
	case im.URL != "":
		pw, ph, pix = l.ShapeImage(im.URL, W, H)
	case im.Grad != nil:
		pix = gradientPixels(im.Grad, float64(iw), float64(ih), W, H)
	}
	if pw <= 0 || ph <= 0 || len(pix) < 4*pw*ph {
		return nil
	}
	m := int(math.Ceil(float64(margin)))
	reach := H
	if way != 0 {
		reach = max(W, int(w))
	}
	c := newCells(w, h, way, lr, -m, reach+m+int(max(ox, oy, 0)))
	at := byte(b.Style.OutsideAlpha * 255)
	for py := range H {
		row := py * ph / H * pw
		for px := range W {
			if pix[4*(row+px*pw/W)+3] > at {
				c.add(px+int(ox), py+int(oy))
			}
		}
	}
	return c.shape(x, y, margin)
}

// shapeReady says how far the picture b's shape is of is had (0: b has none
// of those).
func (l *Layout) shapeReady(b *Box) int {
	o := b.Style.Outside
	if o == nil || o.Image == nil || o.Image.URL == "" || l.Images == nil || l.ShapeImage == nil || b.Style.Float == "" || b.Style.Float == "none" {
		return 0
	}
	_, _, ok := l.Images(o.Image.URL)
	switch w, _, _ := l.ShapeImage(o.Image.URL, 0, 0); {
	case !ok:
		return 1
	case w == 0:
		return 2
	}
	return 3
}
