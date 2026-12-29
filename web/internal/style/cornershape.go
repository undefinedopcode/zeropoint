package style

import (
	"math"
	"strconv"
	"strings"
	"sync"
)

// corner-shape: a corner's curve is a superellipse's, 2^k its exponent: 1
// is round's, 0 a straight cut's, less curves in, and infinitely much is
// square (or a notch, less than 0).

var cornerProps = [4]string{"corner-top-left-shape", "corner-top-right-shape", "corner-bottom-right-shape", "corner-bottom-left-shape"}

var cornerSlots = sync.OnceValue(func() (at [4]int) {
	for i, p := range cornerProps {
		at[i] = saidSlot[p]
	}
	return at
})

// CornerShapes are the curves of s's corners, the top left's first; ok
// false if they're all round.
func (s *Style) CornerShapes() (k [4]float64, ok bool) {
	k = [4]float64{1, 1, 1, 1}
	for i, at := range cornerSlots() {
		if v := s.Said[at]; v != 0 {
			if k[i] = CornerCurve(saidText(v)); math.Abs(k[i]) >= 16 { // (as good as)
				k[i] = math.Copysign(math.Inf(1), k[i])
			}
			ok = ok || k[i] != 1
		}
	}
	return k, ok
}

// TurnCorners gives s the corner shapes orig has by from: s's corner i is
// orig's (i+from)%4.
func (s *Style) TurnCorners(orig *Style, from int) {
	at := cornerSlots()
	for i := range at {
		s.Said[at[i]] = orig.Said[at[(i+from)%4]]
	}
}

// SquareCorners makes s's corners' shapes unsaid.
func (s *Style) SquareCorners() {
	for _, i := range cornerSlots() {
		s.Said[i] = 0
	}
}

// CornerCurve is a corner-shape's superellipse parameter.
func CornerCurve(v string) float64 {
	switch v {
	case "", "round":
		return 1
	case "scoop":
		return -1
	case "bevel":
		return 0
	case "squircle":
		return 2
	case "square":
		return math.Inf(1)
	case "notch":
		return math.Inf(-1)
	}
	a, _ := strings.CutPrefix(strings.ToLower(v), "superellipse(")
	switch a = strings.TrimSuffix(a, ")"); a {
	case "infinity":
		return math.Inf(1)
	case "-infinity":
		return math.Inf(-1)
	}
	k, err := strconv.ParseFloat(a, 64)
	if err != nil {
		return 1
	}
	return k
}

// CornerHalf is how far along (0 to 1) the curve k is where it's as far
// from both its sides.
func CornerHalf(k float64) float64 {
	h := math.Pow(0.5, math.Pow(2, -math.Abs(k)))
	if k < 0 {
		return 1 - h
	}
	return h
}

// cornerSides are the corner shapes of a side.
var cornerSides = map[string][2]string{
	"corner-top-shape":          {"corner-top-left-shape", "corner-top-right-shape"},
	"corner-right-shape":        {"corner-top-right-shape", "corner-bottom-right-shape"},
	"corner-bottom-shape":       {"corner-bottom-left-shape", "corner-bottom-right-shape"},
	"corner-left-shape":         {"corner-top-left-shape", "corner-bottom-left-shape"},
	"corner-block-start-shape":  {"corner-start-start-shape", "corner-start-end-shape"},
	"corner-block-end-shape":    {"corner-end-start-shape", "corner-end-end-shape"},
	"corner-inline-start-shape": {"corner-start-start-shape", "corner-end-start-shape"},
	"corner-inline-end-shape":   {"corner-start-end-shape", "corner-end-end-shape"},
}

// logicalCorner is which corner's shape corner-(block side)-(inline
// side)-shape is of (any other name is itself).
func logicalCorner(name, dir string) string {
	in, ok := strings.CutPrefix(name, "corner-")
	if !ok {
		return name
	}
	in, _ = strings.CutSuffix(in, "-shape")
	block, inline, _ := strings.Cut(in, "-")
	is := func(s string) bool { return s == "start" || s == "end" }
	if !is(block) || !is(inline) {
		return name
	}
	v, h := logical("block-"+block, dir), logical("inline-"+inline, dir)
	if v == "left" || v == "right" {
		v, h = h, v
	}
	return "corner-" + v + "-" + h + "-shape"
}

// cornerText is the curve k as a computed value.
func cornerText(k float64) string {
	switch {
	case math.IsInf(k, 1):
		return "superellipse(infinity)"
	case math.IsInf(k, -1):
		return "superellipse(-infinity)"
	}
	return "superellipse(" + strconv.FormatFloat(math.Round(k*1e5)/1e5, 'f', -1, 64) + ")"
}

// blendCorner is a corner's shape t of the way from a to b.
func blendCorner(a, b string, t float64) string {
	h := CornerHalf(CornerCurve(a))*(1-t) + CornerHalf(CornerCurve(b))*t
	var k float64
	switch {
	case h >= 1:
		return "superellipse(infinity)"
	case h <= 0:
		return "superellipse(-infinity)"
	case h >= 0.5:
		k = math.Log2(math.Ln2 / -math.Log(h))
	default:
		k = -math.Log2(math.Ln2 / -math.Log(1-h))
	}
	return cornerText(k)
}

func init() {
	for _, p := range cornerProps {
		blenders[p] = blender{func(s *Style) any { return s.SaidValue(p) }, func(dst, a, b *Style, t float64) bool {
			if t == adding {
				return false
			}
			*dst.slot(p) = saidIntern(blendCorner(a.SaidValue(p), b.SaidValue(p), t))
			return true
		}}
	}
}
