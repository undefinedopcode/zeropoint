package layout

import (
	"fmt"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"math"
	"slices"
	"strings"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Box decorations: backgrounds (colours, images, gradients), borders of
// every style, shadows and outlines. What the renderer draws directly
// (rectangles, boxes with circular corners and one solid border, shadows,
// images, tiled) is drawn so; the rest (elliptical corners, styled or
// mixed borders round corners, gradients) is drawn on the CPU into
// images, cached on the page between frames.

// PaintImages is how painting gets the images a page shows.
type PaintImages interface {
	// Natural is an image's natural size in CSS px (ok false until it's
	// arrived, or if it has none).
	Natural(url string) (w, h float32, ok bool) // w < 0: it couldn't be loaded
	// Pixels is an image's pixels for drawing at about w×h device pixels
	// (vector images are drawn at that size), nil until they've arrived.
	Pixels(url string, w, h int) *zp.ImageData
}

// SpillImages, where painting's images have it, draws an SVG with
// overflow: visible: w×h, with room pixels more at the top, right, bottom
// and left for what's painted outside that (none: draw it as any other).
type SpillImages interface {
	Spill(url string, w, h int) (img *zp.ImageData, room [4]int)
}

// SizelessImages, where painting's images have it, says when an image
// has not both a natural width and height (an SVG without them), and which
// it has (0: not that one), and its ratio, if it has one: Natural gives
// the default object size, which an image element is drawn at, but a
// background is sized from the box.
type SizelessImages interface {
	Sizeless(url string) (w, h, ratio float32, sizeless bool)
}

// PaintFrames is a PaintImages that also paints frames: an iframe's
// document, into its content box (the painter's origin and size are the
// box's; x, y are where the box is in the view).
type PaintFrames interface {
	PaintFrame(iframe *dom.Node, p *zp.Painter, x, y float32)
}

// cached is an image the painter drew, and when it was last used.
type cached struct {
	img  *zp.ImageData
	used int
	size int
}

// raster is an image drawn by draw (w×h premultiplied pixels), cached
// under key.
func (pt *painter) raster(key string, w, h int, draw func() []byte) *render.ImageSource {
	pg := pt.pg
	if pg.cache == nil {
		pg.cache = map[string]*cached{}
	}
	c := pg.cache[key]
	if c == nil {
		pix := draw()
		if pix == nil {
			return nil
		}
		c = &cached{img: zp.NewImageRGBA(w, h, pix), size: len(pix)}
		pg.cache[key] = c
		pg.cacheBytes += c.size
	}
	c.used = pg.paints
	return canvasx.Source(c.img)
}

// trimCache drops cached images not used for a while, or the oldest
// when there are too many.
func (pg *Page) trimCache() {
	for k, c := range pg.cache {
		if pg.paints-c.used > 120 || pg.cacheBytes > 96<<20 && pg.paints-c.used > 2 {
			pg.cacheBytes -= c.size
			delete(pg.cache, k)
		}
	}
}

// dev is a rectangle in the document as device pixels in the target.
func (pt *painter) dev(x, y, w, h float32) render.Rect {
	t := pt.t
	return render.Rect{X: t.X + (x+pt.dx)*t.Scale, Y: t.Y + (y+pt.dy)*t.Scale, W: w * t.Scale, H: h * t.Scale}
}

// snap is a box in the document moved onto whole device pixels, as
// Chrome draws one: each edge goes to the nearest, so boxes that touch
// still do, and what's in a picture stays sharp. What transforms move it
// by isn't rounded: something sliding slides smoothly.
func (pt *painter) snap(x, y, w, h float32) (float32, float32, float32, float32) {
	t := pt.t
	if pt.from.Scale > 0 {
		t = pt.from // (as Chrome does: before it's scaled)
	}
	k := float64(t.Scale)
	if k <= 0 {
		return x, y, w, h
	}
	x, w = snapped(x, w, float64(t.X)+float64(pt.dx-pt.tx)*k, k)
	y, h = snapped(y, h, float64(t.Y)+float64(pt.dy-pt.ty)*k, k)
	return x, y, w, h
}

// snapped is snap along one axis, 0 being at o in device pixels.
func snapped(at, size float32, o, k float64) (float32, float32) {
	const eps = 1.0 / 128 // (floats a little under a half are one)
	a := o + float64(at)*k
	p0, p1 := math.Floor(a+0.5+eps), math.Floor(a+float64(size)*k+0.5+eps)
	if p0 == p1 && float64(size)*k > 1.0/16 {
		p1++ // (thin, not gone)
	}
	return float32((p0 - o) / k), float32((p1 - p0) / k)
}

// ------------------------------------------------------------- corners --

// corners are a box's corner radii, each horizontal and vertical: top
// left, top right, bottom right, bottom left.
type corners [4][2]float32

// cornersOf are b's radii for a w×h border box, scaled down together
// where adjacent ones would overlap (CSS Backgrounds 3 §5.5).
func cornersOf(b *Box, w, h float32) corners {
	var c corners
	if b.Style.BorderShape != nil && b.Kind != Inline {
		return c // (it has none, then)
	}
	any := false
	for i := range 4 {
		r := b.Style.Radius[i]
		c[i] = [2]float32{max(0, r[0].Resolve(w)), max(0, r[1].Resolve(h))}
		if c[i][0] <= 0 || c[i][1] <= 0 {
			c[i] = [2]float32{}
		} else {
			any = true
		}
	}
	if !any {
		return c
	}
	f := float32(1)
	for _, s := range [][3]float32{
		{c[0][0] + c[1][0], w}, {c[3][0] + c[2][0], w}, // top, bottom
		{c[0][1] + c[3][1], h}, {c[1][1] + c[2][1], h}, // left, right
	} {
		if s[0] > s[1] && s[0] > 0 {
			f = min(f, s[1]/s[0])
		}
	}
	if f < 1 {
		for i := range c {
			c[i][0] *= f
			c[i][1] *= f
		}
	}
	if k, ok := b.Style.CornerShapes(); ok {
		c.curved(k, w, h)
	}
	return c
}

// inset is the radii of a box inside this one by t, r, b, l.
// outset are c, a w×h box's, for one by further out every way (in, if
// it's less than 0). Small radii grow less than the box does, and square
// corners not at all, so that they keep their looks (CSS Backgrounds 3
// §6.1.1).
func (c corners) outset(by, w, h float32) corners {
	if by <= 0 {
		return c.inset(-by, -by, -by, -by)
	}
	for i, r := range c {
		cover := float32(0)
		if w > 0 && h > 0 {
			cover = min(2*r[0]/w, 2*r[1]/h)
		}
		for j, v := range r {
			if v <= by && cover <= 1 {
				u := 1 - v/by
				c[i][j] = v + by*(1-u*u*u*(1-cover*cover*cover))
			} else {
				c[i][j] = v + by
			}
		}
	}
	return c
}

// clip is a clip to r with corners c, k device pixels to a CSS pixel:
// those that are rounded all as much as the most rounded, circularly.
func (c corners) clip(r render.Rect, k float32) render.Clip {
	cl := render.Clip{Rect: r}
	for i, v := range c {
		if cl.Radius = max(cl.Radius, v[0]*k); v[0] <= 0 {
			cl.Square |= 1 << i
		}
	}
	if cl.Radius <= 0 {
		cl.Square = 0
	}
	return cl
}

// plain says whether the renderer's boxes can have corners c in a w×h box:
// circular ones no more than half of it.
func (c corners) plain(w, h float32) bool {
	return c.circular() && max(c[0][0], c[1][0], c[2][0], c[3][0]) <= min(w, h)/2+0.01
}

// dev are c in device pixels, k to a CSS pixel, for a shadow.
func (c corners) dev(k float32) render.Corners {
	for i := range c {
		c[i][0] *= k
		c[i][1] *= k
	}
	return render.Corners(c)
}

func (c corners) inset(t, r, b, l float32) corners {
	in := [4][2]float32{{l, t}, {r, t}, {r, b}, {l, b}}
	var out corners
	for i := range 4 {
		out[i] = [2]float32{max(0, c[i][0]-in[i][0]), max(0, c[i][1]-in[i][1])}
		if out[i][0] == 0 || out[i][1] == 0 {
			out[i] = [2]float32{}
		}
	}
	return out
}

// has says whether a point of a w×h box is inside its corners.
func (c corners) has(x, y, w, h float32) bool {
	if c.zero() {
		return true
	}
	for i, r := range c {
		dx, dy := x, y // how far in from the corner
		if i == 1 || i == 2 {
			dx = w - x
		}
		if i >= 2 {
			dy = h - y
		}
		if dx < r[0] && dy < r[1] {
			u, v := (r[0]-dx)/r[0], (r[1]-dy)/r[1]
			return u*u+v*v <= 1
		}
	}
	return true
}

func (c corners) zero() bool { return c == corners{} }

// ratio is the corners' common width-to-height ratio (0 if they have
// none, or none are rounded).
func (c corners) ratio() float32 {
	q := float32(0)
	for _, r := range c {
		if r[0] <= 0 {
			continue
		}
		if rq := r[0] / r[1]; q == 0 {
			q = rq
		} else if math.Abs(float64(rq/q-1)) > 0.01 {
			return 0
		}
	}
	return q
}

// elliptic draws an image clipped to a rectangle (device px) with
// elliptical corners c, all q times as wide as tall: squashed q times
// taller in a layer, where the corners are circular, which is squashed
// back as it's composited. whole says the image fills the rectangle.
func (pt *painter) elliptic(im render.Image, clip render.Rect, c corners, q float32, whole bool) {
	l := pt.t.List
	k := pt.t.Scale
	y0 := clip.Y
	stretch := func(r render.Rect) render.Rect {
		return render.Rect{X: r.X, Y: y0 + (r.Y-y0)*q, W: r.W, H: r.H * q}
	}
	outer := l.Clip()
	mark := l.Mark()
	ly := l.BeginLayer(render.Rect{})
	l.ResetClip(render.Clip{Rect: render.Rect{X: -1e6, Y: -1e6, W: 2e6, H: 2e6}})
	im.Rect, im.Tile = stretch(im.Rect), stretch(im.Tile)
	sc := stretch(clip)
	r := c.radii()
	if whole && max(r[0], r[1], r[2], r[3])*k <= min(sc.W, sc.H)/2+0.01 {
		im.Radii = render.Radii{r[0] * k, r[1] * k, r[2] * k, r[3] * k}
		l.AddImage(im)
	} else {
		l.PushClip(c.clip(sc, k))
		l.AddImage(im)
		l.PopClip()
	}
	l.PopClip()
	b := l.Bounds(mark)
	ly2 := &l.Layers[ly]
	ly2.Rect = render.Rect{X: b.X - 2, Y: b.Y - 2, W: b.W + 4, H: b.H + 4}
	ly2.Transform = [6]float32{1, 0, 0, 1 / q, 0, y0 - y0/q}
	ly2.Clip = outer
	l.EndLayer(ly, 1)
}

// crossed is path for corners that go past each other, as an inner edge's
// do when it's smaller than a corner of the outer: what's inside them all.
func (c corners) crossed(x, y, w, h float32, k, ox, oy float64) []icon.Seg {
	X, Y, W, H := float64(x)*k-ox, float64(y)*k-oy, float64(w)*k, float64(h)*k
	in := []icon.Point{{X: X, Y: Y}, {X: X + W, Y: Y}, {X: X + W, Y: Y + H}, {X: X, Y: Y + H}}
	for i, r := range c {
		rx, ry := float64(r[0])*k, float64(r[1])*k
		if rx <= 0 || ry <= 0 {
			continue
		}
		sx, sy := -1.0, -1.0 // out from the corner's middle
		cx, cy := X+rx, Y+ry
		if i == 1 || i == 2 {
			sx, cx = 1, X+W-rx
		}
		if i >= 2 {
			sy, cy = 1, Y+H-ry
		}
		const n = 64
		for j := range n + 1 { // cut by each of the curve's tangents
			sin, cos := math.Sincos(float64(j) / n * math.Pi / 2)
			nx, ny := sx*cos/rx, sy*sin/ry
			far := func(p icon.Point) float64 { return (p.X-cx)*nx + (p.Y-cy)*ny - 1 }
			var out []icon.Point
			for q, p := range in {
				to := in[(q+1)%len(in)]
				a, b := far(p), far(to)
				if a <= 0 {
					out = append(out, p)
				}
				if a < 0 && b > 0 || a > 0 && b < 0 {
					u := a / (a - b)
					out = append(out, icon.Point{X: p.X + (to.X-p.X)*u, Y: p.Y + (to.Y-p.Y)*u})
				}
			}
			in = out
		}
	}
	if len(in) < 3 {
		return nil
	}
	s := []icon.Seg{{Op: icon.MoveTo, P: [3]icon.Point{in[0]}}}
	for _, p := range in[1:] {
		s = append(s, icon.Seg{Op: icon.LineTo, P: [3]icon.Point{p}})
	}
	return append(s, icon.Seg{Op: icon.Close})
}

// circular says whether every corner is a quarter circle (or square).
func (c corners) circular() bool {
	for _, r := range c {
		if math.Abs(float64(r[0]-r[1])) > 0.01 {
			return false
		}
	}
	return true
}

func (c corners) radii() [4]float32 {
	return [4]float32{c[0][0], c[1][0], c[2][0], c[3][0]}
}

// path is a rounded rectangle's outline, in device pixels from (ox, oy).
func (c corners) path(x, y, w, h float32, k, ox, oy float64) []icon.Seg {
	if max(c[0][0]+c[1][0]-w, c[3][0]+c[2][0]-w, c[0][1]+c[3][1]-h, c[1][1]+c[2][1]-h) > 0.01 {
		return c.crossed(x, y, w, h, k, ox, oy)
	}
	X, Y := float64(x)*k-ox, float64(y)*k-oy
	W, H := float64(w)*k, float64(h)*k
	const m = 0.5522847498
	r := func(i int) (float64, float64) { return float64(c[i][0]) * k, float64(c[i][1]) * k }
	p := func(px, py float64) icon.Point { return icon.Point{X: px, Y: py} }
	var s []icon.Seg
	move := func(a icon.Point) { s = append(s, icon.Seg{Op: icon.MoveTo, P: [3]icon.Point{a}}) }
	line := func(a icon.Point) { s = append(s, icon.Seg{Op: icon.LineTo, P: [3]icon.Point{a}}) }
	cube := func(a, b, e icon.Point) { s = append(s, icon.Seg{Op: icon.CubeTo, P: [3]icon.Point{a, b, e}}) }
	rx, ry := r(0)
	move(p(X+rx, Y))
	rx, ry = r(1)
	line(p(X+W-rx, Y))
	if rx > 0 {
		cube(p(X+W-rx+m*rx, Y), p(X+W, Y+ry-m*ry), p(X+W, Y+ry))
	}
	rx, ry = r(2)
	line(p(X+W, Y+H-ry))
	if rx > 0 {
		cube(p(X+W, Y+H-ry+m*ry), p(X+W-rx+m*rx, Y+H), p(X+W-rx, Y+H))
	}
	rx, ry = r(3)
	line(p(X+rx, Y+H))
	if rx > 0 {
		cube(p(X+rx-m*rx, Y+H), p(X, Y+H-ry+m*ry), p(X, Y+H-ry))
	}
	rx, ry = r(0)
	line(p(X, Y+ry))
	if rx > 0 {
		cube(p(X, Y+ry-m*ry), p(X+rx-m*rx, Y), p(X+rx, Y))
	}
	s = append(s, icon.Seg{Op: icon.Close})
	return s
}

// pixelBox is the whole device pixels covering a document rectangle (with
// room round it), its origin and size.
func (pt *painter) pixelBox(x, y, w, h, pad float32) (ox, oy float64, pw, ph int) {
	r := pt.dev(x-pad, y-pad, w+2*pad, h+2*pad)
	ox, oy = math.Floor(float64(r.X)), math.Floor(float64(r.Y))
	pw = int(math.Ceil(float64(r.X+r.W))-ox) + 1
	ph = int(math.Ceil(float64(r.Y+r.H))-oy) + 1
	return
}

// tooBig says whether a CPU-drawn image would be unreasonably large.
func tooBig(pw, ph int) bool {
	return pw <= 0 || ph <= 0 || pw*ph > 4096*4096 || pw > 8192 || ph > 8192
}

// fillShape fills a rounded rectangle (document coordinates) with a
// colour: through the renderer when its corners are circular, else drawn
// on the CPU.
func (pt *painter) fillShape(x, y, w, h float32, c corners, col style.Color) {
	if col.A <= 0 || w <= 0 || h <= 0 {
		return
	}
	if c.zero() {
		pt.p.Rect(x+pt.dx, y+pt.dy, w, h, zc(col))
		return
	}
	if c.plain(w, h) {
		pt.p.Box(x+pt.dx, y+pt.dy, w, h, zp.BoxStyle{Fill: zc(col), Radius: c.radii()})
		return
	}
	pt.cpuShape(x, y, w, h, fmt.Sprintf("fill|%v|%v", c, col), func(cv *icon.Canvas, k, ox, oy float64) {
		cv.Fill(c.path(x, y, w, h, k, ox, oy), icon.Identity, false, icon.Paint{Color: rgba(col)})
	})
}

// cpuShape draws something on the CPU over a document rectangle (key
// says what, apart from where it is in a pixel and its size) and draws
// the image there.
func (pt *painter) cpuShape(x, y, w, h float32, key string, draw func(cv *icon.Canvas, k, ox, oy float64)) {
	ox, oy, pw, ph := pt.pixelBox(x, y, w, h, 1)
	if tooBig(pw, ph) || !pt.visible(x, y, w, h) {
		return
	}
	k := float64(pt.t.Scale)
	// The image depends on where the shape falls within a pixel.
	r := pt.dev(x, y, w, h)
	fx, fy := float64(r.X)-ox, float64(r.Y)-oy
	full := fmt.Sprintf("%s|%.2f|%.2f|%.3f|%.3f|%dx%d|%g", key, fx, fy, w, h, pw, ph, k)
	src := pt.raster(full, pw, ph, func() []byte {
		cv := icon.NewCanvas(pw, ph)
		// Paths are in device px from the image's corner.
		draw(cv, k, ox-float64(pt.t.X)-float64(pt.dx)*k, oy-float64(pt.t.Y)-float64(pt.dy)*k)
		return cv.Bytes()
	})
	if src == nil {
		return
	}
	pt.t.List.AddImage(render.Image{Rect: render.Rect{X: float32(ox), Y: float32(oy), W: float32(pw), H: float32(ph)}, Src: src, Opacity: pt.t.Opacity})
}

func rgba(c style.Color) icon.RGBA {
	return icon.RGBA{R: c.R * c.A, G: c.G * c.A, B: c.B * c.A, A: c.A}
}

// ---------------------------------------------------------- backgrounds --

// edgeBox is a box inside the border box x, y, w, h: its border box,
// padding box or content box.
func edgeBox(b *Box, x, y, w, h float32, which string) (float32, float32, float32, float32) {
	switch which {
	case "padding-box":
		return x + b.B[3], y + b.B[0], w - b.B[1] - b.B[3], h - b.B[0] - b.B[2]
	case "content-box", "fill-box": // (a mask's: as for what isn't SVG's)
		return x + b.B[3] + b.P[3], y + b.B[0] + b.P[0], w - b.B[1] - b.B[3] - b.P[1] - b.P[3], h - b.B[0] - b.B[2] - b.P[0] - b.P[2]
	}
	return x, y, w, h
}

func edgeCorners(b *Box, c corners, which string) corners {
	switch which {
	case "padding-box":
		return c.inset(b.B[0], b.B[1], b.B[2], b.B[3])
	case "content-box", "fill-box":
		return c.inset(b.B[0]+b.P[0], b.B[1]+b.P[1], b.B[2]+b.P[2], b.B[3]+b.P[3])
	}
	return c
}

// background paints a box's background: its colour, then its images
// from the bottom layer up. text paints the text in it, for a background
// clipped to that.
func (pt *painter) background(x, y, w, h float32, b *Box, text func()) {
	bg := b.Style.Background
	if bg.Color.A == 0 && len(bg.Layers) == 0 || w <= 0 || h <= 0 {
		return
	}
	c := cornersOf(b, w, h)
	if r := ringOf(b, w, h); r != nil {
		pt.ringBackground(x, y, w, h, b, r, text)
		return
	}
	// Corners of other shapes: all of it's drawn through them, or each part
	// if they aren't clipped alike.
	ct := contourOf(b, w, h)
	shaped := func(clip string) func() {
		if ct == nil || strings.Contains(clip, "text") || strings.Contains(clip, "border-area") {
			return func() {}
		}
		return pt.pushContour(x, y, ct, pt.contourInset(b, w, h, clip))
	}
	if ct != nil {
		c = corners{}
		if len(bg.Layers) == 0 && !strings.Contains(bg.Clip, "text") && !strings.Contains(bg.Clip, "border-area") {
			pt.fillContour(x, y, ct, pt.contourInset(b, w, h, bg.Clip), bg.Color)
			return
		}
		if !slices.ContainsFunc(bg.Layers, func(l style.BgLayer) bool { return l.Clip != bg.Clip }) {
			end := shaped(bg.Clip)
			defer end()
			ct = nil
		}
	}
	// (background-blend-mode: the layers mix with each other and the
	// colour, not with what's under the box)
	var modes []string
	if m := b.Style.SaidValue("background-blend-mode"); m != "" && len(bg.Layers) > 0 && m != "normal" {
		modes = strings.Split(m, ", ")
	}
	l := pt.t.List
	var area render.Rect
	group := -1
	if modes != nil {
		r, ok := pt.shown(x, y, w, h)
		if !ok {
			return
		}
		area, group = r, l.BeginLayer(r)
	}
	// background-attachment: local: a layer is of all there is in b, scrolled
	// with it, and is seen in its padding box.
	local := func(at string, f func(x, y, w, h float32, c corners)) {
		if at != "local" || !scrolls(b) {
			f(x, y, w, h, c)
			return
		}
		px, py, pw, ph := edgeBox(b, x, y, w, h, "padding-box")
		ew, eh := Extent(b)
		ox, oy := pt.pg.movedBy(b)
		vx, vy := px-ox, py-oy
		right, bottom := startsAt(b)
		if way, lr := turnedIn(b); way != 0 {
			ew, eh = eh, ew
			bottom = bottom != lr
		}
		if right {
			vx += pw - ew
		}
		if bottom {
			vy += ph - eh
		}
		in := edgeCorners(b, c, "padding-box")
		pt.pushClipR(px, py, pw, ph, in)
		f(vx-b.B[3], vy-b.B[0], ew+b.B[1]+b.B[3], eh+b.B[0]+b.B[2], corners{})
		pt.popClip()
	}
	if bg.Color.A > 0 {
		at := b.Style.SaidValue("background-attachment")
		if n := len(bg.Layers); n > 0 {
			at = bg.Layers[n-1].Attachment
		}
		end := shaped(bg.Clip)
		pt.clipped(x, y, w, h, b, bg.Clip, text, func() {
			local(at, func(x, y, w, h float32, c corners) {
				cx, cy, cw, ch := edgeBox(b, x, y, w, h, bg.Clip)
				pt.fillShape(cx, cy, cw, ch, edgeCorners(b, c, bg.Clip), bg.Color)
			})
		})
		end()
	}
	for i := len(bg.Layers) - 1; i >= 0; i-- {
		draw := func() {
			defer shaped(bg.Layers[i].Clip)()
			pt.clipped(x, y, w, h, b, bg.Layers[i].Clip, text, func() {
				local(bg.Layers[i].Attachment, func(x, y, w, h float32, c corners) { pt.upright(&bg.Layers[i], b, x, y, w, h, c) })
			})
		}
		if modes == nil || blendOf(modes[i%len(modes)]) == render.BlendNormal {
			draw()
			continue
		}
		ly := l.BeginLayer(area)
		draw()
		l.EndLayer(ly, 1)
		l.Layers[ly].Blend = blendOf(modes[i%len(modes)])
	}
	if group >= 0 {
		l.EndLayer(group, 1)
	}
}

// clipped runs draw, which paints a background of the border box x, y,
// w, h, with what it paints kept only where background-clip's border-area
// (the borders' shape) and text (what text paints) are, if clip says so.
func (pt *painter) clipped(x, y, w, h float32, b *Box, clip string, text, draw func()) {
	area, ink := strings.Contains(clip, "border-area"), strings.Contains(clip, "text")
	if !area && !ink {
		draw()
		return
	}
	if !pt.visible(x, y, w, h) {
		return
	}
	r, ok := pt.shown(x, y, w, h)
	if !ok {
		return
	}
	l := pt.t.List
	group := l.BeginLayer(r)
	draw()
	keep := l.BeginLayer(r)
	if area {
		pt.borderArea(x, y, w, h, b)
	}
	if ink {
		was, op, outlines := pt.ink, pt.t.Opacity, pt.outlines
		pt.ink, pt.t.Opacity = true, 1
		text()
		pt.ink, pt.t.Opacity, pt.outlines = was, op, outlines
	}
	n := len(l.Batches)
	l.EndLayer(keep, 1)
	if len(l.Batches) < n { // (nothing to keep it to)
		l.EndLayer(group, 0)
		return
	}
	l.Layers[keep].In = true
	l.EndLayer(group, 1)
}

// inked paints the text in b that background-clip: text keeps a background
// to, as Chrome does: all that's in its flow, where it was laid out,
// whatever effects, clips or transforms it's under, but nothing that's
// placed, nor a float that's a layer.
func (pt *painter) inked(b *Box) {
	if b.cols != nil {
		pt.inColumns(b, func() { pt.inkedIn(b) })
		return
	}
	pt.inkedIn(b)
}

func (pt *painter) inkedIn(b *Box) {
	if b.Marker != nil {
		pt.lines(b.Marker)
	}
	pt.lines(b)
	eachBlock(b, func(c *Box) {
		if isAbs(c) || isFloat(c) && layer(c) {
			return
		}
		dx, dy := pt.dx, pt.dy
		sx, sy := pt.sticky(c)
		ox, oy := float32(0), float32(0)
		if pt.clips(c) {
			ox, oy = pt.pg.movedBy(c)
		}
		pt.dx, pt.dy = dx+sx-ox, dy+sy-oy
		pt.inked(c)
		pt.dx, pt.dy = dx, dy
	})
}

// shown is the whole pixels of the window that x, y, w, h covers, of
// what shows of it; false: none does.
func (pt *painter) shown(x, y, w, h float32) (render.Rect, bool) {
	r := pt.dev(x, y, w, h)
	x0, y0 := float32(math.Floor(float64(r.X))), float32(math.Floor(float64(r.Y)))
	r = render.Rect{X: x0, Y: y0, W: float32(math.Ceil(float64(r.X+r.W))) - x0, H: float32(math.Ceil(float64(r.Y+r.H))) - y0}
	l := pt.t.List
	if c := l.Clip().Rect; !c.Empty() {
		// (no more than what shows)
		x1, y1 := float32(math.Ceil(float64(min(r.X+r.W, c.X+c.W)))), float32(math.Ceil(float64(min(r.Y+r.H, c.Y+c.H))))
		r.X, r.Y = float32(math.Floor(float64(max(r.X, c.X)))), float32(math.Floor(float64(max(r.Y, c.Y))))
		r.W, r.H = x1-r.X, y1-r.Y
	}
	if pt.cull == nil {
		v := pt.t
		x1, y1 := min(r.X+r.W, v.X+pt.vw*v.Scale+1), min(r.Y+r.H, v.Y+pt.vh*v.Scale+1)
		r.X, r.Y = max(r.X, float32(math.Floor(float64(v.X)))), max(r.Y, float32(math.Floor(float64(v.Y))))
		r.W, r.H = float32(math.Ceil(float64(x1)))-r.X, float32(math.Ceil(float64(y1)))-r.Y
	}
	if r.W <= 0 || r.H <= 0 {
		return r, false
	}
	return r, true
}

// borderArea paints the shape of box b's borders, opaque, whatever their
// colours.
func (pt *painter) borderArea(x, y, w, h float32, b *Box) {
	var sd [4]side
	any := false
	for i := range 4 {
		bs := b.Style.Border[i]
		if b.flipped && i%2 == 0 {
			bs = b.Style.Border[2-i]
		}
		if bs.Width > 0 && bs.Style != "none" && bs.Style != "hidden" {
			st := bs.Style
			switch st {
			case "inset", "outset", "groove", "ridge":
				st = "solid"
			}
			sd[i], any = side{st, bs.Width, style.Color{A: 1}}, true
		}
	}
	if ct := contourOf(b, w, h); ct != nil && any {
		pt.contourBorder(x, y, ct, [4]float32{}, sd)
	} else if any && w > 0 && h > 0 {
		pt.drawBorder(x, y, w, h, sd, cornersOf(b, w, h))
	}
}

// lineText paints the text of inline box b on line ln.
func (pt *painter) lineText(ln *Line, b *Box) {
	for i := range ln.Frags {
		f := &ln.Frags[i]
		if f.hidden || f.Box != b && !within(f.Box, b) {
			continue
		}
		switch f.Kind {
		case FragText:
			pt.text(f)
		case FragAtomic:
			if !layer(f.Box) {
				pt.atomic(f.Box)
			}
		}
	}
}

// bgLayer paints one background image.
func (pt *painter) bgLayer(l *style.BgLayer, b *Box, x, y, w, h float32, c corners) {
	pt.bgLayerArea(l, b, x, y, w, h, c, [4]float32{0, 0, -1, -1})
}

// bgLayerArea paints one background image of a border box x, y, w, h
// over area (its clip box when area's width is negative).
func (pt *painter) bgLayerArea(l *style.BgLayer, b *Box, x, y, w, h float32, c corners, area [4]float32) {
	if l.Image.URL == "" && l.Image.Grad == nil || pt.images == nil && l.Image.URL != "" {
		return
	}
	origin := l.Origin
	if origin == "" {
		origin = "padding-box"
	}
	ox, oy, ow, oh := edgeBox(b, x, y, w, h, origin)
	if l.Attachment == "fixed" && !movedApart(b) {
		ox, oy, ow, oh = -pt.dx, -pt.dy, pt.vw, pt.vh
	}
	cx, cy, cw, ch := edgeBox(b, x, y, w, h, l.Clip)
	cc := edgeCorners(b, c, l.Clip)
	if area[2] >= 0 {
		cx, cy, cw, ch = area[0], area[1], area[2], area[3]
		cc = corners{}
	}
	if cw <= 0 || ch <= 0 || !pt.visible(cx, cy, cw, ch) {
		return
	}
	im, px, py, tw, th, ok := pt.bgImage(b, l, ox, oy, ow, oh, cx, cy, cw, ch)
	if !ok {
		return
	}
	src := im.Src
	whole := im.Rect == pt.dev(cx, cy, cw, ch) // it fills the clip box
	// Spaced repeats: as many whole tiles as fit, the space shared
	// between them; drawn one by one (the renderer's repeats are
	// unspaced).
	xs, xok := spaced(l.RepeatX, px, tw, ox, ow, cx, cw)
	ys, yok := spaced(l.RepeatY, py, th, oy, oh, cy, ch)
	if (xok || yok) && len(xs)*len(ys) <= 1024 {
		pt.t.List.PushClip(cc.clip(pt.dev(cx, cy, cw, ch), pt.t.Scale))
		defer pt.t.List.PopClip()
		for _, ty := range ys {
			for _, tx := range xs {
				r := pt.dev(tx, ty, tw, th)
				pt.t.List.AddImage(render.Image{Rect: r, Src: src, Opacity: pt.t.Opacity})
			}
		}
		return
	}
	if q := cc.ratio(); q > 0 && q != 1 {
		pt.elliptic(im, pt.dev(cx, cy, cw, ch), cc, q, whole)
		return
	}
	if !cc.zero() {
		// The clip box's corners (circular, near enough, for images).
		k := pt.t.Scale
		if whole && cc.plain(cw, ch) {
			r := cc.radii()
			im.Radii = render.Radii{r[0] * k, r[1] * k, r[2] * k, r[3] * k}
		} else {
			pt.t.List.PushClip(cc.clip(pt.dev(cx, cy, cw, ch), k))
			defer pt.t.List.PopClip()
		}
	}
	pt.t.List.AddImage(im)
}

// bgImage is a background (or mask) layer's image for an origin box and
// a clip box (in the document): where its first tile is, and how big.
func (pt *painter) bgImage(b *Box, l *style.BgLayer, ox, oy, ow, oh, cx, cy, cw, ch float32) (im render.Image, px, py, tw, th float32, ok bool) {
	// Its natural size, if any: maybe only one way, or only a ratio.
	var nw, nh, ratio float32
	url := pictureURL(b.Style, &l.Image)
	if url != "" {
		var ok bool
		nw, nh, ok = pt.images.Natural(url)
		if !ok {
			return im, 0, 0, 0, 0, false
		}
		if nw > 0 && nh > 0 {
			ratio = nw / nh
		}
		if d := l.Image.Density; d > 0 {
			nw, nh = nw/d, nh/d
		}
		if si, ok := pt.images.(SizelessImages); ok {
			if w, h, r, sizeless := si.Sizeless(url); sizeless {
				nw, nh, ratio = w, h, r
			}
		}
	}
	tw, th = bgSize(l, max(0, ow), max(0, oh), nw, nh, ratio)
	if tw <= 0 || th <= 0 {
		return im, 0, 0, 0, 0, false
	}
	rx, ry := l.RepeatX != "no-repeat", l.RepeatY != "no-repeat"
	sized := l.SizeKw == "cover" || l.SizeKw == "contain"
	if l.RepeatX == "round" && tw < ow {
		n := max(1, float32(math.Round(float64(ow/tw))))
		nwid := ow / n
		if l.SizeH.IsAuto() && l.RepeatY != "round" && !sized {
			th *= nwid / tw
		}
		tw = nwid
	}
	if l.RepeatY == "round" && th < oh {
		n := max(1, float32(math.Round(float64(oh/th))))
		if l.SizeW.IsAuto() && l.RepeatX != "round" && !sized {
			tw *= oh / n / th
		}
		th = oh / n
	}
	px = ox + l.PosX.Resolve(ow-tw)
	py = oy + l.PosY.Resolve(oh-th)
	if l.RepeatX == "space" && 2*tw <= ow {
		px = ox // spaced repeats start at the edge (the space isn't kept)
	}
	if l.RepeatY == "space" && 2*th <= oh {
		py = oy
	}
	// Where it's drawn: the clip box, or the one tile's row or column.
	ax, ay, aw, ah := cx, cy, cw, ch
	if !rx {
		x0, x1 := max(ax, px), min(ax+aw, px+tw)
		ax, aw = x0, x1-x0
	}
	if !ry {
		y0, y1 := max(ay, py), min(ay+ah, py+th)
		ay, ah = y0, y1-y0
	}
	if aw <= 0 || ah <= 0 {
		return im, 0, 0, 0, 0, false
	}
	tile := pt.dev(px, py, tw, th)
	var src *render.ImageSource
	if url != "" {
		d := pt.images.Pixels(url, int(math.Ceil(float64(tile.W))), int(math.Ceil(float64(tile.H))))
		if d == nil {
			return im, 0, 0, 0, 0, false
		}
		src = canvasx.Source(d)
		if b.Style.PixelatedImages() {
			src = pixelatedSource(src, tile.W, tile.H)
		}
	} else {
		src = pt.gradient(l.Image.Grad, tw, th, tile.W, tile.H)
	}
	if src == nil {
		return im, 0, 0, 0, 0, false
	}
	im = render.Image{Rect: pt.dev(ax, ay, aw, ah), Src: src, Opacity: pt.t.Opacity, Tile: tile, RepeatX: rx, RepeatY: ry}
	return im, px, py, tw, th, true
}

// spaced places a background's tiles along one axis over the clip box
// c..c+cl: for repeat: space (ok true) as many as fit in the origin box
// o..o+ol, evenly, the first and last at its edges; for other repeats
// from its position p, a tile apart (or just there for no-repeat).
func spaced(repeat string, p, t, o, ol, c, cl float32) (at []float32, ok bool) {
	if t <= 0 || repeat == "no-repeat" {
		return []float32{p}, false
	}
	n := int(math.Floor(float64(ol / t)))
	if repeat != "space" || n < 1 {
		// Repeated unspaced from p, over the clip box.
		start := p - float32(math.Ceil(float64((p-c)/t)))*t
		for x := start; x < c+cl && len(at) < 1024; x += t {
			at = append(at, x)
		}
		return at, false
	}
	if n == 1 {
		return []float32{p}, true // one, where it's positioned
	}
	step := t + (ol-float32(n)*t)/float32(n-1)
	start := o - float32(math.Ceil(float64((o-c)/step)))*step
	for x := start; x < c+cl && len(at) < 1024; x += step {
		at = append(at, x)
	}
	return at, true
}

// bgSize is a background image's size in an origin box ow×oh, from its
// natural width and height and its ratio (each 0 if it has none), as CSS
// Images 3 §4.3 sizes things: what's not given comes by the ratio, or else
// is the natural size, or else the box's.
func bgSize(l *style.BgLayer, ow, oh, nw, nh, ratio float32) (w, h float32) {
	wAuto, hAuto := l.SizeW.IsAuto(), l.SizeH.IsAuto()
	kw := l.SizeKw
	if (kw == "" || kw == "auto") && wAuto && hAuto && nw <= 0 && nh <= 0 {
		kw = "contain"
	}
	switch kw {
	case "cover", "contain":
		if ratio <= 0 {
			return ow, oh
		}
		if (oh*ratio < ow) == (kw == "cover") {
			return ow, ow / ratio
		}
		return oh * ratio, oh
	}
	if wAuto && hAuto {
		w, h = nw, nh
	} else {
		if !wAuto {
			w = l.SizeW.Resolve(ow)
		}
		if !hAuto {
			h = l.SizeH.Resolve(oh)
		}
		if !wAuto && !hAuto {
			return w, h
		}
		wAuto, hAuto = wAuto && !hAuto, hAuto && !wAuto
	}
	other := func(given, natural, box, by float32) float32 {
		switch {
		case ratio > 0:
			return given * by
		case natural > 0:
			return natural
		}
		return box
	}
	switch {
	case hAuto && h <= 0:
		h = other(w, nh, oh, 1/ratio)
	case wAuto && w <= 0:
		w = other(h, nw, ow, ratio)
	}
	return w, h
}

// gradient is a gradient drawn for a w×h (CSS px) tile shown dw×dh
// device pixels big.
func (pt *painter) gradient(g *style.Gradient, w, h, dw, dh float32) *render.ImageSource {
	if g == nil {
		return nil
	}
	// Smooth: at most 1024 pixels a side (stretched), and one pixel
	// across for a gradient along an axis.
	pw, ph := int(math.Ceil(float64(min(dw, 1024)))), int(math.Ceil(float64(min(dh, 1024))))
	if g.Kind == "linear" && g.Corner == [2]int{} || g.Kind == "linear" && (g.Corner[0] == 0 || g.Corner[1] == 0) {
		a := g.Angle
		if g.Corner != [2]int{} {
			a = math.Atan2(float64(g.Corner[0]), -float64(g.Corner[1]))
		}
		s, c := math.Abs(math.Sin(a)), math.Abs(math.Cos(a))
		if s < 1e-9 {
			pw = 1
		} else if c < 1e-9 {
			ph = 1
		}
	}
	if repeatingNarrow(g, dw, dh) {
		// Hard, repeated stripes stay crisp: full size.
		pw, ph = int(math.Ceil(float64(min(dw, 4096)))), int(math.Ceil(float64(min(dh, 4096))))
		if pw == 0 || ph == 0 {
			return nil
		}
	}
	pw, ph = max(1, pw), max(1, ph)
	key := fmt.Sprintf("grad|%p|%g|%g|%dx%d", g, w, h, pw, ph)
	return pt.raster(key, pw, ph, func() []byte {
		return gradientPixels(g, float64(w), float64(h), pw, ph)
	})
}

// repeatingNarrow says whether a gradient is repeated so finely that
// drawing it smaller and stretching it would blur it.
func repeatingNarrow(g *style.Gradient, dw, dh float32) bool {
	return g.Repeating && (dw > 1024 || dh > 1024)
}

// -------------------------------------------------------------- borders --

// side is a border side as drawn.
type side struct {
	style string
	w     float32
	c     style.Color
}

// borders paints a box's borders (start and end: whether its left and
// right edges are here, for inline boxes split across lines).
func (pt *painter) borders(x, y, w, h float32, b *Box, start, end bool) {
	s := b.Style
	var sd [4]side
	any := false
	for i := range 4 {
		bs := s.Border[i]
		if b.flipped && i%2 == 0 {
			bs = s.Border[2-i]
		}
		if bs.Visible() {
			sd[i] = side{bs.Style, bs.Width, bs.Color}
			any = true
			if !bs.Own && !tableBorders(s.Display.Kind) {
				switch bs.Style {
				case "inset", "outset", "groove", "ridge":
					sd[i].c = style.RGB8(0xee, 0xee, 0xee) // (the text's colour isn't used for these)
				}
			}
		} else if bs.Width > 0 && bs.Style != "none" && bs.Style != "hidden" {
			// Not drawn, but its width still splits the corners.
			sd[i] = side{w: bs.Width}
		}
	}
	if b.Kind == Inline {
		if !start {
			sd[3] = side{}
		}
		if !end {
			sd[1] = side{}
		}
	}
	if r := ringOf(b, w, h); r != nil {
		pt.ringBorder(x, y, r)
		return
	}
	if s.BorderImage != nil && w > 0 && h > 0 && pt.borderImage(x, y, w, h, b, sd) {
		return
	}
	if !any || w <= 0 || h <= 0 {
		return
	}
	c := cornersOf(b, w, h)
	if b.Kind == Inline && (!start || !end) {
		if !start {
			c[0], c[3] = [2]float32{}, [2]float32{}
		}
		if !end {
			c[1], c[2] = [2]float32{}, [2]float32{}
		}
	}
	if ct := contourOf(b, w, h); ct != nil {
		pt.contourBorder(x, y, ct, [4]float32{}, sd)
		return
	}
	pt.drawBorder(x, y, w, h, sd, c)
}

// drawBorder draws four border sides round a border box with corners c.
func (pt *painter) drawBorder(x, y, w, h float32, sd [4]side, c corners) {
	same := sd[0] == sd[1] && sd[1] == sd[2] && sd[2] == sd[3]
	if same && sd[0].style == "solid" && c.plain(w, h) {
		pt.p.Box(x+pt.dx, y+pt.dy, w, h, zp.BoxStyle{Border: zc(sd[0].c), BorderWidth: sd[0].w, Radius: c.radii()})
		return
	}
	if c.zero() && pt.straightBorder(x, y, w, h, sd) {
		return
	}
	pt.cpuShape(x, y, w, h, fmt.Sprintf("border|%v|%v", sd, c), func(cv *icon.Canvas, k, ox, oy float64) {
		drawBorderCPU(cv, x, y, w, h, sd, c, k, ox, oy)
	})
}

// tableBorders says whether a box of display k is a table, or a cell or
// caption of one.
func tableBorders(k style.DisplayKind) bool {
	switch k {
	case style.DisplayTable, style.DisplayInlineTable, style.DisplayTableCell, style.DisplayTableCaption:
		return true
	}
	return false
}

// shade is a side's colour for the 3D styles: darker on the shadowed
// sides (and for groove and ridge, the other half the other way).
func shade(s side, i int, outer bool) style.Color {
	dark := false
	switch s.style {
	case "inset":
		dark = i == 0 || i == 3
	case "outset":
		dark = i == 1 || i == 2
	case "groove":
		dark = (i == 0 || i == 3) == outer
	case "ridge":
		dark = (i == 1 || i == 2) == outer
	default:
		return s.c
	}
	if dark {
		return darken(s.c)
	}
	return lighten(s.c)
}

// straightBorder draws square-cornered borders with rectangles and
// circles where it can (sides of one colour meeting, dashes, dots),
// reporting whether it did.
func (pt *painter) straightBorder(x, y, w, h float32, sd [4]side) bool {
	// Where two visible sides of different colours meet, the corner is
	// split diagonally: that needs the CPU.
	for i := range 4 {
		a, b := sd[i], sd[(i+1)%4]
		if a.w > 0 && b.w > 0 && (a.style == "") != (b.style == "") {
			return false // a drawn side meeting an undrawn one: split diagonally
		}
		if a.w > 0 && b.w > 0 && a.style != "" && b.style != "" && shade(a, i, true) != shade(b, (i+1)%4, true) {
			return false
		}
		switch a.style {
		case "groove", "ridge":
			return false
		case "double":
			if b.w > 0 && a != b {
				return false
			}
		default:
			if b.w > 0 && b.style == "double" {
				return false
			}
		}
	}
	X, Y := x+pt.dx, y+pt.dy
	px := pt.pixel()
	if a := sd[0]; a.style == "double" && a.w >= 3 && a == sd[1] && a == sd[2] && a == sd[3] {
		// One line in the other.
		th, col := doubled(a.w, px), zc(a.c)
		for _, in := range []float32{0, a.w - th} {
			x, y, w, h := X+in, Y+in, w-2*in, h-2*in
			pt.p.Rect(x, y, w, th, col)
			pt.p.Rect(x, y+h-th, w, th, col)
			pt.p.Rect(x, y+th, th, h-2*th, col)
			pt.p.Rect(x+w-th, y+th, th, h-2*th, col)
		}
		return true
	}
	t, r, bt, l := sd[0].w, sd[1].w, sd[2].w, sd[3].w
	// Each side's rectangle: top and bottom the whole width.
	rects := [4][4]float32{
		{X, Y, w, t}, {X + w - r, Y + t, r, h - t - bt}, {X, Y + h - bt, w, bt}, {X, Y + t, l, h - t - bt},
	}
	broken := func(s side) bool { return s.w <= 0 || s.style == "dashed" || s.style == "dotted" }
	for i, s := range sd {
		if s.w <= 0 || s.style == "" {
			continue
		}
		rc := rects[i]
		if i%2 == 1 && broken(s) && broken(sd[0]) && broken(sd[2]) {
			rc[1], rc[3] = Y, h // (they start at the corner, over the others')
		}
		col := zc(shade(s, i, true))
		horiz := i == 0 || i == 2
		switch s.style {
		case "dashed", "dotted":
			pt.dashSide(rc, s, horiz, col)
		case "double":
			third := doubled(s.w, px)
			if s.w < 3 {
				pt.p.Rect(rc[0], rc[1], rc[2], rc[3], col)
				continue
			}
			if horiz {
				pt.p.Rect(rc[0], rc[1], rc[2], third, col)
				pt.p.Rect(rc[0], rc[1]+rc[3]-third, rc[2], third, col)
			} else {
				pt.p.Rect(rc[0], rc[1], third, rc[3], col)
				pt.p.Rect(rc[0]+rc[2]-third, rc[1], third, rc[3], col)
			}
		default:
			pt.p.Rect(rc[0], rc[1], rc[2], rc[3], col)
		}
	}
	return true
}

// pixel is how big a pixel of the screen's is.
func (pt *painter) pixel() float32 { return 1 / max(float32(pt.t.Scale), 1) }

// doubled is how thick each line of a double border w wide is: a third,
// in whole pixels of px.
func doubled(w, px float32) float32 { return max(px, float32(math.Round(float64(w/3/px)))*px) }

// dashPattern spaces dashes (or dots) along a side length long so that
// they start and end at its ends: n of them, each on long, period apart.
// (Chrome's: three times as long as wide and two apart, but from 3px on
// two and one; dots as far apart as they're wide; as many as leave the
// gaps nearest to that.)
func dashPattern(length, width float32, dotted bool) (n int, on, period float32) {
	on, off := 3*width, 2*width
	if dotted {
		on, off = width, width
	} else if width >= 3 {
		on, off = 2*width, width
	}
	if dotted && width > 3 {
		if length < 2*width {
			return 1, on, 0 // (room for a dot)
		}
	} else if length <= 2*on {
		return 1, length, 0 // (none for dashes)
	} else if two := 2*on + off; length <= two {
		k := length / two
		return 2, on * k, (on + off) * k
	}
	n = int((length + off) / (on + off))
	gap := func(n int) float32 { return (length - float32(n)*on) / float32(n-1) }
	apart := func(n int) float32 { return max(gap(n)-off, off-gap(n)) }
	if more := gap(n + 1); n < 2 || more > 0 && apart(n+1) <= apart(n) {
		n++
	}
	return n, on, on + gap(n)
}

// dashSide draws a dashed or dotted straight side in the rectangle rc.
func (pt *painter) dashSide(rc [4]float32, s side, horiz bool, col zp.Color) {
	length, thick := rc[3], rc[2]
	if horiz {
		length, thick = rc[2], rc[3]
	}
	dotted := s.style == "dotted"
	round := dotted && thick > 3 // (smaller ones are square)
	n, on, period := dashPattern(length, thick, dotted)
	px := pt.pixel()
	for k := range n {
		at := float32(k) * period
		if dotted && !round {
			at = floorTo(at, px)
		}
		if horiz {
			if round {
				pt.p.Box(rc[0]+at, rc[1], thick, thick, zp.BoxStyle{Fill: col, Radius: [4]float32{thick / 2, thick / 2, thick / 2, thick / 2}})
			} else {
				pt.p.Rect(rc[0]+at, rc[1], on, thick, col)
			}
		} else {
			if round {
				pt.p.Box(rc[0], rc[1]+at, thick, thick, zp.BoxStyle{Fill: col, Radius: [4]float32{thick / 2, thick / 2, thick / 2, thick / 2}})
			} else {
				pt.p.Rect(rc[0], rc[1]+at, thick, on, col)
			}
		}
	}
}

// borderWedges are what's nearer each side than the others, of a W×H box
// at X, Y with borders T, R, B and L wide.
func borderWedges(X, Y, W, H, T, R, B, L float64) [4][]icon.Seg {
	// The wedges reach past the box so antialiased edges aren't cut.
	const e = 2.0
	pt := func(px, py float64) icon.Point { return icon.Point{X: px, Y: py} }
	poly := func(ps ...icon.Point) []icon.Seg {
		s := []icon.Seg{{Op: icon.MoveTo, P: [3]icon.Point{ps[0]}}}
		for _, p := range ps[1:] {
			s = append(s, icon.Seg{Op: icon.LineTo, P: [3]icon.Point{p}})
		}
		return append(s, icon.Seg{Op: icon.Close})
	}
	// Each side's wedge is split from its neighbours' by the line from
	// the outer corner through the inner one, carried on to the middle of
	// what's in the border (so rounded corners, which bulge in past the
	// inner corner, stay in their sides' wedges); they meet there. With
	// nothing in it, that's a corner's or a side's: a triangle's point.
	cx, cy := X+(W+L-R)/2, Y+(H+T-B)/2
	ray := func(ox, oy, dx, dy float64, way [2]float64) icon.Point {
		if dx == 0 && dy == 0 {
			dx, dy = 1, 1
		}
		s := math.Inf(1)
		if dx != 0 {
			s = math.Abs(ox-cx) / dx
		}
		if dy != 0 {
			s = math.Min(s, math.Abs(oy-cy)/dy)
		}
		return pt(ox+way[0]*dx*s, oy+way[1]*dy*s)
	}
	itl, itr := ray(X, Y, L, T, [2]float64{1, 1}), ray(X+W, Y, R, T, [2]float64{-1, 1})
	ibr, ibl := ray(X+W, Y+H, R, B, [2]float64{-1, -1}), ray(X, Y+H, L, B, [2]float64{1, -1})
	c0 := pt(cx, cy)
	return [4][]icon.Seg{
		poly(pt(X-e, Y-e), pt(X+W+e, Y-e), itr, c0, itl),
		poly(pt(X+W+e, Y-e), pt(X+W+e, Y+H+e), ibr, c0, itr),
		poly(pt(X+W+e, Y+H+e), pt(X-e, Y+H+e), ibl, c0, ibr),
		poly(pt(X-e, Y+H+e), pt(X-e, Y-e), itl, c0, ibl),
	}
}

// drawBorderCPU draws border sides round corners c on a canvas: each
// side within its wedge (the trapezoid from its outer corners to its
// inner ones).
func drawBorderCPU(cv *icon.Canvas, x, y, w, h float32, sd [4]side, c corners, k, ox, oy float64) {
	t, r, b, l := sd[0].w, sd[1].w, sd[2].w, sd[3].w
	outer := c.path(x, y, w, h, k, ox, oy)
	in := c.inset(t, r, b, l)
	inner := in.path(x+l, y+t, w-l-r, h-t-b, k, ox, oy)
	X, Y := float64(x)*k-ox, float64(y)*k-oy
	W, H := float64(w)*k, float64(h)*k
	T, R, B, L := float64(t)*k, float64(r)*k, float64(b)*k, float64(l)*k
	wedges := borderWedges(X, Y, W, H, T, R, B, L)
	ring := func(a, b []icon.Seg) []icon.Seg { return append(append([]icon.Seg(nil), a...), b...) }
	for i, s := range sd {
		if s.w <= 0 || s.style == "" {
			continue
		}
		cv.PushClip(wedges[i], icon.Identity, false)
		switch s.style {
		case "double":
			// The outer and inner thirds.
			px := float32(1 / k)
			th := [4]float32{min(t, doubled(t, px)), min(r, doubled(r, px)), min(b, doubled(b, px)), min(l, doubled(l, px))}
			m1 := c.inset(th[0], th[1], th[2], th[3]).path(x+th[3], y+th[0], w-th[1]-th[3], h-th[0]-th[2], k, ox, oy)
			th2 := [4]float32{t - th[0], r - th[1], b - th[2], l - th[3]}
			m2 := c.inset(th2[0], th2[1], th2[2], th2[3]).path(x+th2[3], y+th2[0], w-th2[1]-th2[3], h-th2[0]-th2[2], k, ox, oy)
			cv.Fill(ring(outer, m1), icon.Identity, true, icon.Paint{Color: rgba(s.c)})
			cv.Fill(ring(m2, inner), icon.Identity, true, icon.Paint{Color: rgba(s.c)})
		case "groove", "ridge":
			px := float32(1 / k)
			t, r, b, l := ceilTo(t/2, px), r-ceilTo(r/2, px), b-ceilTo(b/2, px), ceilTo(l/2, px) // (what's over goes to the upper, and the left)
			half := c.inset(t, r, b, l).path(x+l, y+t, w-l-r, h-t-b, k, ox, oy)
			cv.Fill(ring(outer, half), icon.Identity, true, icon.Paint{Color: rgba(shade(s, i, true))})
			cv.Fill(ring(half, inner), icon.Identity, true, icon.Paint{Color: rgba(shade(s, i, false))})
		case "dashed", "dotted":
			// Along the middle of the border, dashed.
			mid := c.inset(t/2, r/2, b/2, l/2).path(x+l/2, y+t/2, w-l/2-r/2, h-t/2-b/2, k, ox, oy)
			wd := float64(s.w) * k
			cv.Stroke(mid, icon.Identity, dashing(mid, s.style, wd, k), icon.Paint{Color: rgba(s.c)})
		default:
			cv.Fill(ring(outer, inner), icon.Identity, true, icon.Paint{Color: rgba(shade(s, i, true))})
		}
		cv.PopClip()
	}
}

// --------------------------------------------------------------- shadows --

// shadows paints a box's box-shadows: the outer ones (inset false),
// drawn under its background, or the inset ones, over it.
func (pt *painter) shadows(x, y, w, h float32, b *Box, inset bool) {
	sh := b.Style.BoxShadow
	if len(sh) == 0 {
		return
	}
	c, ct := cornersOf(b, w, h), contourOf(b, w, h)
	t := pt.t
	k := t.Scale
	// Painted last first: the first shadow is on top.
	for i := len(sh) - 1; i >= 0; i-- {
		s := sh[i]
		if s.Inset != inset || s.Color.A <= 0 {
			continue
		}
		if r := ringOf(b, w, h); r != nil {
			pt.ringShadow(x, y, r, &s)
			continue
		}
		if ct != nil {
			pt.contourShadow(x, y, ct, b.B, &s)
			continue
		}
		if !inset {
			bx := pt.dev(x, y, w, h)
			sw, sh := w+2*s.Spread, h+2*s.Spread
			if sw <= 0 || sh <= 0 {
				continue
			}
			r := pt.dev(x+s.X-s.Spread, y+s.Y-s.Spread, sw, sh)
			if bg := &b.Style.Background; bg.Color.A >= 1 && (bg.Clip == "" || bg.Clip == "border-box") && w > 0 && h > 0 && !pt.onCanvas(b) {
				bx = render.Rect{} // (it's covered: under the box too, so that nothing shows between their edges)
			}
			t.List.AddShadow(render.Shadow{Rect: r, Corners: c.outset(s.Spread, w, h).dev(k), Color: rc(s.Color),
				Sigma: s.Blur * k / 2, Opacity: t.Opacity, Box: bx, BoxCorners: c.dev(k)})
			continue
		}
		px, py, pw, ph := edgeBox(b, x, y, w, h, "padding-box")
		pc := edgeCorners(b, c, "padding-box")
		box := pt.dev(px, py, pw, ph)
		r := pt.dev(px+s.X+s.Spread, py+s.Y+s.Spread, pw-2*s.Spread, ph-2*s.Spread)
		if r.W < 0 {
			r.W = 0
		}
		if r.H < 0 {
			r.H = 0
		}
		t.List.AddShadow(render.Shadow{Rect: r, Corners: pc.outset(-s.Spread, pw, ph).dev(k), Color: rc(s.Color),
			Sigma: s.Blur * k / 2, Opacity: t.Opacity, Inset: true, Box: box, BoxCorners: pc.dev(k)})
	}
}

// --------------------------------------------------------------- outlines --

// movedApart says whether b or what it's in is transformed: a background
// that's fixed is as one that scrolls, there.
func movedApart(b *Box) bool {
	for ; b != nil; b = b.Parent {
		if s := b.Style; s != nil && b.Kind != Inline && b.Kind != Text && (len(s.Transforms) > 0 || willChange(s, "transform")) {
			return true
		}
	}
	return false
}
