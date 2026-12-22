package style

import (
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// calcSize reads calc-size(basis, calculation). Layout takes it as its
// basis (a keyword's size, as for calc-size(auto, size)), its computed
// value as written, the calculation's terms in canonical order; with a
// length for its basis, size is that length and it's a calc().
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
	case "auto", "min-content", "max-content", "fit-content", "content":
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
	// The calculation: size stands for the basis. Checked as a calc()
	// with size as 0px (any: size isn't allowed).
	sub := make([]css.Token, 0, len(calc))
	for _, t := range calc {
		if t.Kind == css.Ident && strings.EqualFold(t.Value, "size") {
			if bText == "any" {
				return Length{}, false
			}
			t = css.Token{Kind: css.Dimension, Num: 0, Unit: "px"}
		}
		sub = append(sub, t)
	}
	calcFn := append([]css.Token{{Kind: css.Function, Value: "calc"}}, sub...)
	calcFn = append(calcFn, css.Token{Kind: css.RParen})
	if _, ok := u.parseLength(calcFn, allowPct|allowNeg); !ok {
		return Length{}, false
	}
	text := "calc-size(" + bText + ", " + sizeTerms(calc) + ")"
	if b.Kind == Fixed && b.expr == nil {
		// size is the length: the calculation's value.
		calc = append([]css.Token(nil), calc...) // (the value's own are kept)
		for i, t := range calc {
			if t.Kind == css.Ident && strings.EqualFold(t.Value, "size") {
				calc[i] = css.Token{Kind: css.Dimension, Num: float64(b.Px), Unit: "px"}
				if b.Pct != 0 {
					return Length{}, false // (a percentage basis: not folded)
				}
			}
		}
		calcFn = append([]css.Token{{Kind: css.Function, Value: "calc"}}, calc...)
		calcFn = append(calcFn, css.Token{Kind: css.RParen})
		return u.parseLength(calcFn, allowPct|allowNeg)
	}
	b.expr = &expr{op: 'z', step: text}
	return b, true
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
