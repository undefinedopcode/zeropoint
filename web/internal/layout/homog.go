package layout

import "math"

// homog is a plane's projective map (a transform, flattened: what a 3D
// one does to the plane it's in), as a 3 x 3 matrix by rows: (x, y) goes
// to ((m0 x + m1 y + m2) / w, (m3 x + m4 y + m5) / w), w = m6 x + m7 y + m8.
type homog [9]float64

var identityH = homog{1, 0, 0, 0, 1, 0, 0, 0, 1}

// flatten is what 4 x 4 matrix m does to the plane z = 0.
func flatten(m [16]float64) homog {
	h := homog{m[0], m[1], m[3], m[4], m[5], m[7], m[12], m[13], m[15]}
	return h.norm()
}

// norm scales h so its last entry is 1 or -1 (if it can): the same
// map, w's sign kept (where it isn't above 0 is behind the eye).
func (h homog) norm() homog {
	d := math.Abs(h[8])
	if d == 0 || d == 1 {
		return h
	}
	for i := range h {
		h[i] /= d
	}
	return h
}

func (h homog) affine() bool { return h[6] == 0 && h[7] == 0 && h[8] > 0 }

func (a homog) mul(b homog) homog {
	var o homog
	for i := range 3 {
		for j := range 3 {
			o[i*3+j] = a[i*3]*b[j] + a[i*3+1]*b[3+j] + a[i*3+2]*b[6+j]
		}
	}
	return o
}

func (a homog) inv() homog {
	d := a.det()
	if d == 0 || math.IsNaN(d) {
		return identityH
	}
	return homog{
		(a[4]*a[8] - a[5]*a[7]) / d, (a[2]*a[7] - a[1]*a[8]) / d, (a[1]*a[5] - a[2]*a[4]) / d,
		(a[5]*a[6] - a[3]*a[8]) / d, (a[0]*a[8] - a[2]*a[6]) / d, (a[2]*a[3] - a[0]*a[5]) / d,
		(a[3]*a[7] - a[4]*a[6]) / d, (a[1]*a[6] - a[0]*a[7]) / d, (a[0]*a[4] - a[1]*a[3]) / d,
	}
}

// det is the map's determinant: 0 if it leaves no area (scale(0)), and
// has no inverse.
func (a homog) det() float64 {
	return a[0]*(a[4]*a[8]-a[5]*a[7]) - a[1]*(a[3]*a[8]-a[5]*a[6]) + a[2]*(a[3]*a[7]-a[4]*a[6])
}

// project maps a point as rectangles' corners are (as browsers map them:
// one behind the eye too, through it, by the negative w); false only at
// w = 0.
func (h homog) project(x, y float64) (float64, float64, bool) {
	w := h[6]*x + h[7]*y + h[8]
	if w == 0 {
		return 0, 0, false
	}
	return (h[0]*x + h[1]*y + h[2]) / w, (h[3]*x + h[4]*y + h[5]) / w, true
}

// apply maps a point; false if it goes behind the eye.
func (h homog) apply(x, y float64) (float64, float64, bool) {
	w := h[6]*x + h[7]*y + h[8]
	if w <= 1e-9 {
		return 0, 0, false
	}
	return (h[0]*x + h[1]*y + h[2]) / w, (h[3]*x + h[4]*y + h[5]) / w, true
}
