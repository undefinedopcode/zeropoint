package style

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// 3D transforms: transform's functions as a 4 x 4 matrix, perspective,
// perspective-origin, transform-style and backface-visibility.

// Mat4 is a 4 x 4 matrix, by rows, for column vectors (x' = M x).
type Mat4 [16]float64

// Identity4 is the identity matrix.
var Identity4 = Mat4{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}

// Mul is a b (b first, then a).
func (a Mat4) Mul(b Mat4) Mat4 {
	var o Mat4
	for i := range 4 {
		for j := range 4 {
			o[i*4+j] = a[i*4]*b[j] + a[i*4+1]*b[4+j] + a[i*4+2]*b[8+j] + a[i*4+3]*b[12+j]
		}
	}
	return o
}

// Translate4 moves by x, y, z.
func Translate4(x, y, z float64) Mat4 {
	return Mat4{1, 0, 0, x, 0, 1, 0, y, 0, 0, 1, z, 0, 0, 0, 1}
}

// Perspective4 is a perspective from distance d (none for 0).
func Perspective4(d float64) Mat4 {
	m := Identity4
	if d > 0 {
		m[14] = -1 / max(d, 1)
	}
	return m
}

// Is2D says whether m is a 2D transform.
func (m Mat4) Is2D() bool {
	return m[2] == 0 && m[6] == 0 && m[8] == 0 && m[9] == 0 && m[10] == 1 && m[11] == 0 &&
		m[12] == 0 && m[13] == 0 && m[14] == 0 && m[15] == 1
}

// Matrix4 is the transform functions fs as one matrix, for a box w x h
// (what percentages are of).
// SVGTransform is s's transforms as an SVG's drawing takes them (the
// svg package's -zp-transform), for an element in one: the matrix, what a
// reference box a pixel wider and one a pixel taller add to its last
// column, the origin (pixels, and parts of the box), and which box that
// is ("": it has none).
//
// attr is what its transform attribute does (ok: it has one). It counts
// where its style says nothing of transform, about the style's origin and
// after its translate, rotate and scale. moved is where its offset-path
// puts its anchor in its user space, and how it's turned there; the four
// numbers more that go with that are what a reference box a pixel to the
// right and one a pixel down add to the last column.
func SVGTransform(s *Style, attr func() (m [6]float64, ok bool), moved func(o *Offset) (x, y, angle float64, ok bool)) string {
	fs := s.Transforms
	x, y := s.TransformOriginX, s.TransformOriginY
	if len(s.Transform) == 0 && !s.TransformNone {
		if a, ok := attr(); ok {
			if len(fs) == 0 && (s.TransformOrigin == nil || x == Length{} && y == Length{}) {
				return "" // (the attribute does, by itself)
			}
			n := TransformFn{Name: "matrix"}
			copy(n.N[:], a[:])
			fs = append(slices.Clip(fs), n)
		}
	}
	if len(fs) == 0 && !s.TransformNone {
		return ""
	}
	at := func(bx, by, w, h float32) Mat4 { return Matrix4(fs, w, h) }
	along := false
	if s.Offset.HasPath() {
		if px, py, angle, ok := moved(s.Offset); ok {
			along = true
			at = func(bx, by, w, h float32) Mat4 {
				ox, oy := x.Resolve(w), y.Resolve(h)
				ax, ay := ox, oy
				if a := s.Offset.Anchor; a != nil {
					ax, ay = a[0].Resolve(w), a[1].Resolve(h)
				}
				return Matrix4(placeOffset(fs, px-float64(bx+ox), py-float64(by+oy), float64(ax-ox), float64(ay-oy), angle), w, h)
			}
		}
	}
	m, w, h := at(0, 0, 0, 0), at(0, 0, 1, 0), at(0, 0, 0, 1)
	x0, y0 := x.Resolve(0), y.Resolve(0)
	var b strings.Builder
	for _, v := range []float64{m[0], m[4], m[1], m[5], m[3], m[7], w[3] - m[3], w[7] - m[7], h[3] - m[3], h[7] - m[7],
		float64(x0), float64(x.Resolve(1) - x0), float64(y0), float64(y.Resolve(1) - y0)} {
		b.WriteString(strconv.FormatFloat(v, 'g', 9, 64) + " ")
	}
	if along {
		r, d := at(1, 0, 0, 0), at(0, 1, 0, 0)
		for _, v := range []float64{r[3] - m[3], r[7] - m[7], d[3] - m[3], d[7] - m[7]} {
			b.WriteString(strconv.FormatFloat(v, 'g', 9, 64) + " ")
		}
	}
	return b.String() + orDefault(s.TransformBox, "view-box")
}

