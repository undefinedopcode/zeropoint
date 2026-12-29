package style

import (
	"math"
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// The math functions (CSS Values 4 §10): parsed into expressions, whose
// numbers behave as IEEE has them (infinities, NaN, signed zeros) until
// they're a property's value.

type valKind uint8

const (
	kNumber valKind = iota
	kLength         // px and pct
	kAngle          // degrees
	kTime
	kPercent // a percentage where it isn't of a length (units.pctOwn)
	kMixed   // a product of some of them, on its way to one
	kBad
)

// dims are what powers of units something's in: of length, angle, time
// and percent.
type dims [4]int8

func (k valKind) dims() dims {
	switch k {
	case kLength:
		return dims{1}
	case kAngle:
		return dims{0, 1}
	case kTime:
		return dims{0, 0, 1}
	case kPercent:
		return dims{0, 0, 0, 1}
	}
	return dims{}
}

func (d dims) kind() valKind {
	switch d {
	case dims{}:
		return kNumber
	case dims{1}:
		return kLength
	case dims{0, 1}:
		return kAngle
	case dims{0, 0, 1}:
		return kTime
	case dims{0, 0, 0, 1}:
		return kPercent
	}
	return kMixed
}

func (d dims) plus(o dims, sign int8) dims {
	for i := range d {
		d[i] += sign * o[i]
	}
	return d
}

// val is a folded math value.
type val struct {
	kind    valKind
	n       float64 // but lengths'
	px, pct float64 // lengths
	per     bool    // it has a percentage in it, if only 0%
}

func mkval(k valKind, n float64) val {
	if k == kLength {
		return val{kind: k, px: n}
	}
	return val{kind: k, n: n}
}

func (v val) num() float64 {
	if v.kind == kLength {
		return v.px
	}
	return v.n
}

func scale(v val, f float64) val {
	o := val{kind: v.kind, n: v.n * f, px: v.px * f, per: v.per}
	if v.pct != 0 {
		o.pct = v.pct * f
	}
	return o
}

// expr is a parsed math function.
type expr struct {
	op   byte // 'v' a value, '+', '*', '/', 'm' min, 'M' max, 'c' clamp, 'n' negate, 's' a stepped function, 'f' another function (step its name), 'z' calc-size() (step its text, args its calculation), 'S' the size in that
	v    val
	args []*expr
	// step is a function's name and, for round(), its strategy ("round
	// nearest", "mod", "rem"): with a percentage it waits for the
	// percentage's base.
	step string
	// anc is an anchor function's ('a'): args has its fallback, if any.
	anc *AnchorRef
}

// hasSize says whether e is of calc-size()'s size.
func (e *expr) hasSize() bool {
	return e.op == 'S' || slices.ContainsFunc(e.args, (*expr).hasSize)
}

// hasPct says whether e has a percentage in it.
func (e *expr) hasPct() bool {
	if e.op == 'v' {
		return e.v.per
	}
	if e.op == 'a' {
		return false
	}
	return slices.ContainsFunc(e.args, (*expr).hasPct)
}

// dims are what e is in; false if it adds or compares things in
// different units.
func (e *expr) dims() (dims, bool) {
	switch e.op {
	case 'v':
		return e.v.kind.dims(), e.v.kind != kBad
	case 'a', 'S':
		return dims{1}, true
	}
	if len(e.args) == 0 {
		return dims{}, false
	}
	d, ok := e.args[0].dims()
	if !ok {
		return d, false
	}
	switch e.op {
	case '*', '/':
		o, ok := e.args[1].dims()
		if e.op == '/' {
			return d.plus(o, -1), ok
		}
		return d.plus(o, 1), ok
	}
	args := e.args
	if e.step == "random" {
		// (the fraction, then what it's between)
		if args = args[1:]; len(args) == 0 {
			return d, false
		}
		if d, ok = args[0].dims(); !ok {
			return d, false
		}
	}
	for _, a := range args[1:] {
		if o, ok := a.dims(); !ok || o != d {
			return d, false
		}
	}
	if e.op == 'f' {
		switch e.step {
		case "abs", "hypot", "random":
			return d, true
		case "sign":
			return dims{}, d[3] == 0 // (a percentage of who knows what may be negative)
		case "progress":
			return dims{}, true
		case "sin", "cos", "tan":
			return dims{}, d == dims{} || d == dims{0, 1}
		case "asin", "acos", "atan":
			return dims{0, 1}, d == dims{}
		case "atan2":
			return dims{0, 1}, true
		}
		return dims{}, d == dims{} // (sqrt, exp, pow, log)
	}
	return d, true
}

func (e *expr) kind() valKind {
	d, ok := e.dims()
	if !ok {
		return kBad
	}
	return d.kind()
}

// fold evaluates e if it doesn't depend on a percentage's base (or is a
// plain sum, which keeps px and pct apart).
func (e *expr) fold() (val, bool) {
	switch e.op {
	case 'v':
		return e.v, true
	case 'a', 'S', 'z':
		return val{}, false // (resolved in layout)
	}
	vs := make([]val, len(e.args))
	pct := false
	for i, a := range e.args {
		v, ok := a.fold()
		if !ok {
			return val{}, false
		}
		vs[i] = v
		pct = pct || v.per
	}
	if pct {
		switch {
		case e.op == 'n':
			return scale(vs[0], -1), true
		case e.op == '+':
			return val{kind: kLength, px: vs[0].px + vs[1].px, pct: vs[0].pct + vs[1].pct, per: true}, true
		case e.op == '*' && vs[0].kind == kNumber:
			return scale(vs[1], vs[0].n), true
		case e.op == '*' && vs[1].kind == kNumber:
			return scale(vs[0], vs[1].n), true
		case e.op == '/' && vs[1].kind == kNumber:
			return scale(vs[0], 1/vs[1].n), true
		}
		return val{}, false
	}
	return e.apply(vs), true
}

// eval evaluates e with percentages of base.
func (e *expr) eval(base float32) (val, bool) {
	switch e.op {
	case 'a':
		if len(e.args) == 0 {
			return val{}, false
		}
		return e.args[0].eval(base) // (not anchored: its fallback)
	case 'S':
		return val{}, false
	case 'v':
		v := e.v
		if v.kind == kLength {
			if v.pct != 0 {
				v.px += v.pct * float64(base) / 100
			}
			v.pct, v.per = 0, false
		}
		return v, true
	}
	vs := make([]val, len(e.args))
	for i, a := range e.args {
		v, ok := a.eval(base)
		if !ok {
			return val{}, false
		}
		vs[i] = v
	}
	return e.apply(vs), true
}

// apply is e's operation on vs (no percentages in them).
func (e *expr) apply(vs []val) val {
	k := e.kind()
	switch e.op {
	case 'n':
		return scale(vs[0], -1)
	case '+':
		return mkval(k, vs[0].num()+vs[1].num())
	case '*':
		return mkval(k, vs[0].num()*vs[1].num())
	case '/':
		return mkval(k, vs[0].num()/vs[1].num())
	}
	name := e.step
	switch e.op {
	case 'm':
		name = "min"
	case 'M':
		name = "max"
	case 'c':
		name = "clamp"
	}
	xs := make([]float64, len(vs))
	for i, v := range vs {
		xs[i] = v.num()
	}
	if vs[0].kind == kAngle && (name == "sin" || name == "cos" || name == "tan") {
		xs[0] *= math.Pi / 180
	}
	return mkval(k, workOut(name, xs))
}

// workOut is a math function of numbers all in the same unit (angles to
// sin() and so on in radians; asin()'s and so on's answers in degrees).
func workOut(name string, x []float64) float64 {
	const deg = 180 / math.Pi
	if slices.ContainsFunc(x, math.IsNaN) {
		return math.NaN()
	}
	switch name {
	case "min", "max":
		r := x[0]
		for _, v := range x[1:] {
			if name == "min" {
				r = math.Min(r, v)
			} else {
				r = math.Max(r, v)
			}
		}
		return r
	case "clamp":
		return math.Max(x[0], math.Min(x[1], x[2]))
	case "abs":
		return math.Abs(x[0])
	case "random":
		return workRandom(x)
	case "sign":
		if x[0] == 0 {
			return x[0]
		}
		return math.Copysign(1, x[0])
	case "sin":
		return math.Sin(x[0])
	case "cos":
		return math.Cos(x[0])
	case "tan":
		// (at the poles, as exactly as the angle's said)
		if t := math.Mod(x[0]*deg, 360); t == 90 || t == -270 {
			return math.Inf(1)
		} else if t == 270 || t == -90 {
			return math.Inf(-1)
		}
		return math.Tan(x[0])
	case "asin":
		return math.Asin(x[0]) * deg
	case "acos":
		return math.Acos(x[0]) * deg
	case "atan":
		return math.Atan(x[0]) * deg
	case "atan2":
		return math.Atan2(x[0], x[1]) * deg
	case "sqrt":
		return math.Sqrt(x[0])
	case "exp":
		return math.Exp(x[0])
	case "pow":
		if math.Abs(x[0]) == 1 && math.IsInf(x[1], 0) {
			return math.NaN()
		}
		return math.Pow(x[0], x[1])
	case "log":
		if len(x) == 2 {
			if x[1] == 1 {
				return math.NaN()
			}
			if x[1] == 10 {
				return math.Log10(x[0])
			}
			return math.Log(x[0]) / math.Log(x[1])
		}
		return math.Log(x[0])
	case "hypot":
		r := math.Abs(x[0])
		for _, v := range x[1:] {
			r = math.Hypot(r, v)
		}
		return r
	case "progress":
		if x[1] == x[2] {
			return 0
		}
		return max(0, min(1, (x[0]-x[1])/(x[2]-x[1])))
	case "mod", "rem":
		a, b := x[0], x[1]
		switch {
		case b == 0 || math.IsInf(a, 0):
			return math.NaN()
		case math.IsInf(b, 0):
			if name == "mod" && a != 0 && math.Signbit(a) != math.Signbit(b) {
				return math.NaN()
			}
			return a
		case name == "rem":
			return math.Mod(a, b)
		}
		r := math.Mod(a, b)
		if r != 0 && (r < 0) != (b < 0) {
			r += b
		}
		if r == 0 {
			r = math.Copysign(0, b)
		}
		return r
	}
	how, _ := strings.CutPrefix(name, "round ")
	step := 1.0
	if len(x) > 1 {
		step = math.Abs(x[1])
	}
	return multipleOf(how, x[0], step)
}

// multipleOf is round() of a to a multiple of step.
func multipleOf(how string, a, step float64) float64 {
	switch {
	case step == 0 || math.IsInf(a, 0) && math.IsInf(step, 0):
		return math.NaN()
	case math.IsInf(a, 0):
		return a
	case math.IsInf(step, 0):
		switch {
		case how == "up" && a > 0:
			return math.Inf(1)
		case how == "down" && a < 0:
			return math.Inf(-1)
		}
		return math.Copysign(0, a)
	}
	lo, hi := math.Floor(a/step)*step, math.Ceil(a/step)*step
	r := hi
	switch how {
	case "up":
	case "down":
		r = lo
	case "to-zero":
		if a > 0 {
			r = lo
		}
	default:
		if a-lo < hi-a {
			r = lo
		}
	}
	if r == 0 {
		return math.Copysign(0, a)
	}
	return r
}

// farthest is as far as a length goes.
const farthest = 1 << 25

// used is a worked out number as a property can have it: at most most
// either way, and 0 if it isn't one.
func used(f, most float64) float64 {
	if math.IsNaN(f) {
		return 0
	}
	return max(-most, min(most, f))
}

// turn is an angle worked out: 0 if it isn't one.
func turn(f float64) float64 {
	if math.IsInf(f, 0) {
		return 0
	}
	return used(f, math.MaxFloat64)
}

// calcText is e as its computed value has it.
func (e *expr) calcText() string {
	n := e.node()
	if n.op == 'f' {
		return n.text()
	}
	return "calc(" + n.inner() + ")"
}

// node is e to be written.
func (e *expr) node() *mnode {
	switch e.op {
	case 'v':
		units := [...]string{kNumber: "", kLength: "px", kAngle: "deg", kTime: "s", kPercent: "%", kMixed: "", kBad: ""}
		if !e.v.per {
			return &mnode{op: 'n', n: e.v.num(), unit: units[e.v.kind]}
		}
		p := &mnode{op: 'n', n: e.v.pct, unit: "%"}
		if e.v.px == 0 {
			return p
		}
		return plus(p, &mnode{op: 'n', n: e.v.px, unit: "px"})
	case 'a':
		return &mnode{op: 'x', name: e.anc.String(e.args)}
	case 'S':
		return &mnode{op: 'x', name: "size"}
	case 'n':
		return times(&mnode{op: 'n', n: -1}, e.args[0].node())
	case '+':
		return plus(e.args[0].node(), e.args[1].node())
	case '*':
		return times(e.args[0].node(), e.args[1].node())
	case '/':
		return over(e.args[0].node(), e.args[1].node())
	}
	o := &mnode{op: 'f', name: map[byte]string{'m': "min", 'M': "max", 'c': "clamp", 's': e.step, 'f': e.step}[e.op]}
	if how, ok := strings.CutPrefix(o.name, "round "); ok {
		o.name = "round"
		if how != "nearest" {
			o.args = append(o.args, &mnode{op: 'x', name: how})
		}
	}
	for i, a := range e.args {
		m := a.node()
		if i == 0 && e.step == "random" {
			m = &mnode{op: 'x', name: "fixed " + Num(e.args[0].fraction())}
		}
		o.args = append(o.args, m)
	}
	return o
}

// fraction is a random()'s, from its first argument.
func (e *expr) fraction() float64 {
	v, _ := e.fold()
	return min(max(v.n, 0), math.Nextafter(1, 0))
}

func (e *expr) String() string { return e.node().inner() }

// parseMath parses a math function (calc(), min(), max(), clamp() and
// the stepped functions) into an expression.
func (u *units) parseMath(ts []css.Token) (*expr, bool) { return u.parseMathIn(ts, 0) }

// parseMathIn is parseMath, with the anchor functions anchors allows.
func (u *units) parseMathIn(ts []css.Token, anchors lengthOpts) (*expr, bool) {
	p := &mathParser{u: u, ts: css.TrimWS(ts), anchors: anchors}
	e, ok := p.term()
	p.skip()
	if !ok || p.i != len(p.ts) {
		return nil, false
	}
	return e, true
}

type mathParser struct {
	u     *units
	ts    []css.Token
	i     int
	depth int
	// anchors are the anchor functions allowed (allowAnchor…).
	anchors lengthOpts
	// size is what size stands for, in calc-size().
	size *expr
}

func (p *mathParser) skip() {
	for p.i < len(p.ts) && p.ts[p.i].Kind == css.Whitespace {
		p.i++
	}
}

// sum parses a sum of products.
func (p *mathParser) sum(ts []css.Token) (*expr, bool) {
	sub := &mathParser{u: p.u, ts: css.TrimWS(ts), depth: p.depth + 1, anchors: p.anchors, size: p.size}
	if sub.depth > 32 {
		return nil, false
	}
	e, ok := sub.product()
	if !ok {
		return nil, false
	}
	for {
		sub.skip()
		if sub.i >= len(sub.ts) {
			return e, true
		}
		t := sub.ts[sub.i]
		// + and - need whitespace around them (CSS Values 4 §10.8).
		if !(t.Is('+') || t.Is('-')) || sub.i == 0 || sub.ts[sub.i-1].Kind != css.Whitespace {
			return nil, false
		}
		sub.i++
		if sub.i >= len(sub.ts) || sub.ts[sub.i].Kind != css.Whitespace {
			return nil, false
		}
		r, ok := sub.product()
		if !ok {
			return nil, false
		}
		if t.Is('-') {
			r = &expr{op: 'n', args: []*expr{r}}
		}
		e = &expr{op: '+', args: []*expr{e, r}}
		if e.kind() == kBad {
			return nil, false
		}
	}
}

func (p *mathParser) product() (*expr, bool) {
	e, ok := p.term()
	if !ok {
		return nil, false
	}
	for {
		save := p.i
		p.skip()
		if p.i >= len(p.ts) || !(p.ts[p.i].Is('*') || p.ts[p.i].Is('/')) {
			p.i = save
			return e, e.kind() != kBad
		}
		op := p.ts[p.i].Value[0]
		p.i++
		p.skip()
		r, ok := p.term()
		if !ok {
			return nil, false
		}
		e = &expr{op: op, args: []*expr{e, r}}
	}
}

// constants are the numbers with names.
var constants = map[string]float64{"pi": math.Pi, "e": math.E, "infinity": math.Inf(1), "-infinity": math.Inf(-1), "nan": math.NaN()}

func (p *mathParser) term() (*expr, bool) {
	p.skip()
	if p.i >= len(p.ts) {
		return nil, false
	}
	of := func(k valKind, n float64) (*expr, bool) {
		return &expr{op: 'v', v: mkval(k, n)}, true
	}
	t := p.ts[p.i]
	switch t.Kind {
	case css.Number:
		p.i++
		return of(kNumber, t.Num)
	case css.Percentage:
		p.i++
		if p.u.pctTurn {
			return of(kAngle, t.Num*3.6)
		}
		if p.u.pctOwn {
			return of(kPercent, t.Num)
		}
		return &expr{op: 'v', v: val{kind: kLength, pct: t.Num, per: true}}, true
	case css.Dimension:
		p.i++
		if v, ok := p.u.abs(t.Num, t.Unit); ok {
			return of(kLength, v)
		}
		if a, ok := parseAngle(t); ok {
			return of(kAngle, a)
		}
		if s, ok := parseTime(t); ok {
			return of(kTime, s)
		}
		return nil, false
	case css.Ident:
		p.i++
		k := strings.ToLower(t.Value)
		if k == "size" {
			return p.size, p.size != nil
		}
		if n, ok := constants[k]; ok {
			return of(kNumber, n)
		}
		return nil, false
	case css.LParen:
		inner, next := css.Block(p.ts, p.i)
		p.i = next
		return p.sum(inner)
	case css.Function:
		inner, next := css.Block(p.ts, p.i)
		p.i = next
		return p.function(t.Value, inner, t.Unit)
	}
	return nil, false
}

// mathArgs are how many arguments the math functions take (0: any).
var mathArgs = map[string][2]int{
	"calc": {1, 1}, "min": {1, 0}, "max": {1, 0}, "clamp": {3, 3}, "hypot": {1, 0}, "abs": {1, 1}, "sign": {1, 1},
	"round": {1, 2}, "mod": {2, 2}, "rem": {2, 2}, "sqrt": {1, 1}, "exp": {1, 1}, "pow": {2, 2}, "log": {1, 2},
	"sin": {1, 1}, "cos": {1, 1}, "tan": {1, 1}, "asin": {1, 1}, "acos": {1, 1}, "atan": {1, 1}, "atan2": {2, 2},
	"progress": {3, 3}, "random": {2, 4},
}

// isMath says whether fn is a math function.
func isMath(fn string) bool { return mathArgs[strings.ToLower(fn)] != [2]int{} }

func (p *mathParser) function(name string, inner []css.Token, where string) (*expr, bool) {
	name = strings.ToLower(name)
	switch name {
	case "anchor", "anchor-size":
		return p.anchorFn(name, inner)
	case "-webkit-calc", "-moz-calc":
		name = "calc"
	case "random":
		return p.random(inner, where)
	}
	count := mathArgs[name]
	if count == [2]int{} {
		return nil, false
	}
	args := css.SplitTop(inner, css.Comma)
	op, step := byte('f'), name
	switch name {
	case "round":
		op, step = 's', "round nearest"
		if len(args) > 0 && isRounding(args[0]) {
			step = "round " + strings.ToLower(css.TrimWS(args[0])[0].Value)
			args = args[1:]
		}
	case "mod", "rem":
		op = 's'
	case "clamp":
		// clamp(none, x, max) and so on.
		if len(args) == 3 {
			switch lo, hi := kw(css.TrimWS(args[0])) == "none", kw(css.TrimWS(args[2])) == "none"; {
			case lo && hi:
				name, args = "calc", args[1:2]
			case lo:
				name, args = "min", args[1:]
			case hi:
				name, args = "max", args[:2]
			}
			count = mathArgs[name]
		}
	}
	if len(args) < count[0] || count[1] > 0 && len(args) > count[1] {
		return nil, false
	}
	es := make([]*expr, len(args))
	for i, a := range args {
		e, ok := p.sum(a)
		if !ok {
			return nil, false
		}
		es[i] = e
	}
	switch name {
	case "calc":
		return es[0], true
	case "min":
		op = 'm'
	case "max":
		op = 'M'
	case "clamp":
		op = 'c'
	case "round":
		if len(es) == 1 {
			if es[0].kind() != kNumber {
				return nil, false
			}
			es = append(es, &expr{op: 'v', v: val{kind: kNumber, n: 1}})
		}
	}
	e := &expr{op: op, args: es, step: step}
	return e, e.kind() != kBad
}

func isRounding(ts []css.Token) bool {
	switch kw(css.TrimWS(ts)) {
	case "nearest", "up", "down", "to-zero":
		return true
	}
	return false
}
