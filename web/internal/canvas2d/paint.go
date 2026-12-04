package canvas2d

import (
	"math"
	"sort"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// Stop is a gradient's colour stop: a straight colour at an offset.
type Stop struct {
	Offset     float64
	R, G, B, A float32
}

// GradientKind is the shape of a gradient.
type GradientKind uint8

const (
	Linear GradientKind = iota
	Radial
	Conic
)

// Gradient is a canvas gradient, in the user space it's used in:
// Linear from (X0, Y0) to (X1, Y1); Radial from the circle (X0, Y0, R0)
// to (X1, Y1, R1); Conic around (X0, Y0) from the angle R0.
type Gradient struct {
	Kind                   GradientKind
	X0, Y0, R0, X1, Y1, R1 float64
	Stops                  []Stop // in the order they were added
}

// AddStop adds a stop (stops at the same offset keep their order).
func (g *Gradient) AddStop(s Stop) {
	i := sort.Search(len(g.Stops), func(i int) bool { return g.Stops[i].Offset > s.Offset })
	g.Stops = append(g.Stops, Stop{})
	copy(g.Stops[i+1:], g.Stops[i:])
	g.Stops[i] = s
}

// Paint is the gradient as a paint, its user space mapped to device
// pixels by m.
func (g *Gradient) Paint(m icon.Affine) Paint {
	if len(g.Stops) == 0 {
		return Solid{}
	}
	return &gradientPaint{g: g, inv: m.Invert(), stops: append([]Stop(nil), g.Stops...)}
}

type gradientPaint struct {
	g     *Gradient
	inv   icon.Affine
	stops []Stop
}

func (p *gradientPaint) At(x, y float64) Color {
	u := p.inv.Apply(icon.Point{X: x, Y: y})
	g := p.g
	var t float64
	switch g.Kind {
	case Linear:
		dx, dy := g.X1-g.X0, g.Y1-g.Y0
		l := dx*dx + dy*dy
		if l == 0 {
			return Color{}
		}
		t = ((u.X-g.X0)*dx + (u.Y-g.Y0)*dy) / l
	case Conic:
		a := math.Atan2(u.Y-g.Y0, u.X-g.X0) - g.R0
		t = math.Mod(a/(2*math.Pi), 1)
		if t < 0 {
			t++
		}
	case Radial:
		var ok bool
		if t, ok = radialT(g, u); !ok {
			return Color{}
		}
	}
	return p.color(t)
}

// radialT is the largest t whose circle (interpolated between the two)
// passes through u with a radius ≥ 0 (the spec's two-circle gradient).
func radialT(g *Gradient, u icon.Point) (float64, bool) {
	cdx, cdy, dr := g.X1-g.X0, g.Y1-g.Y0, g.R1-g.R0
	pdx, pdy := u.X-g.X0, u.Y-g.Y0
	a := cdx*cdx + cdy*cdy - dr*dr
	b := pdx*cdx + pdy*cdy + g.R0*dr
	c := pdx*pdx + pdy*pdy - g.R0*g.R0
	ok := func(t float64) bool { return g.R0+t*dr >= 0 }
	if math.Abs(a) < 1e-12 {
		if b == 0 {
			return 0, false
		}
		t := c / (2 * b)
		return t, ok(t)
	}
	disc := b*b - a*c
	if disc < 0 {
		return 0, false
	}
	s := math.Sqrt(disc)
	t1, t2 := (b+s)/a, (b-s)/a
	if t1 < t2 {
		t1, t2 = t2, t1
	}
	if ok(t1) {
		return t1, true
	}
	if ok(t2) {
		return t2, true
	}
	return 0, false
}

// color is the gradient's colour at t (padded past its ends),
// interpolated straight and premultiplied.
func (p *gradientPaint) color(t float64) Color {
	s := p.stops
	if t <= s[0].Offset {
		return Straight(s[0].R, s[0].G, s[0].B, s[0].A)
	}
	last := s[len(s)-1]
	if t >= last.Offset {
		return Straight(last.R, last.G, last.B, last.A)
	}
	i := sort.Search(len(s), func(i int) bool { return s[i].Offset > t }) - 1
	a, b := s[i], s[i+1]
	k := float32(0)
	if b.Offset > a.Offset {
		k = float32((t - a.Offset) / (b.Offset - a.Offset))
	}
	lerp := func(x, y float32) float32 { return x + (y-x)*k }
	return Straight(lerp(a.R, b.R), lerp(a.G, b.G), lerp(a.B, b.B), lerp(a.A, b.A))
}

// Image is a source of pixels for drawImage and patterns: premultiplied
// RGBA, W×H.
type Image struct {
	W, H int
	Pix  []byte
}

// ImagePaint samples an image: Inv maps device pixels to the image's
// pixels. RepeatX/RepeatY tile it (a pattern); otherwise, Clamp extends
// its edge pixels (drawImage, whose shape is the image's rectangle) or
// it's transparent outside (a pattern that doesn't repeat).
type ImagePaint struct {
	Img              Image
	Inv              icon.Affine
	Smooth           bool
	RepeatX, RepeatY bool
	Clamp            bool
}

func (p *ImagePaint) At(x, y float64) Color {
	u := p.Inv.Apply(icon.Point{X: x, Y: y})
	if !p.Smooth {
		return p.texel(int(math.Floor(u.X)), int(math.Floor(u.Y)))
	}
	fx, fy := u.X-0.5, u.Y-0.5
	x0, y0 := math.Floor(fx), math.Floor(fy)
	tx, ty := float32(fx-x0), float32(fy-y0)
	ix, iy := int(x0), int(y0)
	a, b := p.texel(ix, iy), p.texel(ix+1, iy)
	c, d := p.texel(ix, iy+1), p.texel(ix+1, iy+1)
	mix := func(a, b, c, d float32) float32 {
		top := a + (b-a)*tx
		bot := c + (d-c)*tx
		return top + (bot-top)*ty
	}
	return Color{mix(a.R, b.R, c.R, d.R), mix(a.G, b.G, c.G, d.G), mix(a.B, b.B, c.B, d.B), mix(a.A, b.A, c.A, d.A)}
}

func (p *ImagePaint) texel(x, y int) Color {
	w, h := p.Img.W, p.Img.H
	if w == 0 || h == 0 {
		return Color{}
	}
	fix := func(v, n int, repeat bool) (int, bool) {
		switch {
		case repeat:
			v %= n
			if v < 0 {
				v += n
			}
			return v, true
		case v < 0:
			return 0, p.Clamp
		case v >= n:
			return n - 1, p.Clamp
		}
		return v, true
	}
	x, okx := fix(x, w, p.RepeatX)
	y, oky := fix(y, h, p.RepeatY)
	if !okx || !oky {
		return Color{}
	}
	s := p.Img.Pix[4*(y*w+x):]
	const k = 1.0 / 255
	return Color{float32(s[0]) * k, float32(s[1]) * k, float32(s[2]) * k, float32(s[3]) * k}
}
