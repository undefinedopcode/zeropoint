package style

import (
	"math"
	"strconv"
	"strings"
	"unique"
)

// Colour spaces: a colour that isn't one of the old sRGB syntaxes' keeps
// the space it was written in, for what the page reads, for mixing and
// for animating; what's painted is its nearest in sRGB.

// space is a colour space.
type space uint8

const (
	spRGB space = iota
	spLinear
	spP3
	spP3Linear
	spA98
	spProPhoto
	spRec2020
	spXYZ50
	spXYZ65
	spLab
	spLCH
	spOklab
	spOklch
	spHSL
	spHWB
)

var spaceNames = [...]string{"srgb", "srgb-linear", "display-p3", "display-p3-linear", "a98-rgb", "prophoto-rgb", "rec2020",
	"xyz-d50", "xyz-d65", "lab", "lch", "oklab", "oklch", "hsl", "hwb"}

// spaceOf is the space called name; the cylindrical and Lab ones too if
// all (color-mix()'s and gradients', not color()'s).
func spaceOf(name string, all bool) (space, bool) {
	name = strings.ToLower(name)
	if name == "xyz" {
		return spXYZ65, true
	}
	for i, n := range spaceNames {
		if n == name && (all || space(i) < spLab) {
			return space(i), true
		}
	}
	return 0, false
}

// hue is which component of a colour in s is its hue (-1: none is).
func (s space) hue() int {
	switch s {
	case spLCH, spOklch:
		return 2
	case spHSL, spHWB:
		return 0
	}
	return -1
}

// spaced is a colour in a space: its components (hues in degrees; hsl's
// and hwb's others from 0 to 1), its alpha, and which are none (by bit:
// 3 is the alpha's).
type spaced struct {
	sp   space
	v    [3]float64
	a    float64
	none uint8
	// old: said in an old syntax (rgb(), hsl(), hwb(): with a none in it,
	// or relative).
	old bool
}

// wide is a spaced as a Color holds it.
type wide struct {
	sp   space
	v    [3]float32
	a    float32
	none uint8
	old  bool
}

const alphaNone = 8

// spaced is c in its own space (sRGB for one of the old syntaxes), and
// whether it has one.
func (c Color) spaced() (spaced, bool) {
	if c.wide == (unique.Handle[wide]{}) {
		return spaced{sp: spRGB, v: [3]float64{float64(c.R), float64(c.G), float64(c.B)}, a: float64(c.A)}, false
	}
	w := c.wide.Value()
	return spaced{sp: w.sp, v: [3]float64{float64(w.v[0]), float64(w.v[1]), float64(w.v[2])}, a: float64(w.a), none: w.none, old: w.old}, true
}

// color is s as a Color.
func (s spaced) color() Color {
	r := s.to(spRGB)
	w := wide{sp: s.sp, v: [3]float32{float32(s.v[0]), float32(s.v[1]), float32(s.v[2])}, a: float32(s.a), none: s.none, old: s.old}
	for i := range r.v {
		r.v[i] = used(r.v[i], math.MaxFloat32)
	}
	return Color{R: clamp01(float32(r.v[0])), G: clamp01(float32(r.v[1])), B: clamp01(float32(r.v[2])), A: clamp01(float32(s.a)), wide: unique.Make(w)}
}

// legacy is s as one of the old syntaxes has it: in sRGB, clamped.
func (s spaced) legacy() Color {
	c := s.color()
	c.wide = unique.Handle[wide]{}
	return c
}

func (s spaced) String() string {
	n := func(i int, k float64, unit string) string {
		if s.none&(1<<i) != 0 {
			return "none"
		}
		v := s.a
		if i < 3 {
			v = s.v[i]
		}
		if v*k > math.MaxFloat32 || v*k < -math.MaxFloat32 {
			if v < 0 {
				return "calc(-infinity" + strings.Replace(unit, "%", " * 1%", 1) + ")"
			}
			return "calc(infinity" + strings.Replace(unit, "%", " * 1%", 1) + ")"
		}
		return six(float32(v*k)) + unit
	}
	var out string
	switch s.sp {
	case spHSL, spHWB:
		out = spaceNames[s.sp] + "(" + n(0, 1, "") + " " + n(1, 100, "%") + " " + n(2, 100, "%")
	case spLab, spLCH, spOklab, spOklch:
		out = spaceNames[s.sp] + "(" + n(0, 1, "") + " " + n(1, 1, "") + " " + n(2, 1, "")
	default:
		out = "color(" + spaceNames[s.sp] + " " + n(0, 1, "") + " " + n(1, 1, "") + " " + n(2, 1, "")
	}
	if s.a < 1 || s.none&alphaNone != 0 {
		out += " / " + n(3, 1, "")
	}
	return out + ")"
}

