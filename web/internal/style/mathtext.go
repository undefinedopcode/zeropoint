package style

import (
	"math"
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// How math functions read back from a specified value: simplified as far
// as they can be without a page (CSS Values 4 §10.10-13), in the order
// Chrome writes them.

// mnode is a part of a calculation: a number with a unit ('n'), a sum
// ('+'), a product ('*') or quotient ('/') of two, a function ('f'), or
// something said as written ('x': a keyword).
type mnode struct {
	op   byte
	n    float64
	unit string
	name string
	args []*mnode
}

// mathText is a math function (its tokens) simplified; false for one
// that isn't one, or has something in it that's only known later (var(),
// env()).
func mathText(ts []css.Token) (string, bool) {
	p := mparser{ts: ts}
	e := p.function()
	if e == nil || p.i != len(ts) {
		return "", false
	}
	if e.op == 'f' {
		return e.text(), true
	}
	return "calc(" + e.inner() + ")", true
}

type mparser struct {
	ts []css.Token
	i  int
}

func (p *mparser) skip() {
	for p.i < len(p.ts) && p.ts[p.i].Kind == css.Whitespace {
		p.i++
	}
}

// function reads the function p is at.
func (p *mparser) function() *mnode {
	t := p.ts[p.i]
	inner, end := css.Block(p.ts, p.i)
	fn := strings.ToLower(t.Value)
	p.i = end
	if fn == "random" && t.Kind == css.Function {
		return p.random(inner, t.Unit)
	}
	if t.Kind != css.LParen && !isMath(fn) {
		switch fn {
		case "sibling-index", "sibling-count", "anchor", "anchor-size":
			n := normalizer{unit: "-"}
			n.tokens(append(append([]css.Token{t}, inner...), css.Token{Kind: css.RParen}))
			return &mnode{op: 'x', name: strings.TrimSpace(n.sb.String())}
		}
		return nil
	}
	if t.Kind == css.LParen {
		sub := mparser{ts: css.TrimWS(inner)}
		if a := sub.sum(); a != nil && sub.i == len(sub.ts) {
			return a
		}
		return nil
	}
	e := &mnode{op: 'f', name: fn}
	for i, part := range css.SplitTop(inner, css.Comma) {
		part = css.TrimWS(part)
		if len(part) == 1 && part[0].Kind == css.Ident {
			switch k := strings.ToLower(part[0].Value); {
			case fn == "round" && i == 0:
				if k != "nearest" {
					e.args = append(e.args, &mnode{op: 'x', name: k})
				}
				continue
			case fn == "clamp" && k == "none":
				e.args = append(e.args, nil)
				continue
			}
		}
		sub := mparser{ts: part}
		a := sub.sum()
		if a == nil || sub.i != len(part) {
			return nil
		}
		e.args = append(e.args, a)
	}
	if fn == "calc" {
		if len(e.args) != 1 {
			return nil
		}
		return e.args[0]
	}
	if fn == "clamp" {
		if len(e.args) != 3 || e.args[1] == nil {
			return nil
		}
		switch lo, v, hi := e.args[0], e.args[1], e.args[2]; {
		case lo == nil && hi == nil:
			return v
		case lo == nil:
			e.name, e.args = "min", []*mnode{v, hi}
		case hi == nil:
			e.name, e.args = "max", []*mnode{lo, v}
		}
	}
	return e.fold()
}

func (p *mparser) sum() *mnode {
	e := p.product()
	for e != nil {
		at := p.i
		p.skip()
		if p.i >= len(p.ts) {
			return e
		}
		t := p.ts[p.i]
		if !t.Is('+') && !t.Is('-') || p.i == at || p.i+1 >= len(p.ts) || p.ts[p.i+1].Kind != css.Whitespace {
			return nil
		}
		p.i++
		r := p.product()
		if r == nil {
			return nil
		}
		if t.Is('-') {
			r = times(&mnode{op: 'n', n: -1}, r)
		}
		e = plus(e, r)
	}
	return e
}

func (p *mparser) product() *mnode {
	e := p.term()
	for e != nil {
		at := p.i
		p.skip()
		if p.i >= len(p.ts) || !p.ts[p.i].Is('*') && !p.ts[p.i].Is('/') {
			p.i = at
			return e
		}
		div := p.ts[p.i].Is('/')
		p.i++
		r := p.term()
		switch {
		case r == nil:
			return nil
		case !div:
			e = times(e, r)
		default:
			e = over(e, r)
		}
	}
	return e
}

func (p *mparser) term() *mnode {
	p.skip()
	if p.i >= len(p.ts) {
		return nil
	}
	t := p.ts[p.i]
	switch t.Kind {
	case css.Number:
		p.i++
		return &mnode{op: 'n', n: t.Num}
	case css.Percentage:
		p.i++
		return &mnode{op: 'n', n: t.Num, unit: "%"}
	case css.Dimension:
		p.i++
		n, u := plainUnit(t.Num, strings.ToLower(t.Unit))
		return &mnode{op: 'n', n: n, unit: u}
	case css.Ident:
		p.i++
		k := strings.ToLower(t.Value)
		if n, ok := constants[k]; ok {
			return &mnode{op: 'n', n: n}
		}
		return &mnode{op: 'x', name: k}
	case css.Function, css.LParen:
		return p.function()
	}
	return nil
}

// plainUnit is n of unit u in the unit its kind is written in.
func plainUnit(n float64, u string) (float64, string) {
	switch u {
	case "in":
		return n * 96, "px"
	case "cm":
		return n * 96 / 2.54, "px"
	case "mm":
		return n * 96 / 25.4, "px"
	case "q":
		return n * 96 / 101.6, "px"
	case "pt":
		return n * 4 / 3, "px"
	case "pc":
		return n * 16, "px"
	case "rad":
		return n * 180 / math.Pi, "deg"
	case "grad":
		return n * 0.9, "deg"
	case "turn":
		return n * 360, "deg"
	case "ms":
		return n / 1000, "s"
	case "khz":
		return n * 1000, "hz"
	case "dpi":
		return n / 96, "dppx"
	case "dpcm":
		return n * 2.54 / 96, "dppx"
	case "x":
		return n, "dppx"
	}
	return n, u
}

// settled says whether what's of unit u is known without a page.
func settled(u string) bool {
	switch u {
	case "", "px", "deg", "s", "hz", "dppx":
		return true
	}
	return false
}

// plus is a + b: like units added up, in order: numbers, percentages,
// the other units by name, then the rest as they come.
func plus(a, b *mnode) *mnode {
	var terms []*mnode
	for _, e := range []*mnode{a, b} {
		if e.op == '+' {
			terms = append(terms, e.args...)
		} else {
			terms = append(terms, e)
		}
	}
	var out []*mnode
	for _, t := range terms {
		if t.op == 'n' {
			if i := slices.IndexFunc(out, func(o *mnode) bool { return o.op == 'n' && o.unit == t.unit }); i >= 0 {
				out[i] = &mnode{op: 'n', n: out[i].n + t.n, unit: t.unit}
				continue
			}
		}
		out = append(out, t)
	}
	if len(out) == 1 {
		return out[0]
	}
	slices.SortStableFunc(out, func(x, y *mnode) int {
		switch {
		case x.op != 'n' || y.op != 'n':
			return b2i(x.op != 'n') - b2i(y.op != 'n')
		case x.unit == "" || y.unit == "":
			return b2i(x.unit != "") - b2i(y.unit != "")
		}
		return strings.Compare(x.unit, y.unit) // (% is before letters)
	})
	return &mnode{op: '+', args: out}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// times is a × b.
func times(a, b *mnode) *mnode {
	if b.op == 'n' && b.unit == "" {
		a, b = b, a
	}
	if a.op != 'n' || a.unit != "" {
		if b.op == 'n' && (a.op == 'f' || a.op == 'x') {
			a, b = b, a
		}
		return &mnode{op: '*', args: []*mnode{a, b}}
	}
	switch {
	case b.op == 'n':
		return &mnode{op: 'n', n: a.n * b.n, unit: b.unit}
	case b.op == '+' && !slices.ContainsFunc(b.args, func(e *mnode) bool { return e.op != 'n' }):
		o := &mnode{op: '+'}
		for _, e := range b.args {
			o.args = append(o.args, times(a, e))
		}
		return o
	case b.op == '*' && b.args[0].op == 'n' && b.args[0].unit == "":
		return times(times(a, b.args[0]), b.args[1])
	case a.n == 1:
		return b
	}
	return &mnode{op: '*', args: []*mnode{a, b}}
}

// over is a / b.
func over(a, b *mnode) *mnode {
	switch {
	case b.op == 'n' && b.unit == "":
		if a.op == 'n' {
			return &mnode{op: 'n', n: a.n / b.n, unit: a.unit}
		}
		return times(&mnode{op: 'n', n: 1 / b.n}, a)
	case b.op == 'n' && a.op == 'n' && a.unit == b.unit && settled(b.unit):
		return &mnode{op: 'n', n: a.n / b.n}
	}
	return &mnode{op: '/', args: []*mnode{a, b}}
}

// fold is a function of known values worked out.
func (e *mnode) fold() *mnode {
	args := e.args
	how := ""
	if e.name == "round" && len(args) > 0 && args[0].op == 'x' {
		how, args = args[0].name, args[1:]
	}
	if len(args) == 0 {
		return nil
	}
	if len(args) == 1 {
		switch e.name {
		case "min", "max", "hypot":
			if e.name != "hypot" || args[0].op == 'n' && settled(args[0].unit) {
				return args[0]
			}
		}
	}
	var v []float64
	for _, a := range args {
		if a.op != 'n' || !settled(a.unit) || a.unit != args[0].unit {
			return e
		}
		v = append(v, a.n)
	}
	out := &mnode{op: 'n', unit: args[0].unit}
	name := e.name
	switch name {
	case "round":
		name = "round " + orDef(how, "nearest")
	case "sin", "cos", "tan":
		if out.unit == "deg" {
			v[0] *= math.Pi / 180
		}
		out.unit = ""
	case "sign", "progress":
		out.unit = ""
	case "asin", "acos", "atan", "atan2":
		out.unit = "deg"
	}
	out.n = workOut(name, v)
	return out
}

// inner is e as it's written in calc()'s brackets.
func (e *mnode) inner() string {
	switch e.op {
	case '+':
		var sb strings.Builder
		for i, a := range e.args {
			neg := a.op == 'n' && a.n < 0 && !math.IsInf(a.n, 0) || a.op == '*' && a.args[0].op == 'n' && a.args[0].unit == "" && a.args[0].n < 0
			switch {
			case i == 0:
			case neg:
				sb.WriteString(" - ")
				a = times(&mnode{op: 'n', n: -1}, a)
			default:
				sb.WriteString(" + ")
			}
			sb.WriteString(a.text())
		}
		return sb.String()
	case '*', '/':
		return e.args[0].text() + " " + string(e.op) + " " + e.args[1].text()
	}
	return e.text()
}

func (e *mnode) text() string {
	switch e.op {
	case '+', '*', '/':
		return "(" + e.inner() + ")"
	case 'x':
		return e.name
	case 'f':
		var parts []string
		for _, a := range e.args {
			parts = append(parts, a.inner())
		}
		return e.name + "(" + strings.Join(parts, ", ") + ")"
	}
	odd := ""
	switch {
	case math.IsNaN(e.n):
		odd = "NaN"
	case math.IsInf(e.n, 1):
		odd = "infinity"
	case math.IsInf(e.n, -1):
		odd = "-infinity"
	default:
		return num(e.n) + e.unit
	}
	if e.unit != "" {
		odd += " * 1" + e.unit
	}
	return odd
}

// plainMath is v with its calculations that come to a number, or an
// angle, as that number.
func plainMath(u *units, v []css.Token) []css.Token {
	var out []css.Token
	for i := 0; i < len(v); i++ {
		t := v[i]
		if t.Kind != css.Function || !isMath(t.Value) {
			out = append(out, t)
			continue
		}
		_, next := css.Block(v, i)
		e, ok := u.parseMath(v[i:next])
		if x, fok := e.foldOK(ok); fok && x.kind == kNumber {
			out = append(out, numToks(used(x.n, math.MaxFloat32), "")...)
		} else if fok && x.kind == kAngle {
			out = append(out, numToks(turn(x.n), "deg")...)
		} else if ok && hasRandom(v[i:next]) {
			if fok {
				out = append(out, css.Tokenize(Length{Px: float32(x.px), Pct: float32(x.pct), pct: x.pct != 0}.String())...)
			} else {
				out = append(out, css.Tokenize(e.String())...)
			}
		} else {
			out = append(out, v[i:next]...)
		}
		i = next - 1
	}
	return out
}
