package jxl

import "math"

// toSRGB is what turns the picture's colours to sRGB (nil: they are, or
// what they are isn't known, or they're HDR ones, left as they are).
func (h *header) toSRGB() func(pix []uint8, step int) {
	if h.icc || h.transfer == pqTF || h.transfer == hlgTF {
		return nil
	}
	near := true
	for i, p := range h.primaries {
		if i < 3 && h.grey {
			continue
		}
		near = near && math.Abs(p[0]-srgbXY[i][0]) < 1e-3 && math.Abs(p[1]-srgbXY[i][1]) < 1e-3
	}
	linear := func(v float64) float64 { // (sRGB's, and what isn't known)
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	switch {
	case h.transfer == linearTF:
		linear = func(v float64) float64 { return v }
	case h.transfer == gammaTF && h.gamma > 0:
		linear = func(v float64) float64 { return math.Pow(v, 1/h.gamma) }
	case h.transfer == dciTF:
		linear = func(v float64) float64 { return math.Pow(v, 2.6) }
	case near:
		return nil // (BT.709's is shown as sRGB's, as browsers do)
	}
	from, ok1 := toXYZ(h.primaries)
	to, ok2 := toXYZ(srgbXY)
	back, ok3 := inverse(to)
	if !ok1 || !ok2 || !ok3 {
		return nil
	}
	// White stays white (each scaled so in toXYZ).
	m := times(back, from)
	if near || h.grey {
		m = [3][3]float64{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}
	}
	var in [256]float32
	for i := range in {
		in[i] = float32(linear(float64(i) / 255))
	}
	const steps = 4096
	out := make([]uint8, steps+1)
	for i := range out {
		v := float64(i) / steps
		if v <= 0.0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1/2.4) - 0.055
		}
		out[i] = uint8(v*255 + 0.5)
	}
	var f [3][3]float32
	for i := range f {
		for j := range f[i] {
			f[i][j] = float32(m[i][j])
		}
	}
	return func(p []uint8, step int) {
		for ; len(p) >= step; p = p[step:] {
			r, g, b := in[p[0]], in[p[1]], in[p[2]]
			for i := range 3 {
				v := f[i][0]*r + f[i][1]*g + f[i][2]*b
				p[i] = out[int(max(0, min(v, 1))*steps+0.5)]
			}
		}
	}
}

// toXYZ is the matrix from linear RGB of primaries p, whose white is
// (1, 1, 1) in both: XYZ scaled by it (as seen by an eye used to it).
func toXYZ(p [4][2]float64) (m [3][3]float64, ok bool) {
	if p[3][1] <= 0 {
		return m, false
	}
	white := [3]float64{p[3][0] / p[3][1], 1, (1 - p[3][0] - p[3][1]) / p[3][1]}
	for j := range 3 {
		m[0][j], m[1][j], m[2][j] = p[j][0], p[j][1], 1-p[j][0]-p[j][1]
	}
	inv, ok := inverse(m)
	if !ok {
		return m, false
	}
	for j := range 3 {
		s := inv[j][0]*white[0] + inv[j][1]*white[1] + inv[j][2]*white[2]
		for i := range 3 {
			m[i][j] *= s
		}
	}
	// (white points differ: von Kries in XYZ would tint; Bradford's cones)
	const (
		wx, wz = 0.3127 / 0.3290, (1 - 0.3127 - 0.3290) / 0.3290
	)
	if math.Abs(white[0]-wx) < 1e-3 && math.Abs(white[2]-wz) < 1e-3 {
		return m, true
	}
	cone := [3][3]float64{{0.8951, 0.2664, -0.1614}, {-0.7502, 1.7135, 0.0367}, {0.0389, -0.0685, 1.0296}}
	uncone, _ := inverse(cone)
	var scale [3][3]float64
	for i := range 3 {
		a := cone[i][0]*white[0] + cone[i][1]*white[1] + cone[i][2]*white[2]
		b := cone[i][0]*wx + cone[i][1] + cone[i][2]*wz
		if a <= 0 {
			return m, false
		}
		scale[i][i] = b / a
	}
	return times(times(uncone, times(scale, cone)), m), true
}

func times(a, b [3][3]float64) (m [3][3]float64) {
	for i := range 3 {
		for j := range 3 {
			for k := range 3 {
				m[i][j] += a[i][k] * b[k][j]
			}
		}
	}
	return m
}

func inverse(m [3][3]float64) (n [3][3]float64, ok bool) {
	c := func(i, j int) float64 {
		a, b, x, y := (i+1)%3, (i+2)%3, (j+1)%3, (j+2)%3
		return m[a][x]*m[b][y] - m[a][y]*m[b][x]
	}
	det := m[0][0]*c(0, 0) + m[0][1]*c(0, 1) + m[0][2]*c(0, 2)
	if math.Abs(det) < 1e-9 || math.IsNaN(det) {
		return n, false
	}
	for i := range 3 {
		for j := range 3 {
			n[j][i] = c(i, j) / det
		}
	}
	return n, true
}
