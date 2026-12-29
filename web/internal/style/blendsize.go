package style

import (
	"math"
	"strings"
)

// Lengths part of the way between two: with calculations in them, and
// (for sizes) from or to a keyword's size (CSS Values 5 §10.1).

// lengthExpr is l, a length, as an expression.
func (l Length) lengthExpr() *expr {
	if l.expr != nil {
		if l.expr.op == 'z' {
			return l.expr.args[0]
		}
		return l.expr
	}
	return &expr{op: 'v', v: val{kind: kLength, px: float64(l.Px), pct: float64(l.Pct), per: l.hasPct()}}
}

// weighted is a×ca + b×cb.
func weighted(a, b *expr, ca, cb float64) *expr {
	x := func(e *expr, c float64) *expr {
		if e.op == 'v' {
			return &expr{op: 'v', v: scale(e.v, c)}
		}
		return &expr{op: '*', args: []*expr{{op: 'v', v: val{kind: kNumber, n: c}}, e}}
	}
	return &expr{op: '+', args: []*expr{x(a, ca), x(b, cb)}}
}

// weights are how much of each end there is at t.
func weights(t float64) (float64, float64) {
	if math.IsInf(t, 1) { // (adding)
		return 1, 1
	}
	return 1 - t, t
}

// blendLengths is blendLength for lengths with calculations.
func blendLengths(a, b Length, t float64) Length {
	ca, cb := weights(t)
	e := weighted(a.lengthExpr(), b.lengthExpr(), ca, cb)
	if v, ok := e.fold(); ok {
		return Length{Px: float32(used(v.px, farthest)), Pct: float32(v.pct), pct: v.per || a.hasPct() || b.hasPct()}
	}
	return Length{expr: e}
}

// basis is what l, a size, is calculated from (a keyword, any, or "" for a
// length), and its calculation.
func (l Length) basis() (string, *expr, bool) {
	switch {
	case l.Kind == Fixed:
		return "", l.lengthExpr(), true
	case l.IsCalcSize():
		s := l.expr.step // (one of another's: its calculation has that's in it)
		for strings.HasPrefix(s, "calc-size(") {
			s = s[len("calc-size("):]
		}
		s, _, _ = strings.Cut(s, ",")
		return s, l.expr.args[0], true
	case l.Kind == None || l.Kind == Normal:
		return "", nil, false
	}
	return l.String(), &expr{op: 'S'}, true
}

// calcSized says whether l was written as a calc-size().
func (l Length) calcSized() bool { return l.sized || l.expr != nil && l.expr.op == 'z' }

// blendSize is blendLength for a size: keywords says whether it may be of a
// keyword that isn't in a calc-size() (interpolate-size: allow-keywords).
func blendSize(a, b Length, t float64, keywords bool) (Length, bool) {
	if a.Kind == Fixed && b.Kind == Fixed {
		return blendLength(a, b, t)
	}
	if a == b && !math.IsInf(t, 1) {
		return a, true
	}
	// (a percentage's calc-size() isn't of a keyword's size)
	if a.Kind == Fixed && a.calcSized() && a.HasPct() || b.Kind == Fixed && b.calcSized() && b.HasPct() {
		return b, false
	}
	x, ex, ok1 := a.basis()
	y, ey, ok2 := b.basis()
	if !ok1 || !ok2 || !keywords && !a.calcSized() && !b.calcSized() {
		return b, false
	}
	base, from := x, a
	switch {
	case x == y:
		if !a.IsCalcSize() && !b.IsCalcSize() {
			return b, false
		}
	case y == "" || y == "any" && x != "":
	case x == "" || x == "any":
		base, from = y, b
	default:
		return b, false
	}
	ca, cb := weights(t)
	e := weighted(ex, ey, ca, cb)
	return Length{Kind: from.Kind, pct: from.pct, expr: &expr{op: 'z', step: "calc-size(" + base + ", " + e.String() + ")", args: []*expr{e}}}, true
}
