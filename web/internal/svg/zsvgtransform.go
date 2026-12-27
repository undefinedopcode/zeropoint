package svg

import (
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
	if len(f) != 15 {
		if t, ok := p["transform"]; ok {
			return m.Mul(parseTransform(t))
		}
		return m
	}
	// The reference box: the viewport, from the user space's origin, or
	// the element's own.
	x, y, w, h := 0.0, 0.0, r.vp[0], r.vp[1]
	if f[14] != "view-box" {
		x, y, w, h = 0, 0, 0, 0
		if b, ok := r.stillBox(n, m, pst); ok {
			x, y, w, h = b[0], b[1], b[2]-b[0], b[3]-b[1]
		}
	}
	return m.Mul(StyleTransform(p["-zp-transform"], x, y, w, h))
}

// StyleTransform is a -zp-transform about its reference box.
func StyleTransform(text string, x, y, w, h float64) icon.Affine {
	f := strings.Fields(text)
	if len(f) != 15 {
		return icon.Identity
	}
	var v [14]float64
	for i := range v {
		v[i], _ = strconv.ParseFloat(f[i], 64)
	}
	ox, oy := x+v[10]+v[11]*w, y+v[12]+v[13]*h
	t := icon.Affine{v[0], v[1], v[2], v[3], v[4] + v[6]*w + v[8]*h, v[5] + v[7]*w + v[9]*h}
	return icon.Affine{1, 0, 0, 1, ox, oy}.Mul(t).Mul(icon.Affine{1, 0, 0, 1, -ox, -oy})
}

// stillBox is n's bounding box before its transform, in its parent's
// user space (whose transform is m).
func (r *renderer) stillBox(n *node, m icon.Affine, st state) ([4]float64, bool) {
	return (&renderer{d: r.d, vp: r.vp, used: r.used, ctx: r.ctx, still: n}).bboxOf(n, m, st, m)
}
