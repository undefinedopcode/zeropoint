// Package canvas2d draws the HTML canvas's 2D context: a bitmap of
// premultiplied RGBA8 pixels, and the context's state, paths and drawing
// operations over it. The JS bindings are the engine's; this package
// knows nothing of scripts or the DOM.
//
// Geometry (flattening, strokes, dashes) is internal/icon's. The scan
// conversion here is bounded: it visits only the rows and columns a
// shape covers (all of the canvas only for the composite operations that
// change what's outside a shape), keeping active edges per row, with 16
// sub-rows a pixel and exact coverage across, as the SVG renderer has.
package canvas2d

import (
	"image"
	"math"
	"slices"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// Bitmap is a canvas's pixels: premultiplied RGBA, 4 bytes a pixel, rows
// top to bottom. Dirty is what's changed since it was last cleared.
type Bitmap struct {
	W, H  int
	Pix   []byte
	Dirty image.Rectangle
}

// The largest bitmap's side and area (Chrome's largest canvas's).
const (
	MaxSide = 1<<16 - 1
	MaxArea = 1 << 28
)

// NewBitmap is a transparent w×h bitmap; one too large to have has no
// pixels, and nothing drawn on it shows.
func NewBitmap(w, h int) *Bitmap {
	w, h = max(w, 0), max(h, 0)
	if w > MaxSide || h > MaxSide || w*h > MaxArea {
		w, h = 0, 0
	}
	return &Bitmap{W: w, H: h, Pix: make([]byte, 4*w*h)}
}

func (b *Bitmap) bounds() image.Rectangle { return image.Rect(0, 0, b.W, b.H) }

// touch marks r changed.
func (b *Bitmap) touch(r image.Rectangle) {
	r = r.Intersect(b.bounds())
	if r.Empty() {
		return
	}
	b.Dirty = b.Dirty.Union(r)
}

// Color is a premultiplied colour, components 0..1.
type Color struct{ R, G, B, A float32 }

// Straight is the premultiplied colour of a straight (unpremultiplied)
// one.
func Straight(r, g, b, a float32) Color { return Color{r * a, g * a, b * a, a} }

// Op is a composite operation (globalCompositeOperation).
type Op uint8

const (
	SourceOver Op = iota
	SourceIn
	SourceOut
	SourceAtop
	DestinationOver
	DestinationIn
	DestinationOut
	DestinationAtop
	Lighter
	Copy
	Xor
	Clear
	// Blend modes: the colours mixed, then drawn source-over.
	Multiply
	Screen
	Overlay
	Darken
	Lighten
	ColorDodge
	ColorBurn
	HardLight
	SoftLight
	Difference
	Exclusion
	Hue
	Saturation
	ColorMode
	Luminosity
)

// Ops are the operations by name.
var Ops = map[string]Op{
	"source-over": SourceOver, "source-in": SourceIn, "source-out": SourceOut, "source-atop": SourceAtop,
	"destination-over": DestinationOver, "destination-in": DestinationIn, "destination-out": DestinationOut,
	"destination-atop": DestinationAtop, "lighter": Lighter, "copy": Copy, "xor": Xor, "clear": Clear,
	"multiply": Multiply, "screen": Screen, "overlay": Overlay, "darken": Darken, "lighten": Lighten,
	"color-dodge": ColorDodge, "color-burn": ColorBurn, "hard-light": HardLight, "soft-light": SoftLight,
	"difference": Difference, "exclusion": Exclusion, "hue": Hue, "saturation": Saturation,
	"color": ColorMode, "luminosity": Luminosity,
}

// unbounded says whether op changes the destination where the source is
// transparent: those clear what's outside the shape.
func (op Op) unbounded() bool {
	switch op {
	case SourceIn, SourceOut, DestinationIn, DestinationAtop, Copy:
		return true
	}
	return false
}

// factors are op's Porter–Duff factors for the source and destination.
func (op Op) factors(sa, da float32) (fa, fb float32) {
	switch op {
	case SourceIn:
		return da, 0
	case SourceOut:
		return 1 - da, 0
	case SourceAtop:
		return da, 1 - sa
	case DestinationOver:
		return 1 - da, 1
	case DestinationIn:
		return 0, sa
	case DestinationOut:
		return 0, 1 - sa
	case DestinationAtop:
		return 1 - da, sa
	case Lighter:
		return 1, 1
	case Copy:
		return 1, 0
	case Clear:
		return 0, 0
	case Xor:
		return 1 - da, 1 - sa
	}
	return 1, 1 - sa // source-over
}

// Paint is what a shape is filled with: a colour at each device pixel
// (its centre).
type Paint interface {
	At(x, y float64) Color
}

// Solid is a single colour.
type Solid Color

func (s Solid) At(float64, float64) Color { return Color(s) }

// Draw is a fill: the shapes to cover, and how.
type Draw struct {
	Polys   [][]icon.Point // in device pixels
	EvenOdd bool
	Paint   Paint
	Alpha   float32   // globalAlpha
	Op      Op        //
	Clip    []float32 // W×H coverage, or nil
}

const subRows = 16

type edge struct {
	x0, y0, x1, y1 float64
	dir            float32
}

// Fill draws d.
func (b *Bitmap) Fill(d Draw) {
	if b.W == 0 || b.H == 0 || d.Alpha <= 0 && !d.Op.unbounded() {
		return
	}
	var edges []edge
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range d.Polys {
		for i := range p {
			a, c := p[i], p[(i+1)%len(p)]
			if bad(a) || bad(c) {
				continue
			}
			minX, maxX = math.Min(minX, math.Min(a.X, c.X)), math.Max(maxX, math.Max(a.X, c.X))
			if a.Y == c.Y {
				continue
			}
			minY, maxY = math.Min(minY, math.Min(a.Y, c.Y)), math.Max(maxY, math.Max(a.Y, c.Y))
			e := edge{a.X, a.Y, c.X, c.Y, 1}
			if c.Y < a.Y {
				e = edge{c.X, c.Y, a.X, a.Y, -1}
			}
			edges = append(edges, e)
		}
	}
	shape := image.Rectangle{}
	if len(edges) > 0 {
		shape = image.Rect(int(math.Floor(minX)), int(math.Floor(minY)), int(math.Ceil(maxX))+1, int(math.Ceil(maxY))+1).
			Intersect(b.bounds())
	}
	region := shape
	if d.Op.unbounded() {
		region = b.bounds()
	}
	if region.Empty() {
		return
	}
	slices.SortFunc(edges, func(a, c edge) int {
		switch {
		case a.y0 < c.y0:
			return -1
		case a.y0 > c.y0:
			return 1
		}
		return 0
	})
	b.touch(region)

	solid, isSolid := d.Paint.(Solid)
	row := make([]float32, region.Dx())
	var active []int
	var xs []crossing
	next := 0
	for py := region.Min.Y; py < region.Max.Y; py++ {
		clear(row)
		if py >= shape.Min.Y && py < shape.Max.Y {
			for sr := range subRows {
				y := float64(py) + (float64(sr)+0.5)/subRows
				for next < len(edges) && edges[next].y0 <= y {
					active = append(active, next)
					next++
				}
				xs = xs[:0]
				k := 0
				for _, i := range active {
					e := &edges[i]
					if e.y1 <= y {
						continue // done: drop it
					}
					active[k] = i
					k++
					if e.y0 > y {
						continue
					}
					x := e.x0 + (y-e.y0)/(e.y1-e.y0)*(e.x1-e.x0)
					xs = append(xs, crossing{x, e.dir})
				}
				active = active[:k]
				if len(xs) < 2 {
					continue
				}
				slices.SortFunc(xs, func(a, c crossing) int {
					switch {
					case a.x < c.x:
						return -1
					case a.x > c.x:
						return 1
					}
					return 0
				})
				var wind float32
				for i := 0; i+1 < len(xs); i++ {
					wind += xs[i].dir
					in := wind != 0
					if d.EvenOdd {
						in = int(wind)%2 != 0
					}
					if in {
						span(row, xs[i].x-float64(region.Min.X), xs[i+1].x-float64(region.Min.X), 1.0/subRows)
					}
				}
			}
		}
		// Composite the row.
		base := py * b.W
		for i, c := range row {
			x := region.Min.X + i
			if c > 1 {
				c = 1
			}
			if c <= 0 && !d.Op.unbounded() {
				continue
			}
			clip := float32(1)
			if d.Clip != nil {
				clip = d.Clip[base+x]
				if clip <= 0 {
					continue
				}
			}
			var s Color
			if c > 0 {
				if isSolid {
					s = Color(solid)
				} else {
					s = d.Paint.At(float64(x)+0.5, float64(py)+0.5)
				}
				k := c * d.Alpha
				s = Color{s.R * k, s.G * k, s.B * k, s.A * k}
			}
			b.blend(4*(base+x), s, d.Op, clip)
		}
	}
}

func bad(p icon.Point) bool {
	return math.IsNaN(p.X) || math.IsNaN(p.Y) || math.IsInf(p.X, 0) || math.IsInf(p.Y, 0)
}

type crossing struct {
	x   float64
	dir float32
}

// span adds weight × the covered fraction of each cell in [x0, x1).
func span(row []float32, x0, x1 float64, weight float32) {
	x0, x1 = math.Max(0, x0), math.Min(float64(len(row)), x1)
	if x1 <= x0 {
		return
	}
	i0, i1 := int(x0), int(x1)
	if i0 == i1 {
		row[i0] += weight * float32(x1-x0)
		return
	}
	row[i0] += weight * float32(float64(i0+1)-x0)
	for i := i0 + 1; i < i1; i++ {
		row[i] += weight
	}
	if i1 < len(row) {
		row[i1] += weight * float32(x1-float64(i1))
	}
}

// blend composites s (premultiplied, coverage and alpha applied) onto the
// pixel at i by op, through clip.
func (b *Bitmap) blend(i int, s Color, op Op, clip float32) {
	px := b.Pix[i : i+4 : i+4]
	if op == SourceOver && clip == 1 {
		if s.A <= 0 {
			return
		}
		if s.A >= 1 {
			px[0], px[1], px[2], px[3] = to8(s.R), to8(s.G), to8(s.B), 255
			return
		}
	}
	const k = 1.0 / 255
	dr, dg, db, da := float32(px[0])*k, float32(px[1])*k, float32(px[2])*k, float32(px[3])*k
	var r, g, bl, a float32
	if op >= Multiply {
		// Compositing and Blending: (1-da)·s + (1-sa)·d + sa·da·B(Cb, Cs).
		mr, mg, mb := 0.0, 0.0, 0.0
		if s.A > 0 && da > 0 {
			mr, mg, mb = blendColor(op, float64(dr/da), float64(dg/da), float64(db/da),
				float64(s.R/s.A), float64(s.G/s.A), float64(s.B/s.A))
		}
		k := s.A * da
		r = (1-da)*s.R + (1-s.A)*dr + k*float32(mr)
		g = (1-da)*s.G + (1-s.A)*dg + k*float32(mg)
		bl = (1-da)*s.B + (1-s.A)*db + k*float32(mb)
		a = s.A + da*(1-s.A)
	} else {
		fa, fb := op.factors(s.A, da)
		r, g, bl, a = s.R*fa+dr*fb, s.G*fa+dg*fb, s.B*fa+db*fb, s.A*fa+da*fb
	}
	if clip < 1 {
		r, g, bl, a = dr+(r-dr)*clip, dg+(g-dg)*clip, db+(bl-db)*clip, da+(a-da)*clip
	}
	px[0], px[1], px[2], px[3] = to8(r), to8(g), to8(bl), to8(a)
}

func to8(v float32) byte {
	switch {
	case v <= 0:
		return 0
	case v >= 1:
		return 255
	}
	return byte(v*255 + 0.5)
}

// Coverage is the polygons' coverage of the bitmap (W×H, 0..1), for a
// clip.
func (b *Bitmap) Coverage(polys [][]icon.Point, evenOdd bool) []float32 {
	m := &Bitmap{W: b.W, H: b.H, Pix: make([]byte, 4*b.W*b.H)}
	m.Fill(Draw{Polys: polys, EvenOdd: evenOdd, Paint: Solid{1, 1, 1, 1}, Alpha: 1})
	cov := make([]float32, b.W*b.H)
	for i := range cov {
		cov[i] = float32(m.Pix[4*i+3]) / 255
	}
	return cov
}

// ImageData is pixels as scripts have them: straight (not premultiplied)
// RGBA bytes.

// Get copies the w×h pixels at (x, y) out, straight; outside the bitmap
// they're transparent black.
func (b *Bitmap) Get(x, y, w, h int) []byte {
	out := make([]byte, 4*w*h)
	for j := range h {
		sy := y + j
		if sy < 0 || sy >= b.H {
			continue
		}
		for i := range w {
			sx := x + i
			if sx < 0 || sx >= b.W {
				continue
			}
			s := b.Pix[4*(sy*b.W+sx):]
			d := out[4*(j*w+i):]
			a := s[3]
			switch a {
			case 0:
			case 255:
				d[0], d[1], d[2], d[3] = s[0], s[1], s[2], 255
			default:
				for c := range 3 {
					d[c] = byte(min(255, (int(s[c])*255+int(a)/2)/int(a)))
				}
				d[3] = a
			}
		}
	}
	return out
}

// Put copies straight pixels (w×h, the part dx, dy, dw, dh of them) in
// at (x, y), replacing what's there (putImageData: no alpha, operation or
// clip).
func (b *Bitmap) Put(src []byte, w, h, x, y, dx, dy, dw, dh int) {
	// The part of the source to copy, clipped to it.
	if dw < 0 {
		dx, dw = dx+dw, -dw
	}
	if dh < 0 {
		dy, dh = dy+dh, -dh
	}
	r := image.Rect(dx, dy, dx+dw, dy+dh).Intersect(image.Rect(0, 0, w, h))
	// Where it lands, clipped to the bitmap.
	dst := r.Add(image.Pt(x, y)).Intersect(b.bounds())
	if dst.Empty() {
		return
	}
	b.touch(dst)
	for py := dst.Min.Y; py < dst.Max.Y; py++ {
		for px := dst.Min.X; px < dst.Max.X; px++ {
			s := src[4*((py-y)*w+(px-x)):]
			d := b.Pix[4*(py*b.W+px):]
			a := int(s[3])
			d[0], d[1], d[2], d[3] = byte((int(s[0])*a+127)/255), byte((int(s[1])*a+127)/255), byte((int(s[2])*a+127)/255), s[3]
		}
	}
}
