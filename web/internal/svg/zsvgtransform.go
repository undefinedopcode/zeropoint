package svg

import (
	"math"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// The page's own transforms of what's in its <svg>s (zeropoint): what
// style sheets and animations set comes as -zp-transform
// (style.SVGTransform), about its origin in its reference box.

// turned is m after n's transform: its style's, or else its attribute's.
// pst is its parent's state.
func (r *renderer) turned(n *node, p map[string]string, m icon.Affine, st, pst state) icon.Affine {
	m = r.turned0(n, p, m, st, pst)
	if v := p["-zp-motion"]; v != "" && n != r.still {
		m = m.Mul(Motion(v))
	}
	return m
}

// Motion is an <animateMotion>'s, six numbers, on top of a transform.
func Motion(v string) icon.Affine {
	f := numbers(v)
	if len(f) != 6 {
		return icon.Identity
	}
	return icon.Affine{f[0], f[1], f[2], f[3], f[4], f[5]}
}

func (r *renderer) turned0(n *node, p map[string]string, m icon.Affine, st, pst state) icon.Affine {
	if n == r.still {
		return m
	}
	f := strings.Fields(p["-zp-transform"])
	if len(f) != 15 && len(f) != 19 {
		if t := p["transform"]; t != "" && t != n.attr["transform"] {
			if a, ok := cssTransform(t); ok {
				return m.Mul(a)
			}
		}
		return m.Mul(parseTransform(n.attr["transform"]))
	}
	// The reference box: the viewport, from the user space's origin, or
	// the element's own.
	x, y, w, h := 0.0, 0.0, r.vp[0], r.vp[1]
	if box := f[len(f)-1]; box != "view-box" {
		x, y, w, h = 0, 0, 0, 0
		if b, ok := r.stillBox(n, m, pst, box == "stroke-box" || box == "border-box"); ok {
			x, y, w, h = b[0], b[1], b[2]-b[0], b[3]-b[1]
		}
	}
	return m.Mul(StyleTransform(p["-zp-transform"], x, y, w, h))
}

// StyleTransform is a -zp-transform about its reference box.
func StyleTransform(text string, x, y, w, h float64) icon.Affine {
	f := strings.Fields(text)
	if len(f) != 15 && len(f) != 19 {
		return icon.Identity
	}
	var v [18]float64 // (the last four for what's moved along a path)
	for i := range f[:len(f)-1] {
		v[i], _ = strconv.ParseFloat(f[i], 64)
	}
	ox, oy := x+v[10]+v[11]*w, y+v[12]+v[13]*h
	t := icon.Affine{v[0], v[1], v[2], v[3], v[4] + v[6]*w + v[8]*h + v[14]*x + v[16]*y, v[5] + v[7]*w + v[9]*h + v[15]*x + v[17]*y}
	return icon.Affine{1, 0, 0, 1, ox, oy}.Mul(t).Mul(icon.Affine{1, 0, 0, 1, -ox, -oy})
}

// stillBox is n's bounding box before its transform, in its parent's
// user space (whose transform is m), with its strokes if stroked.
func (r *renderer) stillBox(n *node, m icon.Affine, st state, stroked bool) ([4]float64, bool) {
	return (&renderer{d: r.d, vp: r.vp, used: r.used, ctx: r.ctx, still: n, stroked: stroked}).bboxOf(n, m, st, m)
}

// cssTransform reads a transform as style sheets write it (an SVG file's
// own: a page's come worked out): its functions with units, or the ones
// attributes don't have. False if it's no good.
func cssTransform(s string) (icon.Affine, bool) {
	s = strings.TrimSpace(s)
	if s == "none" {
		return icon.Identity, true
	}
	m := icon.Identity
	for s != "" {
		open, close := strings.IndexByte(s, '('), strings.IndexByte(s, ')')
		if open < 0 || close < open {
			return icon.Identity, false
		}
		name := strings.ToLower(strings.TrimSpace(s[:open]))
		var v []float64
		for _, a := range strings.FieldsFunc(s[open+1:close], func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
			n := 1.0
			for _, u := range [...]struct {
				unit string
				of   float64
			}{{"px", 1}, {"deg", 1}, {"grad", .9}, {"rad", 180 / math.Pi}, {"turn", 360}, {"%", .01}} {
				if b, ok := strings.CutSuffix(a, u.unit); ok {
					a, n = b, u.of
					break
				}
			}
			f, err := strconv.ParseFloat(a, 64)
			if err != nil {
				return icon.Identity, false
			}
			v = append(v, f*n)
		}
		s = strings.TrimSpace(s[close+1:])
		if len(v) == 0 {
			return icon.Identity, false
		}
		two := func(def float64) float64 {
			if len(v) > 1 {
				return v[1]
			}
			return def
		}
		tan := func(d float64) float64 { return math.Tan(d * math.Pi / 180) }
		t := icon.Identity
		switch name {
		case "matrix":
			if len(v) != 6 {
				return icon.Identity, false
			}
			t = icon.Affine(v)
		case "translate":
			t[4], t[5] = v[0], two(0)
		case "translatex":
			t[4] = v[0]
		case "translatey":
			t[5] = v[0]
		case "scale":
			t[0], t[3] = v[0], two(v[0])
		case "scalex":
			t[0] = v[0]
		case "scaley":
			t[3] = v[0]
		case "rotate", "rotatez":
			sin, cos := math.Sincos(v[0] * math.Pi / 180)
			t = icon.Affine{cos, sin, -sin, cos, 0, 0}
			if len(v) == 3 { // (as attributes have it: files do)
				t = icon.Affine{1, 0, 0, 1, v[1], v[2]}.Mul(t).Mul(icon.Affine{1, 0, 0, 1, -v[1], -v[2]})
			}
		case "skew":
			t[2], t[1] = tan(v[0]), tan(two(0))
		case "skewx":
			t[2] = tan(v[0])
		case "skewy":
			t[1] = tan(v[0])
		default:
			return icon.Identity, false
		}
		m = m.Mul(t)
	}
	return m, true
}
