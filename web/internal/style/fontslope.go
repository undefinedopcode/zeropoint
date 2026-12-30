package style

import (
	"math"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// quarters is a font's weight, width or slope as Chrome keeps it: in
// quarters, the rest dropped.
func quarters(v float64) float32 { return float32(math.Trunc(v*4) / 4) }

// mixed is mix summed as Chrome does fonts' (the last digit tells, once
// it's cut to quarters).
func mixed(a, b float32, t float64) float64 {
	if t == adding {
		return float64(a) + float64(b)
	}
	return float64(a)*(1-t) + float64(b)*t
}

// slope reads a font-style: its word, and oblique's angle if it has one.
func (c *computer) slope(v []css.Token) (word string, angle float32, ok bool) {
	v = css.TrimWS(v)
	if len(v) == 0 || v[0].Kind != css.Ident {
		return "", 0, false
	}
	word, rest := strings.ToLower(v[0].Value), css.TrimWS(v[1:])
	switch {
	case word != "normal" && word != "italic" && word != "oblique":
		return "", 0, false
	case len(rest) == 0:
		return word, 0, true
	case word != "oblique" || rest[0].Kind == css.Number:
		return "", 0, false
	}
	a, ok := c.angle(rest)
	if ok && rest[0].Kind == css.Function {
		a = min(max(a, -90), 90)
	}
	if !ok || a < -90 || a > 90 {
		return "", 0, false
	}
	if a == 0 {
		return "normal", 0, true
	}
	return word, quarters(a), true
}

// Oblique is the slope of an oblique or italic font that gives no angle.
const Oblique = 14

// Slope is how f slants, in degrees.
func (f *Font) Slope() float32 {
	switch {
	case f.Style == "" || f.Style == "normal":
		return 0
	case f.Angle != 0:
		return f.Angle
	}
	return Oblique
}

// StyleText is f's font-style.
func (f *Font) StyleText() string {
	if f.Angle != 0 {
		return f.Style + " " + fmtF(f.Angle) + "deg"
	}
	return f.Style
}

func init() {
	blenders["font-style"] = blender{func(s *Style) any { return s.Font.StyleText() }, func(dst, a, b *Style, t float64) bool {
		if a.Font.Style == "italic" || b.Font.Style == "italic" {
			return false
		}
		if a.Font.Style == b.Font.Style && a.Font.Angle == b.Font.Angle {
			dst.Font.Style, dst.Font.Angle = a.Font.Style, a.Font.Angle // (as it was said)
			return true
		}
		v := quarters(min(max(mixed(a.Font.Slope(), b.Font.Slope(), t), -90), 90))
		dst.Font.Style, dst.Font.Angle = "oblique", v
		if v == 0 {
			dst.Font.Style = "normal"
		}
		return true
	}}
}

// FontSrcText is an @font-face's src as Chrome writes it (false: nothing
// in it is one). The page's side of fonts sets it.
var FontSrcText func([]css.Token) (string, bool)

// UnicodeRangeText is a unicode-range's, likewise.
var UnicodeRangeText func([]css.Token) (string, bool)

func init() {
	canonical["src"] = func(v []css.Token) (string, bool) { return FontSrcText(v) }
	canonical["unicode-range"] = func(v []css.Token) (string, bool) { return UnicodeRangeText(v) }
}

var stretchWords = map[string]float32{"ultra-condensed": 50, "extra-condensed": 62.5, "condensed": 75,
	"semi-condensed": 87.5, "normal": 100, "semi-expanded": 112.5, "expanded": 125, "extra-expanded": 150,
	"ultra-expanded": 200}

// FaceRange reads an @font-face's font-weight, font-style or font-stretch:
// the range it's for, and whether that's auto.
func FaceRange(name string, v []css.Token) (r [2]float32, auto, ok bool) {
	v = css.TrimWS(v)
	k := kw(v)
	one := func(a float32) ([2]float32, bool, bool) { return [2]float32{a, a}, k == "auto", true }
	var vals []float32
	c := &computer{}
	ws := words(v)
	switch name {
	case "font-weight":
		switch k {
		case "auto", "normal":
			return one(400)
		case "bold":
			return one(700)
		}
		for _, w := range ws {
			n, ok := c.u.parseNumber(w)
			if ok && w[0].Kind == css.Function {
				n = min(max(n, 1), 1000)
			}
			if !ok || n < 1 || n > 1000 {
				return r, false, false
			}
			vals = append(vals, float32(n))
		}
	case "font-stretch":
		if k == "auto" {
			return one(100)
		}
		if p, ok := stretchWords[k]; ok {
			return one(p)
		}
		for _, w := range ws {
			p, ok := FacePercent(w)
			if !ok {
				return r, false, false
			}
			vals = append(vals, p)
		}
	default:
		if k == "auto" {
			return one(0)
		}
		if len(ws) < 3 {
			_, _, ok = c.slope(v)
			f := Font{}
			f.Style, f.Angle, _ = c.slope(v)
			r, _, _ := one(f.Slope())
			return r, false, ok
		}
		if kw(ws[0]) != "oblique" {
			return r, false, false
		}
		for _, w := range ws[1:] {
			a, ok := c.angle(w)
			if ok && w[0].Kind == css.Function {
				a = min(max(a, -90), 90)
			}
			if !ok || a < -90 || a > 90 {
				return r, false, false
			}
			vals = append(vals, float32(a))
		}
	}
	if len(vals) < 1 || len(vals) > 2 {
		return r, false, false
	}
	a, b := vals[0], vals[len(vals)-1]
	return [2]float32{min(a, b), max(a, b)}, false, true
}

// FacePercent reads a percentage that isn't negative, as an @font-face's
// size-adjust is.
func FacePercent(v []css.Token) (float32, bool) {
	v = css.TrimWS(v)
	if len(v) == 1 && v[0].Kind == css.Percentage && v[0].Num >= 0 {
		return float32(v[0].Num), true
	}
	if len(v) > 0 && v[0].Kind == css.Function {
		c := &computer{}
		if l, ok := c.u.parseLength(v, allowPct); ok && l.HasPct() {
			return max(0, l.Resolve(100)), true
		}
	}
	return 0, false
}