func Matrix4(fs []TransformFn, w, h float32) Mat4 {
	m := Identity4
	for _, f := range fs {
		var t Mat4
		n := f.N
		switch f.Name {
		case "translate":
			t = Translate4(float64(f.L[0].Resolve(w)), float64(f.L[1].Resolve(h)), n[0])
		case "scale":
			t = Mat4{n[0], 0, 0, 0, 0, n[1], 0, 0, 0, 0, n[2], 0, 0, 0, 0, 1}
		case "rotate":
			c, s := math.Cos(n[0]), math.Sin(n[0])
			if q := n[0] / (math.Pi / 2); math.Abs(q-math.Round(q)) < 1e-12 {
				c, s = math.Round(c), math.Round(s) // (quarter turns are exact)
			}
			t = Mat4{c, -s, 0, 0, s, c, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
		case "rotate3d":
			t = rotate4(n[0], n[1], n[2], n[3])
		case "skew":
			t = Mat4{1, math.Tan(n[0]), 0, 0, math.Tan(n[1]), 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
		case "matrix":
			t = Mat4{n[0], n[2], 0, n[4], n[1], n[3], 0, n[5], 0, 0, 1, 0, 0, 0, 0, 1}
		case "matrix3d":
			for r := range 4 {
				for c := range 4 {
					t[r*4+c] = n[c*4+r]
				}
			}
		case "perspective":
			t = Perspective4(n[0])
		default:
			continue
		}
		m = m.Mul(t)
	}
	return m
}

// rotate4 turns by angle a about the axis (x, y, z), as CSS's rotate3d.
func rotate4(x, y, z, a float64) Mat4 {
	l := math.Sqrt(x*x + y*y + z*z)
	if l == 0 {
		return Identity4
	}
	x, y, z = x/l, y/l, z/l
	sc := math.Sin(a/2) * math.Cos(a/2)
	sq := math.Sin(a/2) * math.Sin(a/2)
	return Mat4{
		1 - 2*(y*y+z*z)*sq, 2 * (x*y*sq - z*sc), 2 * (x*z*sq + y*sc), 0,
		2 * (x*y*sq + z*sc), 1 - 2*(x*x+z*z)*sq, 2 * (y*z*sq - x*sc), 0,
		2 * (x*z*sq - y*sc), 2 * (y*z*sq + x*sc), 1 - 2*(x*x+y*y)*sq, 0,
		0, 0, 0, 1,
	}
}

// matrixValue serializes m as getComputedStyle does: matrix() if it's
// 2D, else matrix3d() (by columns).
func matrixValue(m Mat4) string {
	f := func(v float64) string {
		v = math.Round(v*1e6) / 1e6
		if v == 0 {
			v = 0 // no -0
		}
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	if m.Is2D() {
		return "matrix(" + strings.Join([]string{f(m[0]), f(m[4]), f(m[1]), f(m[5]), f(m[3]), f(m[7])}, ", ") + ")"
	}
	parts := make([]string, 0, 16)
	for c := range 4 {
		for r := range 4 {
			parts = append(parts, f(m[r*4+c]))
		}
	}
	return "matrix3d(" + strings.Join(parts, ", ") + ")"
}

func (l Length) hasPct() bool { return l.Pct != 0 || l.pct }

func init() {
	reg("perspective", false, "none", func(c *computer, v []css.Token) bool {
		if kw(v) == "none" {
			c.s.Perspective = 0
			return true
		}
		l, ok := c.u.parseLength(v, 0)
		if !ok || l.hasPct() {
			return false
		}
		c.s.Perspective = max(l.Resolve(0), 1e-9) // (0px isn't none)
		return true
	}, field(func(s *Style) *float32 { return &s.Perspective }))
	reg("perspective-origin", false, "50% 50%", func(c *computer, v []css.Token) bool {
		x, y, ok := c.position(v)
		if ok {
			c.s.PerspectiveOrigin = &[2]Length{x, y}
		}
		return ok
	}, field(func(s *Style) **[2]Length { return &s.PerspectiveOrigin }))
	reg("transform-style", false, "flat", func(c *computer, v []css.Token) bool {
		switch k := kw(v); k {
		case "flat", "preserve-3d":
			c.s.Preserve3D = k == "preserve-3d"
			return true
		}
		return false
	}, field(func(s *Style) *bool { return &s.Preserve3D }))
	reg("backface-visibility", false, "visible", func(c *computer, v []css.Token) bool {
		switch k := kw(v); k {
		case "visible", "hidden":
			c.s.BackfaceHidden = k == "hidden"
			return true
		}
		return false
	}, field(func(s *Style) *bool { return &s.BackfaceHidden }))
	reg("transform-box", false, "view-box", func(c *computer, v []css.Token) bool {
		switch k := kw(v); k {
		case "content-box", "border-box", "fill-box", "stroke-box", "view-box":
			c.s.TransformBox = k
			if k == "view-box" {
				c.s.TransformBox = ""
			}
			return true
		}
		return false
	}, field(func(s *Style) *string { return &s.TransformBox }))
	for _, n := range []string{"perspective", "perspective-origin", "transform-style", "backface-visibility"} {
		aliases["-webkit-"+n] = n
	}
}

// transform3dValue is the computed value of the properties here.
func transform3dValue(s *Style, p string, w, h float32, sized bool) (string, bool) {
	switch p {
	case "perspective":
		if s.Perspective == 0 {
			return "none", true
		}
		if s.Perspective <= 1e-9 {
			return "0px", true
		}
		return px(s.Perspective), true
	case "perspective-origin":
		x, y := Pct(50), Pct(50)
		if o := s.PerspectiveOrigin; o != nil {
			x, y = o[0], o[1]
		}
		if sized {
			return px(x.Resolve(w)) + " " + px(y.Resolve(h)), true
		}
		return x.String() + " " + y.String(), true
	case "transform-box":
		return orDefault(s.TransformBox, "view-box"), true
	case "transform-style":
		if s.Preserve3D {
			return "preserve-3d", true
		}
		return "flat", true
	case "backface-visibility":
		if s.BackfaceHidden {
			return "hidden", true
		}
		return "visible", true
	}
	return "", false
}

// Flat says whether m has no inverse: it scales by nothing some way.
func (m Mat4) Flat() bool { return m.Det() == 0 }

// Det is m's determinant.
func (m Mat4) Det() float64 {
	d := 0.0
	for c := range 4 {
		var in [9]float64 // m without its first row and column c
		for r := range 3 {
			k := 0
			for q := range 4 {
				if q != c {
					in[r*3+k] = m[(r+1)*4+q]
					k++
				}
			}
		}
		minor := in[0]*(in[4]*in[8]-in[5]*in[7]) - in[1]*(in[3]*in[8]-in[5]*in[6]) + in[2]*(in[3]*in[7]-in[4]*in[6])
		if c%2 == 1 {
			minor = -minor
		}
		d += m[c] * minor
	}
	return d
}
