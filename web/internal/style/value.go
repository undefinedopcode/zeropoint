package style

import (
	"math"
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// LengthKind is what a Length is.
type LengthKind uint8

const (
	// Fixed is Px plus Pct percent of what it's resolved against (calc()
	// keeps both; most lengths have one).
	Fixed LengthKind = iota
	Auto
	// None is max-width: none and the like.
	None
	MinContent
	MaxContent
	FitContent
	Stretch // stretch, -webkit-fill-available: fills its containing block
	// Normal is gaps' and line-height's normal.
	Normal
)

// Length is a computed length: in CSS pixels, with any percentage kept
// for layout to resolve.
type Length struct {
	Kind LengthKind
	Px   float32
	Pct  float32
	// pct marks a percentage that happens to be zero (0% is not 0px
	// for flex-basis in an indefinite container).
	pct bool
	// expr is a min(), max() or clamp() that mixes percentages and
	// lengths, which can't be folded until the percentage's base is known.
	expr *expr
}

// Px is a length in pixels.
func Px(v float32) Length { return Length{Px: v} }

// Pct is a percentage.
func Pct(v float32) Length { return Length{Pct: v, pct: true} }

// IsAuto says whether l is auto.
func (l Length) IsAuto() bool { return l.Kind == Auto }

// HasPct says whether l depends on what it's a percentage of.
// Linear says whether l is a percentage plus a length (not a min(),
// max() or clamp() of them): Pct% + Px.
func (l Length) Linear() bool { return l.expr == nil }

func (l Length) HasPct() bool { return l.Kind == Fixed && (l.Pct != 0 || l.pct || l.expr != nil) }

// Resolve is l in pixels, base being what percentages are of; auto and
// the other keywords resolve to 0.
func (l Length) Resolve(base float32) float32 {
	if l.Kind != Fixed {
		return 0
	}
	if l.expr != nil {
		v, _ := l.expr.eval(base)
		return float32(v.px)
	}
	return l.Px + l.Pct*base/100
}

// String writes l as CSS, for tests and debugging.
func (l Length) String() string {
	if l.expr != nil && l.expr.op == 'z' {
		return l.expr.step
	}
	switch l.Kind {
	case Auto:
		return "auto"
	case None:
		return "none"
	case MinContent:
		return "min-content"
	case MaxContent:
		return "max-content"
	case FitContent:
		return "fit-content"
	case Stretch:
		if l.pct {
			return "-webkit-fill-available"
		}
		return "stretch"
	case Normal:
		return "normal"
	}
	if l.expr != nil {
		if l.expr.op == 'z' {
			return l.expr.step
		}
		return "calc(" + l.expr.String() + ")"
	}
	switch {
	case l.Pct == 0 && !(l.pct && l.Px == 0):
		return fmtF(l.Px) + "px"
	case l.Px == 0:
		return fmtF(l.Pct) + "%"
	}
	op := " + "
	px := l.Px
	if px < 0 {
		op, px = " - ", -px
	}
	return "calc(" + fmtF(l.Pct) + "%" + op + fmtF(px) + "px)"
}

func fmtF(f float32) string {
	return css.Token{Kind: css.Number, Num: math.Round(float64(f)*1000) / 1000}.String()
}

// ----------------------------------------------------------- context --

// units is what relative units are relative to while computing an
// element's values.
type units struct {
	em, rem float64 // font sizes
	vw, vh  float64 // a hundredth of the viewport
	ch, ex  float64 // the width of "0" and the height of "x"
	lh      float64 // line height in px
	rlh     float64
	// lhNormal and rlhNormal: they're of line-height: normal, the font's
	// own (fu's; lh and rlh are estimates).
	lhNormal, rlhNormal bool
	// fu, if set, measures the element's font, or the root's (else ch and
	// ex say, and estimates do).
	fu func(root bool) FontUnits
	// cq are a hundredth of the width and height container units are of
	// (nil: the viewport's).
	cq   func() (w, h float64)
	zoom float64 // the effective zoom absolute lengths are multiplied by (0: 1)
}

// z is n zoomed.
func (u *units) z(n float64) float64 {
	if u.zoom > 0 {
		return n * u.zoom
	}
	return n
}

// font is n of a unit that's of a font.
func (u *units) font(n float64, unit string) float64 {
	of, root := strings.CutPrefix(unit, "r")
	switch {
	case unit == "lh" && (u.fu == nil || !u.lhNormal):
		return n * u.lh
	case unit == "rlh" && (u.fu == nil || !u.rlhNormal):
		return n * u.rlh
	}
	f := FontUnits{Ch: float32(u.ch), Ex: float32(u.ex), Cap: float32(u.em * 0.7), Ic: float32(u.em)}
	if u.fu != nil {
		f = u.fu(root)
	} else if root {
		k := float32(u.rem / max(u.em, 1))
		f.Ch, f.Ex, f.Cap, f.Ic = f.Ch*k, f.Ex*k, f.Cap*k, f.Ic*k
	}
	switch of {
	case "ex":
		return n * float64(f.Ex)
	case "ch":
		return n * float64(f.Ch)
	case "cap":
		return n * float64(f.Cap)
	case "ic":
		return n * float64(f.Ic)
	}
	return n * float64(f.Normal)
}

func (u *units) abs(n float64, unit string) (float64, bool) {
	switch unit {
	case "px":
		return u.z(n), true
	case "em":
		return n * u.em, true
	case "rem":
		return n * u.rem, true
	case "ex", "rex", "ch", "rch", "cap", "rcap", "ic", "ric", "lh", "rlh":
		return u.font(n, unit), true
	case "vw", "svw", "lvw", "dvw", "vi", "svi", "lvi", "dvi":
		return n * u.vw, true
	case "vh", "svh", "lvh", "dvh", "vb", "svb", "lvb", "dvb":
		return n * u.vh, true
	case "vmin", "svmin", "lvmin", "dvmin":
		return n * min(u.vw, u.vh), true
	case "vmax", "svmax", "lvmax", "dvmax":
		return n * max(u.vw, u.vh), true
	case "cqw", "cqi", "cqh", "cqb", "cqmin", "cqmax":
		w, h := u.vw, u.vh
		if u.cq != nil {
			w, h = u.cq()
		}
		switch unit {
		case "cqw", "cqi":
			return n * w, true
		case "cqh", "cqb":
			return n * h, true
		case "cqmin":
			return n * min(w, h), true
		}
		return n * max(w, h), true
	case "pt":
		return u.z(n * 4 / 3), true
	case "pc":
		return u.z(n * 16), true
	case "in":
		return u.z(n * 96), true
	case "cm":
		return u.z(n * 96 / 2.54), true
	case "mm":
		return u.z(n * 96 / 25.4), true
	case "q":
		return u.z(n * 96 / 101.6), true
	}
	return 0, false
}

// ------------------------------------------------------------- lengths --

// lengthOpts says what a property's lengths may be.
type lengthOpts uint16

const (
	allowPct lengthOpts = 1 << iota
	allowAuto
	allowNone
	allowContent // min-content, max-content, fit-content
	allowNeg
	allowNormal
	// unitless allows a plain number as pixels (quirks, SVG attributes).
	unitless
	// allowAnchor and allowAnchorSize allow anchor() (insets) and
	// anchor-size() (insets, sizes, margins) in the length.
	allowAnchor
	allowAnchorSize
)

// parseLength reads a length from a value's tokens.
func (u *units) parseLength(ts []css.Token, o lengthOpts) (Length, bool) {
	ts = css.TrimWS(ts)
	if len(ts) != 1 && !(len(ts) > 1 && ts[0].Kind == css.Function) {
		return Length{}, false
	}
	t := ts[0]
	var l Length
	switch t.Kind {
	case css.Ident:
		switch kw := strings.ToLower(t.Value); {
		case kw == "auto" && o&allowAuto != 0:
			return Length{Kind: Auto}, true
		case kw == "none" && o&allowNone != 0:
			return Length{Kind: None}, true
		case kw == "normal" && o&allowNormal != 0:
			return Length{Kind: Normal}, true
		case o&allowContent != 0:
			switch kw {
			case "min-content", "-webkit-min-content":
				return Length{Kind: MinContent}, true
			case "max-content", "-webkit-max-content":
				return Length{Kind: MaxContent}, true
			case "fit-content", "-webkit-fit-content":
				return Length{Kind: FitContent}, true
			case "stretch", "-webkit-fill-available":
				return Length{Kind: Stretch, pct: kw != "stretch"}, true // (pct: by its old name)
			}
		}
		return Length{}, false
	case css.Number:
		if t.Num != 0 && o&unitless == 0 {
			return Length{}, false
		}
		l = Px(float32(t.Num))
	case css.Dimension:
		v, ok := u.abs(t.Num, t.Unit)
		if !ok {
			return Length{}, false
		}
		l = Px(float32(v))
	case css.Percentage:
		if o&allowPct == 0 {
			return Length{}, false
		}
		l = Pct(float32(t.Num))
	case css.Function:
		if strings.EqualFold(t.Value, "calc-size") {
			if o&allowContent == 0 {
				return Length{}, false
			}
			return u.calcSize(ts, o)
		}
		e, ok := u.parseMathIn(ts, o&(allowAnchor|allowAnchorSize))
		if !ok {
			return Length{}, false
		}
		v, ok := e.fold()
		switch {
		case ok && v.kind == kLength:
			l = Length{Px: float32(v.px), Pct: float32(v.pct), pct: v.pct != 0}
		case ok && v.kind == kNumber && v.n == 0:
			l = Length{}
		case !ok && e.kind() == kLength && (e.hasPct() || e.hasAnchor()):
			l = Length{expr: e}
		default:
			return Length{}, false
		}
		if l.Pct != 0 && o&allowPct == 0 {
			return Length{}, false
		}
		// calc() clamps to the property's range instead of rejecting.
		if o&allowNeg == 0 && l.expr == nil && l.Pct == 0 && l.Px < 0 {
			l.Px = 0
		}
		return l, true
	default:
		return Length{}, false
	}
	if o&allowNeg == 0 && (l.Px < 0 || l.Pct < 0) {
		return Length{}, false
	}
	return l, true
}

// parseNumber reads a number (or a calc() of numbers).
func (u *units) parseNumber(ts []css.Token) (float64, bool) {
	ts = css.TrimWS(ts)
	if len(ts) == 1 && ts[0].Kind == css.Number {
		return ts[0].Num, true
	}
	if len(ts) > 0 && ts[0].Kind == css.Function {
		e, ok := u.parseMath(ts)
		if !ok {
			return 0, false
		}
		v, ok := e.fold()
		if ok && v.kind == kNumber {
			return v.n, true
		}
	}
	return 0, false
}

// parseAngle reads an angle, in degrees.
func parseAngle(t css.Token) (float64, bool) {
	switch {
	case t.Kind == css.Number && t.Num == 0:
		return 0, true
	case t.Kind != css.Dimension:
		return 0, false
	}
	switch t.Unit {
	case "deg":
		return t.Num, true
	case "rad":
		return t.Num * 180 / math.Pi, true
	case "grad":
		return t.Num * 0.9, true
	case "turn":
		return t.Num * 360, true
	}
	return 0, false
}

// parseTime reads a time, in seconds.
func parseTime(t css.Token) (float64, bool) {
	switch {
	case t.Kind == css.Number && t.Num == 0:
		return 0, true
	case t.Kind == css.Dimension && t.Unit == "s":
		return t.Num, true
	case t.Kind == css.Dimension && t.Unit == "ms":
		return t.Num / 1000, true
	}
	return 0, false
}

// ---------------------------------------------------------------- calc --

type valKind uint8

const (
	kNumber valKind = iota
	kLength         // px and pct
	kAngle          // degrees
	kTime
	kBad
)

// val is a folded math value.
type val struct {
	kind    valKind
	n       float64 // numbers, angles, times
	px, pct float64 // lengths
}

// expr is a parsed math function.
type expr struct {
	op   byte // 'v' a value, '+', '*', '/', 'm' min, 'M' max, 'c' clamp, 'n' negate, 's' a stepped function, 'z' calc-size() (step its text, args its calculation), 'S' the size in that
	v    val
	args []*expr
	// step is a stepped function's name and, for round(), its strategy
	// ("round nearest", "mod", "rem"): with a percentage it waits for the
	// percentage's base.
	step string
	// anc is an anchor function's ('a'): args has its fallback, if any.
	anc *AnchorRef
}

// hasPct says whether e has a percentage in it.
// hasSize says whether e is of calc-size()'s size.
func (e *expr) hasSize() bool {
	return e.op == 'S' || slices.ContainsFunc(e.args, (*expr).hasSize)
}

func (e *expr) hasPct() bool {
	if e.op == 'v' {
		return e.v.pct != 0
	}
	if e.op == 'a' {
		return false
	}
	for _, a := range e.args {
		if a.hasPct() {
			return true
		}
	}
	return false
}

func (e *expr) kind() valKind {
	switch e.op {
	case 'v':
		return e.v.kind
	case '*':
		a, b := e.args[0].kind(), e.args[1].kind()
		if a == kNumber {
			return b
		}
		if b == kNumber {
			return a
		}
		return kBad
	case '/':
		a, b := e.args[0].kind(), e.args[1].kind()
		if b == kNumber {
			return a
		}
		if a == b {
			return kNumber // (how many times one goes into the other)
		}
		return kBad
	case 'n':
		return e.args[0].kind()
	case 'a', 'S':
		return kLength
	}
	k := e.args[0].kind()
	for _, a := range e.args[1:] {
		if a.kind() != k {
			return kBad
		}
	}
	return k
}

// fold evaluates e if it doesn't depend on a percentage's base (or is a
// plain sum, which keeps px and pct apart).
func (e *expr) fold() (val, bool) {
	switch e.op {
	case 'v':
		return e.v, true
	case 'a', 'S':
		return val{}, false // (resolved in layout)
	case 'n':
		v, ok := e.args[0].fold()
		return scale(v, -1), ok
	case '+':
		a, ok1 := e.args[0].fold()
		b, ok2 := e.args[1].fold()
		if !ok1 || !ok2 || a.kind != b.kind {
			return val{}, false
		}
		return val{kind: a.kind, n: a.n + b.n, px: a.px + b.px, pct: a.pct + b.pct}, true
	case '*':
		a, ok1 := e.args[0].fold()
		b, ok2 := e.args[1].fold()
		if !ok1 || !ok2 {
			return val{}, false
		}
		switch {
		case a.kind == kNumber:
			return scale(b, a.n), true
		case b.kind == kNumber:
			return scale(a, b.n), true
		}
		return val{}, false
	case '/':
		a, ok1 := e.args[0].fold()
		b, ok2 := e.args[1].fold()
		if ok1 && ok2 && b.kind != kNumber && a.kind == b.kind && a.pct == 0 && b.pct == 0 && b.num() != 0 {
			return val{kind: kNumber, n: a.num() / b.num()}, true
		}
		if !ok1 || !ok2 || b.kind != kNumber || b.n == 0 {
			return val{}, false
		}
		return scale(a, 1/b.n), true
	}
	// min, max, clamp, stepped: foldable unless percentages are involved.
	vs := make([]val, len(e.args))
	for i, a := range e.args {
		v, ok := a.fold()
		if !ok || v.pct != 0 {
			return val{}, false
		}
		vs[i] = v
	}
	return e.pick(vs)
}

func scale(v val, f float64) val {
	return val{kind: v.kind, n: v.n * f, px: v.px * f, pct: v.pct * f}
}

func (v val) num() float64 {
	if v.kind == kLength {
		return v.px
	}
	return v.n
}

// pick is min(), max(), clamp() or a stepped function of vs.
func (e *expr) pick(vs []val) (val, bool) {
	if e.op == 's' {
		return stepped(e.step, vs[0], vs[1])
	}
	return pick(e.op, vs), true
}

// stepped is round(), mod() or rem() of a by step b (lengths in px).
func stepped(how string, a, b val) (val, bool) {
	x, step := a.num(), b.num()
	if step == 0 {
		return val{}, false
	}
	var r float64
	switch how {
	case "mod":
		r = x - step*math.Floor(x/step)
	case "rem":
		r = math.Mod(x, step)
	case "round up":
		r = math.Ceil(x/step) * step
	case "round down":
		r = math.Floor(x/step) * step
	case "round to-zero":
		r = math.Trunc(x/step) * step
	default:
		r = math.Round(x/step) * step
	}
	v := a
	if v.kind == kLength {
		v.px = r
	} else {
		v.n = r
	}
	return v, true
}

func pick(op byte, vs []val) val {
	switch op {
	case 'm', 'M':
		best := vs[0]
		for _, v := range vs[1:] {
			if op == 'm' && v.num() < best.num() || op == 'M' && v.num() > best.num() {
				best = v
			}
		}
		return best
	case 'c':
		lo, mid, hi := vs[0], vs[1], vs[2]
		if mid.num() > hi.num() {
			mid = hi
		}
		if mid.num() < lo.num() {
			mid = lo
		}
		return mid
	}
	return vs[0]
}

// eval evaluates e with percentages of base.
func (e *expr) eval(base float32) (val, bool) {
	if e.op == 'a' {
		if len(e.args) == 0 {
			return val{}, false
		}
		return e.args[0].eval(base) // (not anchored: its fallback)
	}
	if e.op == 'S' {
		return val{}, false
	}
	if e.op == 'v' {
		v := e.v
		if v.kind == kLength {
			v.px += v.pct * float64(base) / 100
			v.pct = 0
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
	switch e.op {
	case 'n':
		return scale(vs[0], -1), true
	case '+':
		return val{kind: vs[0].kind, n: vs[0].n + vs[1].n, px: vs[0].px + vs[1].px}, true
	case '*':
		if vs[0].kind == kNumber {
			return scale(vs[1], vs[0].n), true
		}
		return scale(vs[0], vs[1].n), true
	case '/':
		if vs[1].kind != kNumber && vs[0].kind == vs[1].kind && vs[1].num() != 0 {
			return val{kind: kNumber, n: vs[0].num() / vs[1].num()}, true
		}
		if vs[1].n == 0 {
			return val{}, false
		}
		return scale(vs[0], 1/vs[1].n), true
	}
	return e.pick(vs)
}

func (e *expr) String() string {
	switch e.op {
	case 'v':
		switch e.v.kind {
		case kLength:
			return Length{Px: float32(e.v.px), Pct: float32(e.v.pct)}.String()
		}
		return fmtF(float32(e.v.n))
	case 'n':
		return "-" + e.args[0].String()
	case '+', '*', '/':
		return e.args[0].String() + " " + string(e.op) + " " + e.args[1].String()
	case 'a':
		return e.anc.String(e.args)
	case 'S':
		return "size"
	}
	name := map[byte]string{'m': "min", 'M': "max", 'c': "clamp"}[e.op]
	if e.op == 's' {
		name = e.step
		if s, ok := strings.CutPrefix(name, "round "); ok {
			name = "round"
			if s != "nearest" {
				return "round(" + s + ", " + e.args[0].String() + ", " + e.args[1].String() + ")"
			}
		}
	}
	var parts []string
	for _, a := range e.args {
		parts = append(parts, a.String())
	}
	return name + "(" + strings.Join(parts, ", ") + ")"
}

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
	num, den := []*expr{e}, []*expr(nil)
	for {
		save := p.i
		p.skip()
		if p.i >= len(p.ts) || !(p.ts[p.i].Is('*') || p.ts[p.i].Is('/')) {
			p.i = save
			break
		}
		over := p.ts[p.i].Is('/')
		p.i++
		p.skip()
		r, ok := p.term()
		if !ok {
			return nil, false
		}
		// (plain numbers as they come; what has units waits for what
		// cancels it: 1px * 45deg / 1deg)
		last := &num[len(num)-1]
		switch {
		case over && (r.kind() == kNumber || len(den) == 0 && (*last).kind() == r.kind()):
			*last = &expr{op: '/', args: []*expr{*last, r}}
		case over:
			den = append(den, r)
		case r.kind() == kNumber || (*last).kind() == kNumber:
			*last = &expr{op: '*', args: []*expr{*last, r}}
		default:
			num = append(num, r)
		}
	}
	for _, d := range den {
		k := slices.IndexFunc(num, func(n *expr) bool { return n.kind() == d.kind() })
		if k < 0 {
			return nil, false
		}
		num[k] = &expr{op: '/', args: []*expr{num[k], d}}
	}
	e = num[0]
	for _, r := range num[1:] {
		e = &expr{op: '*', args: []*expr{e, r}}
	}
	if e.kind() == kBad {
		return nil, false
	}
	return e, true
}

func (p *mathParser) term() (*expr, bool) {
	p.skip()
	if p.i >= len(p.ts) {
		return nil, false
	}
	t := p.ts[p.i]
	switch t.Kind {
	case css.Number:
		p.i++
		return &expr{op: 'v', v: val{kind: kNumber, n: t.Num}}, true
	case css.Percentage:
		p.i++
		return &expr{op: 'v', v: val{kind: kLength, pct: t.Num}}, true
	case css.Dimension:
		p.i++
		if v, ok := p.u.abs(t.Num, t.Unit); ok {
			return &expr{op: 'v', v: val{kind: kLength, px: v}}, true
		}
		if a, ok := parseAngle(t); ok {
			return &expr{op: 'v', v: val{kind: kAngle, n: a}}, true
		}
		if s, ok := parseTime(t); ok {
			return &expr{op: 'v', v: val{kind: kTime, n: s}}, true
		}
		return nil, false
	case css.Ident:
		p.i++
		switch strings.ToLower(t.Value) {
		case "size":
			return p.size, p.size != nil
		case "pi":
			return &expr{op: 'v', v: val{kind: kNumber, n: math.Pi}}, true
		case "e":
			return &expr{op: 'v', v: val{kind: kNumber, n: math.E}}, true
		case "infinity":
			return &expr{op: 'v', v: val{kind: kNumber, n: 1e9}}, true
		case "-infinity":
			return &expr{op: 'v', v: val{kind: kNumber, n: -1e9}}, true
		}
		return nil, false
	case css.LParen:
		inner, next := css.Block(p.ts, p.i)
		p.i = next
		return p.sum(inner)
	case css.Function:
		inner, next := css.Block(p.ts, p.i)
		p.i = next
		return p.function(t.Value, inner)
	}
	return nil, false
}

func (p *mathParser) function(name string, inner []css.Token) (*expr, bool) {
	name = strings.ToLower(name)
	if name == "anchor" || name == "anchor-size" {
		return p.anchorFn(name, inner)
	}
	args := css.SplitTop(inner, css.Comma)
	var es []*expr
	if name != "round" || len(args) == 0 || !isRounding(args[0]) {
		for _, a := range args {
			e, ok := p.sum(a)
			if !ok {
				return nil, false
			}
			es = append(es, e)
		}
	}
	switch name {
	case "calc", "-webkit-calc", "-moz-calc":
		if len(es) != 1 {
			return nil, false
		}
		return es[0], true
	case "min", "max":
		if len(es) == 0 {
			return nil, false
		}
		op := byte('m')
		if name == "max" {
			op = 'M'
		}
		e := &expr{op: op, args: es}
		return e, e.kind() != kBad
	case "clamp":
		if len(es) != 3 {
			return nil, false
		}
		e := &expr{op: 'c', args: es}
		return e, e.kind() != kBad
	case "abs", "sign":
		if len(es) != 1 {
			return nil, false
		}
		v, ok := es[0].fold()
		if !ok {
			return nil, false
		}
		if name == "abs" {
			if v.num() < 0 {
				v = scale(v, -1)
			}
			return &expr{op: 'v', v: v}, true
		}
		s := 0.0
		if n := v.num(); n > 0 {
			s = 1
		} else if n < 0 {
			s = -1
		}
		return &expr{op: 'v', v: val{kind: kNumber, n: s}}, true
	case "round", "mod", "rem":
		strategy := "nearest"
		if name == "round" && len(args) > 0 && isRounding(args[0]) {
			strategy = strings.ToLower(css.TrimWS(args[0])[0].Value)
			for _, a := range args[1:] {
				e, ok := p.sum(a)
				if !ok {
					return nil, false
				}
				es = append(es, e)
			}
		}
		if len(es) == 1 && name == "round" {
			es = append(es, &expr{op: 'v', v: val{kind: es[0].kind(), n: 1, px: 1}})
		}
		if len(es) != 2 {
			return nil, false
		}
		how := name
		if name == "round" {
			how = "round " + strategy
		}
		e := &expr{op: 's', args: es, step: how}
		if e.kind() == kBad {
			return nil, false
		}
		if v, ok := e.fold(); ok {
			return &expr{op: 'v', v: v}, true
		}
		if !e.hasPct() && !e.hasSize() {
			return nil, false // a step of 0
		}
		// round(nearest, 100% + .2px, 1px): once the percentage's base
		// is known (Google's widths).
		return e, true
	case "sqrt", "exp", "sin", "cos", "tan", "pow", "log", "hypot", "asin", "acos", "atan", "atan2":
		var vs []val
		for _, e := range es {
			v, ok := e.fold()
			if !ok {
				return nil, false
			}
			vs = append(vs, v)
		}
		return mathFunc(name, vs)
	}
	return nil, false
}

func isRounding(ts []css.Token) bool {
	ts = css.TrimWS(ts)
	if len(ts) != 1 || ts[0].Kind != css.Ident {
		return false
	}
	switch strings.ToLower(ts[0].Value) {
	case "nearest", "up", "down", "to-zero":
		return true
	}
	return false
}

func mathFunc(name string, vs []val) (*expr, bool) {
	num := func(f float64) (*expr, bool) {
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, false
		}
		return &expr{op: 'v', v: val{kind: kNumber, n: f}}, true
	}
	deg := func(f float64) (*expr, bool) {
		return &expr{op: 'v', v: val{kind: kAngle, n: f * 180 / math.Pi}}, true
	}
	rad := func(v val) float64 {
		if v.kind == kAngle {
			return v.n * math.Pi / 180
		}
		return v.n
	}
	one := len(vs) == 1
	switch name {
	case "sqrt":
		if one && vs[0].kind == kNumber {
			return num(math.Sqrt(vs[0].n))
		}
	case "exp":
		if one && vs[0].kind == kNumber {
			return num(math.Exp(vs[0].n))
		}
	case "pow":
		if len(vs) == 2 && vs[0].kind == kNumber && vs[1].kind == kNumber {
			return num(math.Pow(vs[0].n, vs[1].n))
		}
	case "log":
		if one && vs[0].kind == kNumber {
			return num(math.Log(vs[0].n))
		}
		if len(vs) == 2 && vs[0].kind == kNumber && vs[1].kind == kNumber {
			return num(math.Log(vs[0].n) / math.Log(vs[1].n))
		}
	case "sin", "cos", "tan":
		if one && (vs[0].kind == kNumber || vs[0].kind == kAngle) {
			f := map[string]func(float64) float64{"sin": math.Sin, "cos": math.Cos, "tan": math.Tan}[name]
			return num(f(rad(vs[0])))
		}
	case "asin", "acos", "atan":
		if one && vs[0].kind == kNumber {
			f := map[string]func(float64) float64{"asin": math.Asin, "acos": math.Acos, "atan": math.Atan}[name]
			return deg(f(vs[0].n))
		}
	case "atan2":
		if len(vs) == 2 && vs[0].kind == vs[1].kind {
			return deg(math.Atan2(vs[0].num(), vs[1].num()))
		}
	case "hypot":
		if len(vs) > 0 {
			s := 0.0
			for _, v := range vs {
				if v.kind != vs[0].kind || v.pct != 0 {
					return nil, false
				}
				s += v.num() * v.num()
			}
			r := vs[0]
			if r.kind == kLength {
				r.px = math.Sqrt(s)
			} else {
				r.n = math.Sqrt(s)
			}
			return &expr{op: 'v', v: r}, true
		}
	}
	return nil, false
}