// six writes a component to six digits.
func six(f float32) string {
	v := float64(f)
	switch a := math.Abs(v); {
	case v == 0 || math.IsNaN(v):
		return "0"
	case a >= 1e6 || a < 1e-6:
		s := strconv.FormatFloat(v, 'e', 5, 64)
		// (e-07 is e-7)
		m, e, _ := strings.Cut(s, "e")
		return m + "e" + e[:1] + strings.TrimLeft(e[1:], "0")
	default:
		s := strconv.FormatFloat(v, 'f', max(0, 5-int(math.Floor(math.Log10(a)))), 64)
		if strings.Contains(s, ".") {
			s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
		}
		if s == "-0" {
			return "0"
		}
		return s
	}
}

type mat3 [3][3]float64

func (m *mat3) mul(v [3]float64) (o [3]float64) {
	for i := range 3 {
		o[i] = m[i][0]*v[0] + m[i][1]*v[1] + m[i][2]*v[2]
	}
	return o
}

func (m *mat3) inverse() *mat3 {
	c := func(a, b, d, e int) float64 { return m[a][b]*m[d][e] - m[a][e]*m[d][b] }
	det := m[0][0]*c(1, 1, 2, 2) - m[0][1]*c(1, 0, 2, 2) + m[0][2]*c(1, 0, 2, 1)
	return &mat3{
		{c(1, 1, 2, 2) / det, -c(0, 1, 2, 2) / det, c(0, 1, 1, 2) / det},
		{-c(1, 0, 2, 2) / det, c(0, 0, 2, 2) / det, -c(0, 0, 1, 2) / det},
		{c(1, 0, 2, 1) / det, -c(0, 0, 2, 1) / det, c(0, 0, 1, 1) / det},
	}
}

// Everything goes by way of XYZ, its white D50 (as colour profiles, and
// Chrome, have it).
var (
	toD50 = map[space]*mat3{
		spRGB:      {{0.436065674, 0.385147095, 0.143066406}, {0.222488403, 0.716873169, 0.060607910}, {0.013916016, 0.097076416, 0.714096069}},
		spP3:       {{0.51510214, 0.29196481, 0.15715305}, {0.24118184, 0.69223628, 0.06658188}, {-0.00104939, 0.04188178, 0.78437761}},
		spA98:      {{0.6097412109375, 0.2052764892578125, 0.1491851806640625}, {0.3111114501953125, 0.6256713867187500, 0.0632171630859375}, {0.0194702148437500, 0.0608673095703125, 0.7445678710937500}},
		spProPhoto: {{0.79767007, 0.13519400, 0.03135592}, {0.28803900, 0.71187436, 0.00008664}, {0.00000024, -0.00000143, 0.82521111}},
		spRec2020:  {{0.67345893, 0.16566089, 0.12510018}, {0.27903329, 0.67533791, 0.04562880}, {-0.00193136, 0.02997940, 0.79716196}},
		spXYZ65:    d50to65.inverse(),
	}
	fromD50 = func() map[space]*mat3 {
		out := map[space]*mat3{}
		for s, m := range toD50 {
			out[s] = m.inverse()
		}
		return out
	}()
	d50to65 = &mat3{{0.9555367, -0.0230602, 0.0632185}, {-0.0283154, 1.0099514, 0.0210260}, {0.0123088, -0.0205006, 1.3301947}}
	lmsOf   = &mat3{{0.8190224432164319, 0.3619062562801221, -0.12887378261216414}, {0.0329836671980271, 0.9292868468965546, 0.03614466816999844}, {0.048177199566046255, 0.26423952494422764, 0.6335478258136937}}
	labOf   = &mat3{{0.2104542553, 0.7936177850, -0.0040720468}, {1.9779984951, -2.4285922050, 0.4505937099}, {0.0259040371, 0.7827717662, -0.8086757660}}
	lmsTo   = lmsOf.inverse()
	labTo   = labOf.inverse()
)

