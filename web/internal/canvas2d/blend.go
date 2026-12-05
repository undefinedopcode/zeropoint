package canvas2d

import "math"

// blendColor is a blend mode's B(Cb, Cs): the backdrop's colour and the
// source's, straight (not premultiplied), 0..1.
func blendColor(op Op, br, bg, bb, sr, sg, sb float64) (float64, float64, float64) {
	switch op {
	case Hue:
		return setLum3(setSat3(sr, sg, sb, sat(br, bg, bb)), lum(br, bg, bb))
	case Saturation:
		return setLum3(setSat3(br, bg, bb, sat(sr, sg, sb)), lum(br, bg, bb))
	case ColorMode:
		return setLum(sr, sg, sb, lum(br, bg, bb))
	case Luminosity:
		return setLum(br, bg, bb, lum(sr, sg, sb))
	}
	return separable(op, br, sr), separable(op, bg, sg), separable(op, bb, sb)
}

func separable(op Op, cb, cs float64) float64 {
	switch op {
	case Multiply:
		return cb * cs
	case Screen:
		return cb + cs - cb*cs
	case Overlay:
		return hardLight(cs, cb)
	case Darken:
		return math.Min(cb, cs)
	case Lighten:
		return math.Max(cb, cs)
	case ColorDodge:
		switch {
		case cb == 0:
			return 0
		case cs >= 1:
			return 1
		}
		return math.Min(1, cb/(1-cs))
	case ColorBurn:
		switch {
		case cb >= 1:
			return 1
		case cs <= 0:
			return 0
		}
		return 1 - math.Min(1, (1-cb)/cs)
	case HardLight:
		return hardLight(cb, cs)
	case SoftLight:
		if cs <= 0.5 {
			return cb - (1-2*cs)*cb*(1-cb)
		}
		var d float64
		if cb <= 0.25 {
			d = ((16*cb-12)*cb + 4) * cb
		} else {
			d = math.Sqrt(cb)
		}
		return cb + (2*cs-1)*(d-cb)
	case Difference:
		return math.Abs(cb - cs)
	case Exclusion:
		return cb + cs - 2*cb*cs
	}
	return cs
}

func hardLight(cb, cs float64) float64 {
	if cs <= 0.5 {
		return cb * 2 * cs
	}
	s := 2*cs - 1
	return cb + s - cb*s
}

func lum(r, g, b float64) float64 { return 0.3*r + 0.59*g + 0.11*b }

func clipColor(r, g, b float64) (float64, float64, float64) {
	l := lum(r, g, b)
	n, x := math.Min(r, math.Min(g, b)), math.Max(r, math.Max(g, b))
	if n < 0 {
		r, g, b = l+(r-l)*l/(l-n), l+(g-l)*l/(l-n), l+(b-l)*l/(l-n)
	}
	if x > 1 {
		r, g, b = l+(r-l)*(1-l)/(x-l), l+(g-l)*(1-l)/(x-l), l+(b-l)*(1-l)/(x-l)
	}
	return r, g, b
}

func setLum(r, g, b, l float64) (float64, float64, float64) {
	d := l - lum(r, g, b)
	return clipColor(r+d, g+d, b+d)
}

func setLum3(c [3]float64, l float64) (float64, float64, float64) { return setLum(c[0], c[1], c[2], l) }

func sat(r, g, b float64) float64 {
	return math.Max(r, math.Max(g, b)) - math.Min(r, math.Min(g, b))
}

// setSat gives the colour saturation s, keeping its hue.
func setSat3(r, g, b, s float64) [3]float64 {
	c := [3]float64{r, g, b}
	// The indices of the largest, middle and smallest.
	mx, md, mn := 0, 1, 2
	if c[mx] < c[md] {
		mx, md = md, mx
	}
	if c[md] < c[mn] {
		md, mn = mn, md
	}
	if c[mx] < c[md] {
		mx, md = md, mx
	}
	var out [3]float64
	if c[mx] > c[mn] {
		out[md] = (c[md] - c[mn]) * s / (c[mx] - c[mn])
		out[mx] = s
	}
	return out
}
