package style

import (
	"math"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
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
	// sized marks a length written as a calc-size(), which blends with a
	// keyword's size.
	sized bool
	// Default marks a margin elements have by default that quirks mode
	// leaves out in places (the UA sheet's __qem).
	Default bool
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
		return float32(used(v.px, farthest))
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
		return l.expr.calcText()
	}
	switch {
	case !l.hasPct():
		if l.Px >= 1e6 || l.Px <= -1e6 {
			return strconv.FormatFloat(float64(l.Px), 'g', 6, 32) + "px"
		}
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
	if f < 1e-5 && f > -1e-5 {
		f = 0 // (what stands for nothing, but isn't)
	}
	v, _ := strconv.ParseFloat(strconv.FormatFloat(float64(f), 'g', 6, 32), 64) // (six digits, as Chrome has it)
	return css.Token{Kind: css.Number, Num: v}.String()
}

// ----------------------------------------------------------- context --

// units is what relative units are relative to while computing an
// element's values.
type units struct {
	em, rem float64 // font sizes
	vw, vh  float64 // a hundredth of the viewport
	scale   float64 // the screen's pixels to a CSS px (0: 1)
	// seesView, if set, is told when they're asked for.
	seesView func()
	upright  bool    // the lines are vertical: vi is of its height, vb of its width
	ch, ex   float64 // the width of "0" and the height of "x"
	lh       float64 // line height in px
	rlh      float64
	// lhNormal and rlhNormal: they're of line-height: normal, the font's
	// own (fu's; lh and rlh are estimates).
	lhNormal, rlhNormal bool
	// fu, if set, measures the element's font, or the root's (else ch and
	// ex say, and estimates do).
	fu func(root bool) FontUnits
	// cq are a hundredth of the width and height container units are of
	// (nil: the viewport's).
	cq func() (w, h float64)
	// pctOwn: percentages aren't of a length (a colour's, say).
	pctOwn bool
	// pctTurn: they're of a turn (conic gradients' stops).
	pctTurn bool
	// el is the element random() is for; random says one was read.
	el     *dom.Node
	elKey  string // which call of a custom function it's in
	random bool
	zoom   float64 // the effective zoom absolute lengths are multiplied by (0: 1)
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

// view is a hundredth of the viewport's width and height.
func (u *units) view() (w, h float64) {
	if u.seesView != nil {
		u.seesView()
	}
	return u.vw, u.vh
}

func (u *units) abs(n float64, unit string) (float64, bool) {
	if u.upright {
		switch unit {
		case "vi", "svi", "lvi", "dvi":
			_, h := u.view()
			return n * h, true
		case "vb", "svb", "lvb", "dvb":
			w, _ := u.view()
			return n * w, true
		}
	}
	switch unit {
	case "px":
		return u.z(n), true
	case "em", "__qem":
		return n * u.em, true
	case "rem":
		return n * u.rem, true
	case "ex", "rex", "ch", "rch", "cap", "rcap", "ic", "ric", "lh", "rlh":
		return u.font(n, unit), true
	case "vw", "svw", "lvw", "dvw", "vi", "svi", "lvi", "dvi":
		w, _ := u.view()
		return n * w, true
	case "vh", "svh", "lvh", "dvh", "vb", "svb", "lvb", "dvb":
		_, h := u.view()
		return n * h, true
	case "vmin", "svmin", "lvmin", "dvmin":
		return n * min(u.view()), true
	case "vmax", "svmax", "lvmax", "dvmax":
		return n * max(u.view()), true
	case "cqw", "cqi", "cqh", "cqb", "cqmin", "cqmax":
		w, h := 0.0, 0.0
		if u.cq != nil {
			w, h = u.cq()
		} else {
			w, h = u.view()
		}
		if u.upright && (unit == "cqi" || unit == "cqb") {
			w, h = h, w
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
	allowBasis   // content, in a calc-size()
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
		l = Px(float32(used(v, farthest)))
		l.Default = t.Unit == "__qem"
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
			l = Length{Px: float32(used(v.px, farthest)), Pct: float32(used(v.pct, farthest)), pct: v.per}
		case ok && v.kind == kNumber && v.n == 0 && o&unitless != 0:
			l = Length{}
		case !ok && e.kind() == kLength && (e.hasPct() || e.hasAnchor()):
			l = Length{expr: e}
		default:
			return Length{}, false
		}
		if l.hasPct() && o&allowPct == 0 {
			return Length{}, false
		}
		// calc() clamps to the property's range instead of rejecting.
		if o&allowNeg == 0 && l.expr == nil {
			if !l.hasPct() {
				l.Px = max(l.Px, 0)
			} else if l.Px == 0 {
				l.Pct = max(l.Pct, 0)
			}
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
			return used(v.n, math.MaxInt32), true
		}
	}
	return 0, false
}

// numberFrom reads a number of at least least: a calculated one below it
// is it, one written so is wrong.
func (u *units) numberFrom(ts []css.Token, least float64) (float64, bool) {
	n, ok := u.parseNumber(ts)
	if ok && n < least {
		return least, css.TrimWS(ts)[0].Kind == css.Function
	}
	return n, ok
}

// integerFrom is numberFrom of an integer.
func (u *units) integerFrom(ts []css.Token, least int) (int, bool) {
	n, ok := u.parseInteger(ts)
	if ok && n < least {
		return least, css.TrimWS(ts)[0].Kind == css.Function
	}
	return n, ok
}

// parseInteger reads an integer: one written as such, or a calculation,
// rounded.
func (u *units) parseInteger(ts []css.Token) (int, bool) {
	ts = css.TrimWS(ts)
	n, ok := u.parseNumber(ts)
	if !ok || len(ts) == 1 && !ts[0].Int {
		return 0, false
	}
	return int(max(math.MinInt32, min(math.MaxInt32, math.Floor(n+0.5)))), true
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