// Lab's white, and its curve's ends.
var labWhite = [3]float64{0.9642, 1, 0.8251}

const labK, labE = 24389.0 / 27, 216.0 / 24389

// decode is component v, encoded as s has it, in linear light; encode
// the other way. Below zero they mirror.
func (s space) decode(v float64) float64 {
	a := math.Abs(v)
	switch s {
	case spRGB, spP3:
		if a <= 0.04045 {
			a /= 12.92
		} else {
			a = math.Pow((a+0.055)/1.055, 2.4)
		}
	case spA98:
		a = math.Pow(a, 2.2)
	case spProPhoto:
		if a < 16*0.001953125 {
			a /= 16
		} else {
			a = math.Pow(a, 1.8)
		}
	case spRec2020:
		if a < 0.0812428582 {
			a /= 4.5
		} else {
			a = math.Pow((a+0.09929682680944)/1.09929682680944, 1/0.45)
		}
	}
	return math.Copysign(a, v)
}

func (s space) encode(v float64) float64 {
	a := math.Abs(v)
	switch s {
	case spRGB, spP3:
		if a <= 0.0031308 {
			a *= 12.92
		} else {
			a = 1.055*math.Pow(a, 1/2.4) - 0.055
		}
	case spA98:
		a = math.Pow(a, 1/2.2)
	case spProPhoto:
		a = math.Pow(a, 1/1.8) // (Chrome has no straight part here)
	case spRec2020:
		if a < 0.018053968510807 {
			a *= 4.5
		} else {
			a = 1.09929682680944*math.Pow(a, 0.45) - 0.09929682680944
		}
	}
	return math.Copysign(a, v)
}

// quickEncode is sRGB's encode as Chrome has it from srgb-linear itself:
// by its colour profile code (skcms), whose quick pow() is a hair off.
func quickEncode(v float64) float64 {
	a := float32(math.Abs(v))
	if a < 0.04045/12.92 {
		a *= 12.92
	} else {
		// (ax)^g + e, e making 1 of 1)
		k := pow32(1/1.055, -2.4)
		a = pow32(k*a, 1/2.4) + (1 - pow32(k, 1/2.4))
	}
	return math.Copysign(float64(a), v)
}

func pow32(x, y float32) float32 {
	switch {
	case x <= 0:
		return 0
	case x == 1:
		return 1
	}
	b := math.Float32bits(x)
	e := float32(b) * (1.0 / (1 << 23))
	m := math.Float32frombits(b&0x007fffff | 0x3f000000)
	x = (float32(float32(e-124.225514990)-float32(1.498030302*m)) - float32(1.725879990/float32(0.3520887068+m))) * y
	f := x - float32(math.Floor(float64(x)))
	x = float32(float32(x+121.274057500)-float32(1.490129070*f)) + float32(27.728023300/float32(4.84252568-f))
	return math.Float32frombits(uint32(float32(1<<23) * x))
}

// linear is the space whose matrix s has.
func (s space) linear() space {
	switch s {
	case spLinear:
		return spRGB
	case spP3Linear:
		return spP3
	}
	return s
}

// d50 is s in XYZ (D50), none as 0.
func (s spaced) d50() [3]float64 {
	v := s.v
	switch s.sp {
	case spXYZ50:
		return v
	case spLab, spLCH:
		if s.sp == spLCH {
			v = rect(v)
		}
		fy := (v[0] + 16) / 116
		var o [3]float64
		for i, f := range [3]float64{fy + v[1]/500, fy, fy - v[2]/200} {
			if f*f*f > labE {
				o[i] = f * f * f * labWhite[i]
			} else {
				o[i] = (116*f - 16) / labK * labWhite[i]
			}
		}
		return o
	case spOklab, spOklch:
		if s.sp == spOklch {
			v = rect(v)
		}
		l := labTo.mul(v)
		for i := range l {
			l[i] = l[i] * l[i] * l[i]
		}
		return toD50[spXYZ65].mul(lmsTo.mul(l))
	case spHSL:
		v[0], v[1], v[2] = hslRGB(v[0], v[1], v[2])
		s.sp = spRGB
	case spHWB:
		v = hwbRGB(v)
		s.sp = spRGB
	}
	if s.sp != spXYZ65 {
		for i := range v {
			v[i] = s.sp.decode(v[i])
		}
	}
	return toD50[s.sp.linear()].mul(v)
}

