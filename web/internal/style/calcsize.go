package style

import (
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
		b, bText = Length{Kind: Auto}, k
		switch k {
		case "min-content":
			b.Kind = MinContent
		case "max-content":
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
			if !ok || l.Kind != Fixed {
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
		size = &expr{op: 'v', v: val{kind: kLength, px: float64(b.Px), pct: float64(b.Pct)}}
	}
	p := &mathParser{u: u, size: size}
	e, ok := p.sum(calc)
	if !ok || e.kind() != kLength {
		if v, fok := e.foldOK(ok); !fok || v.kind != kNumber || v.n != 0 {
			return Length{}, false
		}
		e = &expr{op: 'v', v: val{kind: kLength}}
	}
	text := "calc-size(" + bText + ", " + sizeTerms(calc) + ")"
	if b.Kind == Fixed && b.expr == nil && b.Pct == 0 {
		// size is the length: the calculation's value.
		if v, ok := e.fold(); ok && v.pct == 0 {
			return Px(max(0, float32(v.px))), true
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

// sizeTerms is a calc-size() calculation as computed: a sum's terms with
// size last; anything else as written.
func sizeTerms(calc []css.Token) string {
	var terms []string
	var signs []bool // negative
	var sizeTerm []int
	neg := false
	start := 0
	flush := func(end int) bool {
		t := strings.TrimSpace(serial(calc[start:end]))
		if t == "" {
			return false
		}
		if strings.EqualFold(t, "size") {
			sizeTerm = append(sizeTerm, len(terms))
		}
		terms, signs = append(terms, t), append(signs, neg)
		return true
	}
	depth := 0
	for i, t := range calc {
		switch t.Kind {
		case css.Function, css.LParen:
			depth++
		case css.RParen:
			depth--
		case css.Delim:
			if depth == 0 && (t.Value == "+" || t.Value == "-") && i > 0 && calc[i-1].Kind == css.Whitespace {
				if !flush(i) {
					return serial(calc)
				}
				neg, start = t.Value == "-", i+1
			}
		}
	}
	if !flush(len(calc)) || len(terms) < 2 || len(sizeTerm) == 0 {
		return serial(calc)
	}
	var order []int
	for i := range terms {
		if !strings.EqualFold(terms[i], "size") {
			order = append(order, i)
		}
	}
	order = append(order, sizeTerm...)
	var sb strings.Builder
	for n, i := range order {
		switch {
		case n == 0 && signs[i]:
			sb.WriteString("-1 * " + terms[i])
		case n == 0:
			sb.WriteString(terms[i])
		case signs[i]:
			sb.WriteString(" - " + terms[i])
		default:
			sb.WriteString(" + " + terms[i])
		}
	}
	return sb.String()
}
