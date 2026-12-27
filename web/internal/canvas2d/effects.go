package canvas2d

import (
	"image"
	"math"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// Effects: a filter and a shadow. With either, a shape is drawn alone on
// a layer the size of what it covers (and what they reach), the filter
// is applied to the layer, the shadow is drawn from the layer's alpha,
// then the layer: each composited as the shape would have been (its
// operation, global alpha and the clip), as the canvas spec draws them.

// Filter is one of a canvas filter's functions.
type Filter struct {
	// Name is blur, brightness, contrast, grayscale, invert, opacity,
	// saturate, sepia, hue-rotate or drop-shadow.
	Name string
	// Amount is blur's standard deviation in px, hue-rotate's angle in
	// radians, or the others' amount (1 is 100%).
	Amount float64
	Shadow Shadow // drop-shadow's
}

// Shadow is an offset, a blur (a standard deviation, in px) and a colour.
type Shadow struct {
	X, Y, Sigma float64
	Color       Color // premultiplied
}

// layer is a region of the canvas drawn on its own: premultiplied RGBA.
type layer struct {
	r   image.Rectangle
	pix []float32
}

func newLayer(r image.Rectangle) *layer {
	return &layer{r: r, pix: make([]float32, 4*r.Dx()*r.Dy())}
}

// shadowing says whether drawing now casts a shadow.
func (c *Context) shadowing() bool {
	s := c.S
	return s.ShadowColor.Color.A > 0 && (s.ShadowBlur > 0 || s.ShadowX != 0 || s.ShadowY != 0)
}

// reach is how far blurring by sigma spreads.
func reach(sigma float64) int { return int(math.Ceil(3 * sigma)) }

func (c *Context) draw(polys [][]icon.Point, evenOdd bool, p Paint) {
	d := Draw{Polys: polys, EvenOdd: evenOdd, Paint: p, Alpha: c.S.Alpha, Op: c.S.Op, Clip: c.S.Clip}
	shadow := c.shadowing()
	if len(c.S.Filters) == 0 && !shadow {
		c.B.Fill(d)
		return
	}
	box, ok := polyBounds(polys)
	if !ok {
		return
	}
	// The layer: the shape and what its filter spreads to, as far as
	// what could show (the canvas, and where a shadow would come from).
	grow := 0
	for _, f := range c.S.Filters {
		switch f.Name {
		case "blur":
			grow += reach(f.Amount)
		case "drop-shadow":
			grow += reach(f.Shadow.Sigma) + int(math.Ceil(math.Max(math.Abs(f.Shadow.X), math.Abs(f.Shadow.Y))))
		}
	}
	seen := c.B.bounds()
	if shadow {
		sx, sy := int(math.Ceil(math.Abs(c.S.ShadowX))), int(math.Ceil(math.Abs(c.S.ShadowY)))
		k := reach(c.S.ShadowBlur / 2)
		seen = image.Rect(-sx-k, -sy-k, c.B.W+sx+k, c.B.H+sy+k)
	}
	r := box.Inset(-grow).Intersect(seen.Inset(-grow))
	if r.Empty() {
		if d.Op.unbounded() {
			c.B.Fill(Draw{Polys: polys, Paint: Solid{}, Alpha: d.Alpha, Op: d.Op, Clip: d.Clip})
		}
		return
	}
	l := c.render(polys, evenOdd, p, r)
	for _, f := range c.S.Filters {
		l.filter(f)
	}
	if shadow {
		sc := c.S.ShadowColor.Color
		c.composite(l.shadow(Shadow{X: c.S.ShadowX, Y: c.S.ShadowY, Sigma: c.S.ShadowBlur / 2, Color: sc}), d)
	}
	c.composite(l, d)
}

// polyBounds is the device pixels polygons touch.
func polyBounds(polys [][]icon.Point) (image.Rectangle, bool) {
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, poly := range polys {
		for _, p := range poly {
			if bad(p) {
				continue
			}
			minX, minY = math.Min(minX, p.X), math.Min(minY, p.Y)
			maxX, maxY = math.Max(maxX, p.X), math.Max(maxY, p.Y)
		}
	}
	if minX > maxX {
		return image.Rectangle{}, false
	}
	const far = 1 << 20 // beyond any canvas, and any int's trouble
	clamp := func(v float64) int { return int(math.Max(-far, math.Min(far, v))) }
	return image.Rect(clamp(math.Floor(minX)), clamp(math.Floor(minY)), clamp(math.Ceil(maxX))+1, clamp(math.Ceil(maxY))+1), true
}

// render draws the shape alone onto a layer over r.
func (c *Context) render(polys [][]icon.Point, evenOdd bool, p Paint, r image.Rectangle) *layer {
	tmp := NewBitmap(r.Dx(), r.Dy())
	moved := make([][]icon.Point, len(polys))
	for i, poly := range polys {
		moved[i] = make([]icon.Point, len(poly))
		for j, q := range poly {
			moved[i][j] = icon.Point{X: q.X - float64(r.Min.X), Y: q.Y - float64(r.Min.Y)}
		}
	}
	tmp.Fill(Draw{Polys: moved, EvenOdd: evenOdd, Paint: shifted{p, float64(r.Min.X), float64(r.Min.Y)}, Alpha: 1, Op: SourceOver})
	l := newLayer(r)
	for i, v := range tmp.Pix {
		l.pix[i] = float32(v) / 255
	}
	return l
}

// shifted is a paint looked up from a layer's own pixels.
type shifted struct {
	p      Paint
	dx, dy float64
}

func (s shifted) At(x, y float64) Color { return s.p.At(x+s.dx, y+s.dy) }

// At is the layer's pixel at a device point (transparent outside it).
func (l *layer) At(x, y float64) Color {
	ix, iy := int(math.Floor(x))-l.r.Min.X, int(math.Floor(y))-l.r.Min.Y
	if ix < 0 || iy < 0 || ix >= l.r.Dx() || iy >= l.r.Dy() {
		return Color{}
	}
	i := 4 * (iy*l.r.Dx() + ix)
	return Color{l.pix[i], l.pix[i+1], l.pix[i+2], l.pix[i+3]}
}

// composite draws a layer onto the canvas as d would have drawn.
func (c *Context) composite(l *layer, d Draw) {
	r := l.r
	poly := []icon.Point{{X: float64(r.Min.X), Y: float64(r.Min.Y)}, {X: float64(r.Max.X), Y: float64(r.Min.Y)},
		{X: float64(r.Max.X), Y: float64(r.Max.Y)}, {X: float64(r.Min.X), Y: float64(r.Max.Y)}}
	c.B.Fill(Draw{Polys: [][]icon.Point{poly}, Paint: l, Alpha: d.Alpha, Op: d.Op, Clip: d.Clip})
}

// shadow is the layer's shadow: its alpha, blurred, offset and coloured.
func (l *layer) shadow(s Shadow) *layer {
	k := reach(s.Sigma)
	ox, oy := int(math.Round(s.X)), int(math.Round(s.Y))
	r := l.r.Add(image.Pt(ox, oy)).Inset(-k)
	out := newLayer(r)
	w := r.Dx()
	mask := make([]float32, w*r.Dy())
	lw := l.r.Dx()
	for y := range l.r.Dy() {
		for x := range lw {
			mask[(y+k)*w+x+k] = l.pix[4*(y*lw+x)+3]
		}
	}
	blur(mask, w, r.Dy(), 1, s.Sigma)
	for i, a := range mask {
		out.pix[4*i], out.pix[4*i+1], out.pix[4*i+2], out.pix[4*i+3] = s.Color.R*a, s.Color.G*a, s.Color.B*a, s.Color.A*a
	}
	return out
}

// filter applies a filter function to the layer, in place.
func (l *layer) filter(f Filter) {
	switch f.Name {
	case "blur":
		blur(l.pix, l.r.Dx(), l.r.Dy(), 4, f.Amount)
		return
	case "drop-shadow":
		sh := l.shadow(f.Shadow)
		// The shadow under the layer (source-over), in the layer's area.
		for y := range l.r.Dy() {
			for x := range l.r.Dx() {
				i := 4 * (y*l.r.Dx() + x)
				s := sh.At(float64(l.r.Min.X+x), float64(l.r.Min.Y+y))
				a := l.pix[i+3]
				l.pix[i] += s.R * (1 - a)
				l.pix[i+1] += s.G * (1 - a)
				l.pix[i+2] += s.B * (1 - a)
				l.pix[i+3] += s.A * (1 - a)
			}
		}
		return
	case "opacity":
		a := float32(clamp01(f.Amount))
		for i := range l.pix {
			l.pix[i] *= a
		}
		return
	}
	m, ok := ColorMatrix(f.Name, f.Amount)
	if !ok {
		return
	}
	for i := 0; i < len(l.pix); i += 4 {
		a := l.pix[i+3]
		if a <= 0 {
			continue
		}
		r, g, b := l.pix[i]/a, l.pix[i+1]/a, l.pix[i+2]/a
		nr := m[0]*r + m[1]*g + m[2]*b + m[3]
		ng := m[4]*r + m[5]*g + m[6]*b + m[7]
		nb := m[8]*r + m[9]*g + m[10]*b + m[11]
		l.pix[i], l.pix[i+1], l.pix[i+2] = clampf(nr)*a, clampf(ng)*a, clampf(nb)*a
	}
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

func clampf(v float32) float32 { return max(0, min(1, v)) }

// ColorMatrix is a colour filter function as a 3×4 matrix (Filter Effects'
// definitions).
func ColorMatrix(name string, a float64) ([12]float32, bool) {
	switch name {
	case "brightness":
		k := float32(math.Max(0, a))
		return [12]float32{k, 0, 0, 0, 0, k, 0, 0, 0, 0, k, 0}, true
	case "contrast":
		k := float32(math.Max(0, a))
		o := 0.5 - 0.5*k
		return [12]float32{k, 0, 0, o, 0, k, 0, o, 0, 0, k, o}, true
	case "invert":
		k := float32(clamp01(a))
		d := 1 - 2*k
		return [12]float32{d, 0, 0, k, 0, d, 0, k, 0, 0, d, k}, true
	case "grayscale":
		k := 1 - clamp01(a)
		return mat(
			0.2126+0.7874*k, 0.7152-0.7152*k, 0.0722-0.0722*k,
			0.2126-0.2126*k, 0.7152+0.2848*k, 0.0722-0.0722*k,
			0.2126-0.2126*k, 0.7152-0.7152*k, 0.0722+0.9278*k), true
	case "sepia":
		k := 1 - clamp01(a)
		return mat(
			0.393+0.607*k, 0.769-0.769*k, 0.189-0.189*k,
			0.349-0.349*k, 0.686+0.314*k, 0.168-0.168*k,
			0.272-0.272*k, 0.534-0.534*k, 0.131+0.869*k), true
	case "saturate":
		s := math.Max(0, a)
		return mat(
			0.213+0.787*s, 0.715-0.715*s, 0.072-0.072*s,
			0.213-0.213*s, 0.715+0.285*s, 0.072-0.072*s,
			0.213-0.213*s, 0.715-0.715*s, 0.072+0.928*s), true
	case "hue-rotate":
		c, s := math.Cos(a), math.Sin(a)
		return mat(
			0.213+c*0.787-s*0.213, 0.715-c*0.715-s*0.715, 0.072-c*0.072+s*0.928,
			0.213-c*0.213+s*0.143, 0.715+c*0.285+s*0.140, 0.072-c*0.072-s*0.283,
			0.213-c*0.213-s*0.787, 0.715-c*0.715+s*0.715, 0.072+c*0.928+s*0.072), true
	}
	return [12]float32{}, false
}

func mat(a, b, c, d, e, f, g, h, i float64) [12]float32 {
	return [12]float32{float32(a), float32(b), float32(c), 0, float32(d), float32(e), float32(f), 0, float32(g), float32(h), float32(i), 0}
}

// blur is a Gaussian blur of a w×h buffer of n channels, as three box
// blurs (each way), which is within a few percent of it.
func blur(buf []float32, w, h, n int, sigma float64) {
	if sigma <= 0 || w == 0 || h == 0 {
		return
	}
	tmp := make([]float32, len(buf))
	if sigma <= exactSigma {
		k := kernel(sigma)
		convPass(buf, tmp, w, h, n, k, true)
		convPass(tmp, buf, w, h, n, k, false)
		return
	}
	for _, r := range boxes(sigma) {
		boxPass(buf, tmp, w, h, n, r, true)
		boxPass(tmp, buf, w, h, n, r, false)
	}
}

// exactSigma is the largest blur done with a Gaussian's own kernel;
// larger ones are three box blurs, as cheap at any size.
const exactSigma = 8

// kernel is a Gaussian's weights, from the centre out to 3σ, summing
// (both ways) to 1.
func kernel(sigma float64) []float32 {
	r := reach(sigma)
	k := make([]float32, r+1)
	sum := 0.0
	for i := range k {
		v := math.Exp(-float64(i*i) / (2 * sigma * sigma))
		k[i] = float32(v)
		if i == 0 {
			sum += v
		} else {
			sum += 2 * v
		}
	}
	for i := range k {
		k[i] /= float32(sum)
	}
	return k
}

// convPass convolves src into dst with a symmetric kernel, along rows or
// columns; outside is transparent.
func convPass(src, dst []float32, w, h, n int, k []float32, horizontal bool) {
	lines, length := h, w
	if !horizontal {
		lines, length = w, h
	}
	step := n
	if !horizontal {
		step = w * n
	}
	r := len(k) - 1
	for line := range lines {
		base := line * w * n
		if !horizontal {
			base = line * n
		}
		for i := range length {
			for c := range n {
				at := base + i*step + c
				v := src[at] * k[0]
				for j := 1; j <= r; j++ {
					if i-j >= 0 {
						v += src[at-j*step] * k[j]
					}
					if i+j < length {
						v += src[at+j*step] * k[j]
					}
				}
				dst[at] = v
			}
		}
	}
}

// boxes are the three box radii whose blurs together approach a Gaussian
// of sigma (Kovesi's).
func boxes(sigma float64) [3]int {
	wIdeal := math.Sqrt(12*sigma*sigma/3 + 1)
	wl := int(math.Floor(wIdeal))
	if wl%2 == 0 {
		wl--
	}
	wu := wl + 2
	m := int(math.Round((12*sigma*sigma - 3*float64(wl*wl) - 12*float64(wl) - 9) / (-4*float64(wl) - 4)))
	var out [3]int
	for i := range out {
		if i < m {
			out[i] = (wl - 1) / 2
		} else {
			out[i] = (wu - 1) / 2
		}
	}
	return out
}

// boxPass box-blurs src into dst along rows (horizontal) or columns,
// with radius r; outside is transparent.
func boxPass(src, dst []float32, w, h, n, r int, horizontal bool) {
	if r <= 0 {
		copy(dst, src)
		return
	}
	lines, length := h, w
	if !horizontal {
		lines, length = w, h
	}
	k := float32(1) / float32(2*r+1)
	at := func(line, i int) int {
		if horizontal {
			return (line*w + i) * n
		}
		return (i*w + line) * n
	}
	for line := range lines {
		for c := range n {
			var sum float32
			for i := 0; i <= r && i < length; i++ {
				sum += src[at(line, i)+c]
			}
			for i := range length {
				dst[at(line, i)+c] = sum * k
				if j := i + r + 1; j < length {
					sum += src[at(line, j)+c]
				}
				if j := i - r; j >= 0 {
					sum -= src[at(line, j)+c]
				}
			}
		}
	}
}