// rect is lightness, chroma, hue as lightness, a, b; polar the other
// way.
func rect(v [3]float64) [3]float64 {
	sin, cos := math.Sincos(v[2] * math.Pi / 180)
	return [3]float64{v[0], v[1] * cos, v[1] * sin}
}

func polar(v [3]float64) [3]float64 {
	return [3]float64{v[0], math.Hypot(v[1], v[2]), degrees(math.Atan2(v[2], v[1]) * 180 / math.Pi)}
}

// degrees is h from 0 to 360.
func degrees(h float64) float64 {
	if h = math.Mod(h, 360); h < 0 {
		h += 360
	}
	return h
}

// Which component is like which in other spaces: a none is carried over
// to it.
const (
	likeNothing = iota
	likeRed
	likeGreen
	likeBlue
	likeLight
	likeColour
	likeHue
)

func (s space) like(i int) int {
	switch s {
	case spLab, spOklab:
		return [3]int{likeLight}[i]
	case spLCH, spOklch:
		return [3]int{likeLight, likeColour, likeHue}[i]
	case spHSL:
		return [3]int{likeHue, likeColour, likeLight}[i]
	case spHWB:
		return [3]int{likeHue}[i]
	}
	return likeRed + i
}

// to is s in another space. A component that's none is still, where the
// other space has one like it; and a grey's hue is.
func (s spaced) to(sp space) spaced {
	o := spaced{sp: sp, a: s.a, old: s.old, none: s.none & alphaNone}
	for i := range 3 {
		if s.none&(1<<i) != 0 {
			s.v[i] = 0
		}
	}
	if sp == s.sp {
		o.v, o.none = s.v, s.none
		return o
	}
	rgb := func() [3]float64 {
		switch s.sp {
		case spRGB:
			return s.v
		case spHSL:
			r, g, b := hslRGB(s.v[0], s.v[1], s.v[2])
			return [3]float64{r, g, b}
		case spHWB:
			return hwbRGB(s.v)
		case spLinear:
			return [3]float64{quickEncode(s.v[0]), quickEncode(s.v[1]), quickEncode(s.v[2])}
		}
		v := fromD50[spRGB].mul(s.d50())
		for i := range v {
			v[i] = spRGB.encode(v[i])
		}
		return v
	}
	grey := false
	switch sp {
	case spRGB:
		o.v = rgb()
	case spHSL:
		c := rgb()
		o.v[0], o.v[1], o.v[2] = rgbHSL(c[0], c[1], c[2])
		grey = math.Abs(o.v[1]) < 1e-5
	case spHWB:
		c := rgb()
		h, sat, _ := rgbHSL(c[0], c[1], c[2])
		o.v = [3]float64{h, min(c[0], c[1], c[2]), 1 - max(c[0], c[1], c[2])}
		grey = math.Abs(sat) < 1e-5
	case spXYZ50:
		o.v = s.d50()
	case spLab, spLCH:
		if s.sp == spLab || s.sp == spLCH {
			o.v = polar(s.v)
			if sp == spLab {
				o.v = rect(s.v)
			}
		} else {
			var f [3]float64
			for i, x := range s.d50() {
				if x /= labWhite[i]; x > labE {
					f[i] = math.Cbrt(x)
				} else {
					f[i] = (labK*x + 16) / 116
				}
			}
			o.v = [3]float64{116*f[1] - 16, 500 * (f[0] - f[1]), 200 * (f[1] - f[2])}
			if sp == spLCH {
				o.v = polar(o.v)
			}
		}
		grey = sp == spLCH && o.v[1] < 0.02
	case spOklab, spOklch:
		if s.sp == spOklab || s.sp == spOklch {
			o.v = polar(s.v)
			if sp == spOklab {
				o.v = rect(s.v)
			}
		} else {
			l := lmsOf.mul(d50to65.mul(s.d50()))
			for i := range l {
				l[i] = math.Cbrt(l[i])
			}
			o.v = labOf.mul(l)
			if sp == spOklch {
				o.v = polar(o.v)
			}
		}
		grey = sp == spOklch && o.v[1] < 0.0001
	default:
		o.v = fromD50[sp.linear()].mul(s.d50())
		if sp != spXYZ65 {
			for i := range o.v {
				o.v[i] = sp.encode(o.v[i])
			}
		}
	}
	if grey {
		o.none |= 1 << sp.hue()
	}
	switch {
	case s.none&7 == 7:
		o.none |= 7
		return o
	case s.none&6 == 6 && (s.sp == spHSL && sp == spHWB || s.sp == spHWB && sp == spHSL):
		o.none |= 6
	}
	for i := range 3 {
		if k := s.sp.like(i); s.none&(1<<i) != 0 && k != likeNothing {
			for j := range 3 {
				if sp.like(j) == k {
					o.none |= 1 << j
				}
			}
		}
	}
	return o
}

