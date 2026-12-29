package style

import (
	"math"
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// calcSize reads calc-size(basis, calculation): a length of its basis's
// kind (for a keyword), what's calculated from the basis's size (layout's
// to know: CalcSize) being its expr. Its computed value is as written,
// the calculation's terms in canonical order; with a length for its basis,
// size is that length and it's a calc().
func (u *units) calcSize(ts []css.Token, o lengthOpts) (Length, bool) {
	args, end := css.Block(ts, 0)
	if len(css.TrimWS(ts[end:])) != 0 {
		return Length{}, false
	}
	parts := css.SplitTop(args, css.Comma)
	if len(parts) != 2 {
		return Length{}, false
	}
	basis, calc := css.TrimWS(parts[0]), css.TrimWS(parts[1])
	if len(calc) == 0 {
		return Length{}, false
	}
	var b Length
	bText := ""
	switch k := kw(basis); k {
	case "any":
		b, bText = Length{Kind: Auto}, "any"
	case "auto", "min-content", "max-content", "fit-content", "content", "stretch":
		if k == "auto" && o&allowAuto == 0 {
			return Length{}, false // (max-width's and the like: no auto)
		}
		if k == "content" && o&allowBasis == 0 {
			return Length{}, false
		}
		b, bText = Length{Kind: Auto}, k
		switch k {
		case "min-content":
			b.Kind = MinContent
		case "max-content", "content":
			b.Kind = MaxContent
		case "fit-content":
			b.Kind = FitContent
		case "stretch":
			b.Kind = Stretch
		}
	default:
		if len(basis) > 0 && basis[0].Kind == css.Function && strings.EqualFold(basis[0].Value, "calc-size") {
			l, ok := u.calcSize(basis, o)
			if !ok {
				return Length{}, false
			}
			b, bText = l, l.String()
		} else {
			l, ok := u.parseLength(basis, allowPct)
			if !ok || l.Kind != Fixed || basis[0].Kind == css.Number {
				return Length{}, false
			}
			b, bText = l, l.String()
		}
	}
	// The calculation: size stands for the basis (any: it isn't allowed).
	var size *expr
	switch {
	case bText == "any":
	case b.Kind != Fixed && b.expr != nil:
		size = b.expr.args[0] // (another calc-size(): its calculation)
	case b.Kind != Fixed:
		size = &expr{op: 'S'}
	case b.expr != nil:
		size = b.expr
	default:
		size = &expr{op: 'v', v: val{kind: kLength, px: float64(b.Px), pct: float64(b.Pct), per: b.hasPct()}}
	}
	p := &mathParser{u: u, size: size}
	if len(calc) == 1 && calc[0].Kind == css.Number {
		return Length{}, false // (0 is no length here)
	}
	e, ok := p.sum(calc)
	if !ok || e.kind() != kLength {
		if v, fok := e.foldOK(ok); !fok || v.kind != kNumber || v.n != 0 {
			return Length{}, false
		}
		e = &expr{op: 'v', v: val{kind: kLength}}
	}
	text := "calc-size(" + bText + ", " + sizeTerms(u.computed(calc)) + ")"
	if b.Kind == Fixed && b.expr == nil && b.Pct == 0 {
		// size is the length: the calculation's value.
		if v, ok := e.fold(); ok && !v.per {
			return Length{Px: max(0, float32(v.px)), sized: true}, true
		}
	}
	b.expr = &expr{op: 'z', step: text, args: []*expr{e}}
	return b, true
}

func (e *expr) foldOK(ok bool) (val, bool) {
	if !ok {
		return val{}, false
	}
	return e.fold()
}

// CalcSize is calc-size() l's calculation, size being what its basis
// came to and percentages of base; not ok if l isn't one of a keyword.
func (l Length) CalcSize(size, base float32) (float32, bool) {
	if l.Kind == Fixed || l.expr == nil || l.expr.op != 'z' {
		return 0, false
	}
	v, ok := l.expr.args[0].withSize(size).eval(max(0, base))
	return max(0, float32(v.px)), ok
}

// IsCalcSize says whether l is a calc-size() of a keyword.
func (l Length) IsCalcSize() bool { return l.Kind != Fixed && l.expr != nil && l.expr.op == 'z' }

func (e *expr) withSize(size float32) *expr {
	if e.op == 'S' {
		return &expr{op: 'v', v: val{kind: kLength, px: float64(size)}}
	}
	if len(e.args) == 0 {
		return e
	}
	c := *e
	c.args = make([]*expr, len(e.args))
	for i, a := range e.args {
		c.args[i] = a.withSize(size)
	}
	return &c
}

// computed is a calculation with its lengths in px.
func (u *units) computed(calc []css.Token) []css.Token {
	out := slices.Clone(calc)
	for i, t := range out {
		if t.Kind != css.Dimension || t.Unit == "px" {
			continue
		}
		if px, ok := u.abs(t.Num, t.Unit); ok {
			if u.zoom > 0 {
				px /= u.zoom
			}
			out[i].Num, out[i].Unit, out[i].Int = px, "px", px == math.Trunc(px)
		}
	}
	return out
}

// sizeTerms is a calc-size() calculation, simplified.
func sizeTerms(calc []css.Token) string {
	p := mparser{ts: calc}
	if e := p.sum(); e != nil && p.i == len(calc) {
		return e.inner()
	}
	return serial(calc)
}

// calcSizeText is calc-size() (ts) as said.
func calcSizeText(ts []css.Token) (string, bool) {
	inner, end := css.Block(ts, 0)
	parts := css.SplitTop(inner, css.Comma)
	if end != len(ts) || len(parts) != 2 || later(ts) {
		return "", false
	}
	basis := css.TrimWS(parts[0])
	if len(basis) == 0 {
		return "", false
	}
	b := said(basis)
	if basis[0].Kind == css.Function && strings.EqualFold(basis[0].Value, "calc-size") {
		b, _ = calcSizeText(basis)
	}
	return "calc-size(" + b + ", " + sizeTerms(css.TrimWS(parts[1])) + ")", b != ""
}

// OfSize says whether l, a calc-size(), depends on the size it's of.
func (l Length) OfSize() bool { return l.IsCalcSize() && l.expr.args[0].hasSize() }