// lerpSpaced is t of the way from a to b, in space sp (premultiplied),
// hues going the way how says (shorter, longer, increasing, decreasing).
func lerpSpaced(a, b spaced, t float64, sp space, how string) spaced {
	a, b = a.to(sp), b.to(sp)
	for i := range 3 {
		// (none is what the other has)
		switch an, bn := a.none&(1<<i) != 0, b.none&(1<<i) != 0; {
		case an && !bn:
			a.v[i] = b.v[i]
		case bn && !an:
			b.v[i] = a.v[i]
		}
	}
	switch {
	case a.none&alphaNone != 0 && b.none&alphaNone != 0:
		a.a, b.a = 1, 1
	case a.none&alphaNone != 0:
		a.a = b.a
	case b.none&alphaNone != 0:
		b.a = a.a
	}
	o := spaced{sp: sp, none: a.none & b.none, a: a.a + (b.a-a.a)*t}
	hue := sp.hue()
	for i := range 3 {
		if i == hue {
			o.v[i] = degrees(lerpHue(a.v[i], b.v[i], t, how))
			continue
		}
		if o.a != 0 {
			o.v[i] = (a.v[i]*a.a*(1-t) + b.v[i]*b.a*t) / o.a
		}
		if sp >= spLab && sp <= spOklch {
			o.v[i] = sp.limit(i, o.v[i], false) // (t may be past the ends)
		}
	}
	return o
}

func lerpHue(a, b, t float64, how string) float64 {
	a, b = degrees(a), degrees(b)
	switch d := b - a; how {
	case "longer":
		if d > 0 && d < 180 {
			a += 360
		} else if d > -180 && d <= 0 {
			b += 360
		}
	case "increasing":
		if d < 0 {
			b += 360
		}
	case "decreasing":
		if d > 0 {
			a += 360
		}
	default:
		if d > 180 {
			a += 360
		} else if d < -180 {
			b += 360
		}
	}
	return a + (b-a)*t
}

func hwbRGB(v [3]float64) [3]float64 {
	w, k := v[1], v[2]
	if w+k >= 1 {
		g := w / (w + k)
		return [3]float64{g, g, g}
	}
	r, g, b := hslRGB(v[0], 1, 0.5)
	f := func(x float64) float64 { return x*(1-w-k) + w }
	return [3]float64{f(r), f(g), f(b)}
}

func hslRGB(h, s, l float64) (float64, float64, float64) {
	h = degrees(h)
	f := func(n float64) float64 {
		k := math.Mod(n+h/30, 12)
		a := s * math.Min(l, 1-l)
		return l - a*math.Max(-1, math.Min(math.Min(k-3, 9-k), 1))
	}
	return f(0), f(8), f(4)
}

func rgbHSL(r, g, b float64) (h, s, l float64) {
	mx, mn := max(r, g, b), min(r, g, b)
	l = (mx + mn) / 2
	d := mx - mn
	if d == 0 {
		return 0, 0, l
	}
	if l != 0 && l != 1 {
		s = (mx - l) / min(l, 1-l)
	}
	switch mx {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	if h *= 60; s < 0 {
		// (out of sRGB: the other way round)
		h, s = h+180, -s
	}
	return degrees(h), s, l
}
