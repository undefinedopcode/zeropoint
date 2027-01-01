package layout

import (
	"math"
	"strings"
	"unicode/utf8"

	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Formulas: MathML's elements laid out as MathML Core has them (sections
// 3.2 to 3.4), by the measures of their font's MATH table. Where Chrome
// does otherwise, it's as Chrome does.

// mathMade is what laying out a formula's part made of it, besides its
// size: what it draws, and how it slants. (It isn't changed once made.)
type mathMade struct {
	glyphs []text.Glyph // from x, y of its border box
	x, y   float32
	bar    [4]float32 // x, y, w, h (of its border box)
	italic float32    // its italic correction
}

// mathStretch is how far an operator is to stretch: down, from up above
// its baseline to down below it, or across, to be w wide.
type mathStretch struct {
	how         uint8 // 0: not
	up, down, w float32
}

const (
	stretchDown   = 1
	stretchAcross = 2
)

// isMath says whether b is laid out as a formula's part.
func isMath(b *Box) bool {
	return b.Style != nil && b.Style.Display.Math && b.Kind != Inline && b.Kind != Text && b.Replaced == nil
}

// inMath says whether b is in flow in a formula's part that lays it out.
func inMath(b *Box) bool {
	p := b.Parent
	return p != nil && isMath(p) && !mathToken[mathTag(p)]
}

// mathTag is which of MathML's elements b is laid out as.
func mathTag(b *Box) string {
	if b.Anonymous || b.Node == nil || b.Pseudo != "" {
		return "mrow"
	}
	return b.Node.Tag
}

// mathKids are the boxes in flow in b.
func mathKids(b *Box) []*Box {
	for i, c := range b.Children {
		if isAbs(c) {
			out := append([]*Box(nil), b.Children[:i]...)
			for _, c := range b.Children[i+1:] {
				if !isAbs(c) {
					out = append(out, c)
				}
			}
			return out
		}
	}
	return b.Children
}

// mathOnly are kids without what has no place in a formula, in an element
// named tag: text and elements that aren't MathML's.
func mathOnly(kids []*Box) []*Box {
	out := kids[:0]
	for _, k := range kids {
		if k.Node != nil && k.Node.Namespace == "math" && k.Kind != Text && k.Pseudo == "" {
			out = append(out, k)
		}
	}
	return out
}

// mathScripted are the elements with scripts.
func mathScripted(tag string) bool {
	switch tag {
	case "msub", "msup", "msubsup", "munder", "mover", "munderover", "mmultiscripts":
		return true
	}
	return false
}

// mathGroups says whether an element named tag only groups what's in it.
func mathGroups(tag string) bool {
	switch tag {
	case "math", "msqrt", "mroot", "mfrac", "mspace", "mtable", "mtr", "mtd", "mi", "mn", "mo", "mtext", "ms", "annotation", "annotation-xml":
		return false
	}
	return !mathScripted(tag)
}

// spaceLike says whether b counts as a space among operators.
func spaceLike(b *Box) bool {
	if !isMath(b) {
		return false
	}
	switch tag := mathTag(b); {
	case tag == "mtext" || tag == "mspace":
		return true
	case mathGroups(tag):
		for _, c := range mathKids(b) {
			if !spaceLike(c) {
				return false
			}
		}
		return true
	}
	return false
}

// coreOp is the <mo> that b is, or is with scripts or spaces round it; nil
// if it's no operator.
func (l *Layout) coreOp(b *Box) *Box {
	if o, ok := l.cores[b]; ok {
		return o
	}
	var o *Box
	if isMath(b) {
		switch tag := mathTag(b); {
		case tag == "mo":
			o = b
		case mathScripted(tag) || tag == "mfrac":
			if ks := mathKids(b); len(ks) > 0 {
				o = l.coreOp(ks[0])
			}
		case mathGroups(tag):
			o = l.coreAmong(mathKids(b))
		}
	}
	if l.cores == nil {
		l.cores = map[*Box]*Box{}
	}
	l.cores[b] = o
	return o
}

func (l *Layout) coreAmong(kids []*Box) (o *Box) {
	for _, c := range kids {
		if x := l.coreOp(c); x != nil {
			if o != nil {
				return nil
			}
			o = x
		} else if !spaceLike(c) {
			return nil
		}
	}
	return o
}

// operator is how an <mo> is spaced and drawn.
type operator struct {
	form                                        string
	l, r                                        float32
	stretchy, symmetric, large, movable, across bool
	char                                        rune // it's only this (0: not)
	min, max                                    string
}

func inRanges(rs [][2]rune, r rune) bool {
	for _, x := range rs {
		if r >= x[0] && r <= x[1] {
			return true
		}
	}
	return false
}

func opIn(s string, form string) *opGroup {
	rs := []rune(s)
	for i := range opGroups {
		g := &opGroups[i]
		if g.form != form {
			continue
		}
		if len(rs) == 1 {
			if inRanges(g.chars, rs[0]) {
				return g
			}
			continue
		}
		for _, w := range g.words {
			if w == s {
				return g
			}
		}
	}
	return nil
}

// opForm is where <mo> o stands: before, between or after what's with it.
func (l *Layout) opForm(o *Box) (form string, said bool) {
	switch f := strings.ToLower(strings.TrimSpace(o.Node.Attr("form"))); f {
	case "prefix", "infix", "postfix":
		return f, true
	}
	// (among its parent's children only, spaces too, as Chrome has it)
	if p := o.Parent; p != nil && isMath(p) {
		if kids := mathKids(p); len(kids) > 1 {
			switch o {
			case kids[0]:
				return "prefix", false
			case kids[len(kids)-1]:
				return "postfix", false
			}
		}
	}
	return "infix", false
}

// op is how <mo> o is spaced and drawn.
func (l *Layout) op(o *Box) *operator {
	if p := l.ops[o]; p != nil {
		return p
	}
	s := strings.TrimSpace(o.Node.TextContent())
	if rs := []rune(s); len(rs) == 2 && (rs[1] == 0x338 || rs[1] == 0x20d2) {
		s = string(rs[0]) // (struck through)
	}
	for c := o.Node.FirstChild; c != nil; c = c.Next {
		if c.Type == dom.ElementNode {
			s = "" // (it's no operator's text, then)
		}
	}
	form, said := l.opForm(o)
	g := opIn(s, form)
	if g == nil && !said {
		for _, f := range []string{"infix", "postfix", "prefix"} {
			if g = opIn(s, f); g != nil {
				break
			}
		}
	}
	p := &operator{form: form, l: 5, r: 5}
	if g != nil {
		p.l, p.r, p.stretchy, p.symmetric, p.large, p.movable = g.l, g.r, g.stretchy, g.symmetric, g.large, g.movable
	}
	if rs := []rune(s); len(rs) == 1 {
		p.char = rs[0]
		p.across = inRanges(opAcross, rs[0])
	}
	em := o.Style.Font.Size
	em = float32(math.Round(float64(em))) // (as Chrome has it)
	p.l, p.r = p.l*em/18, p.r*em/18
	for name, v := range map[string]*bool{"stretchy": &p.stretchy, "symmetric": &p.symmetric, "largeop": &p.large, "movablelimits": &p.movable} {
		switch strings.ToLower(strings.TrimSpace(o.Node.Attr(name))) {
		case "true":
			*v = true
		case "false":
			*v = false
		}
	}
	p.l = l.mathLength(o, "lspace", p.l, p.l)
	p.r = l.mathLength(o, "rspace", p.r, p.r)
	p.min, p.max = o.Node.Attr("minsize"), o.Node.Attr("maxsize")
	if l.ops == nil {
		l.ops = map[*Box]*operator{}
	}
	l.ops[o] = p
	return p
}

// mathLength is the length b's attribute name says, percentages of it of
// whole; or none, if there isn't one.
func (l *Layout) mathLength(b *Box, name string, whole, none float32) float32 {
	if b.Node == nil {
		return none
	}
	if !b.Node.HasAttr(name) {
		return none
	}
	v := b.Node.Attr(name)
	ts := css.TrimWS(css.Tokenize(strings.TrimSpace(v)))
	if len(ts) != 1 {
		return none
	}
	n := float32(ts[0].Num)
	switch ts[0].Kind {
	case css.Number:
		if n == 0 {
			return 0
		}
	case css.Percentage:
		return n * whole / 100
	case css.Dimension:
		z := b.Style.EffectiveZoom()
		switch strings.ToLower(ts[0].Unit) {
		case "px":
			return n * z
		case "em":
			return n * b.Style.Font.Size
		case "ex":
			return n * l.metrics(b.Style).tm.XHeight
		case "ch":
			return n * l.metrics(b.Style).tm.Zero
		case "rem":
			if len(l.roots) > 0 {
				return n * l.roots[0].Style.Font.Size
			}
		case "in":
			return n * 96 * z
		case "cm":
			return n * 96 / 2.54 * z
		case "mm":
			return n * 96 / 25.4 * z
		case "q":
			return n * 96 / 101.6 * z
		case "pt":
			return n * 96 / 72 * z
		case "pc":
			return n * 16 * z
		case "vh":
			return n * l.vh / 100
		case "vw":
			if len(l.roots) > 0 {
				return n * l.roots[0].port[0] / 100
			}
		}
	}
	return none
}

// mathFont is what b's font says of formulas.
func (l *Layout) mathFont(b *Box) *text.MathFont { return l.Text.Math(l.font(b.Style)) }

// displayed says whether b is in display style: large, limits above and
// below.
func (b *Box) displayMath() bool { return b.Style.SaidValue("math-style") != "compact" }

// mathCtx is what laying b out goes by that's outside it: where the
// operator it has stands, and how far that's to stretch.
func (l *Layout) mathCtx(b *Box, h uint64) uint64 {
	if !isMath(b) {
		return h
	}
	if o := l.coreOp(b); o != nil {
		f, _ := l.opForm(o)
		h = mixStr(h, f)
	}
	if s := b.stretch; s.how != 0 {
		h = mixF(mixF(mixF(mix(h, uint64(s.how)), s.up), s.down), s.w)
	}
	return h
}

// mathPlace is a box laid out in a formula: w wide with its margins, up
// above its baseline and down below it, to be at x with its baseline
// raised by y.
type mathPlace struct {
	c           *Box
	w, up, down float32
	x, y        float32
}

// mathLay lays out c, in a formula with avail across.
func (l *Layout) mathLay(c *Box, avail float32, s mathStretch) mathPlace {
	c.stretch = s
	l.block(c, avail, -1, true, nil, 0, 0)
	base := c.Baseline
	if base < 0 {
		base = c.H
	}
	return mathPlace{c: c, w: c.M[3] + c.W + c.M[1], up: c.M[0] + base, down: c.H - base + c.M[2]}
}

func (p *mathPlace) italic() float32 {
	if m := p.c.maths; m != nil {
		return m.italic
	}
	return 0
}

// mathBox is a formula's content as laid out.
type mathBox struct {
	w, up, down float32
	at          []mathPlace
}

func (m *mathBox) add(p mathPlace) {
	m.at = append(m.at, p)
	m.up, m.down = max(m.up, p.up+p.y), max(m.down, p.down-p.y)
}

// mathRow lays kids out in a row, in b: what stretches down as tall as the
// rest (MathML Core 3.3.1).
func (l *Layout) mathRow(b *Box, kids []*Box, avail float32, s mathStretch) mathBox {
	ps := make([]mathPlace, len(kids))
	if core := l.coreAmong(kids); s.how != 0 && core != nil {
		for i, c := range kids {
			if l.coreOp(c) == core {
				ps[i] = l.mathLay(c, avail, s)
			} else {
				ps[i] = l.mathLay(c, avail, mathStretch{})
			}
		}
	} else {
		var later []int
		t := mathStretch{how: stretchDown}
		some := false
		for i, c := range kids {
			if o := l.coreOp(c); o != nil {
				if p := l.op(o); p.stretchy && !p.across {
					later = append(later, i)
					continue
				}
			}
			ps[i] = l.mathLay(c, avail, mathStretch{})
			if !some {
				t.up, t.down, some = ps[i].up, ps[i].down, true
			}
			t.up, t.down = max(t.up, ps[i].up), max(t.down, ps[i].down)
		}
		if !some {
			none := t
			for j, i := range later {
				p := l.mathLay(kids[i], avail, none)
				if j == 0 {
					t.up, t.down = p.up, p.down
				}
				t.up, t.down = max(t.up, p.up), max(t.down, p.down)
			}
		}
		for _, i := range later {
			ps[i] = l.mathLay(kids[i], avail, t)
		}
	}
	var out mathBox
	spaced := !mathGroups(mathTag(b)) || l.coreAmong(kids) == nil
	for i, p := range ps {
		var o *operator
		if c := l.coreOp(kids[i]); c != nil && spaced {
			o = l.op(c)
			out.w += o.l
		}
		p.x = out.w
		out.add(p)
		out.w += p.w
		if o != nil {
			out.w += o.r
		}
	}
	return out
}

// mathRowWidths is how wide a row of kids in b is, at least and at most.
func (l *Layout) mathRowWidths(b *Box, kids []*Box) (mn, mx float32) {
	spaced := !mathGroups(mathTag(b)) || l.coreAmong(kids) == nil
	for _, c := range kids {
		n, x := l.contribution(c)
		if o := l.coreOp(c); o != nil && spaced {
			p := l.op(o)
			n, x = n+p.l+p.r, x+p.l+p.r
		}
		mn, mx = mn+n, mx+x
	}
	return mn, mx
}

// textOnly says whether what's in token b is only text.
func textOnly(b *Box) bool {
	for _, c := range b.Children {
		if c.Kind != Text && !isAbs(c) {
			return false
		}
	}
	return true
}

// stretches says whether <mo> b is drawn stretched down, or large.
func (l *Layout) stretches(b *Box) bool {
	if mathTag(b) != "mo" || !textOnly(b) {
		return false
	}
	p := l.op(b)
	return p.char != 0 && !(p.across && p.stretchy) && (p.stretchy || p.large && b.displayMath()) &&
		l.mathFont(b).CanStretch(p.char, rtl(b), true)
}

// mathWidths is how wide what's in b is, at least and at most; false if
// it's sized as any box is.
func (l *Layout) mathWidths(b *Box) (mn, mx float32, ok bool) {
	tag, kids := mathTag(b), mathKids(b)
	if mathToken[tag] {
		if l.stretches(b) {
			if p := l.op(b); !p.stretchy {
				fm := l.mathFont(b)
				g, _ := fm.Stretch(p.char, rtl(b), true, fm.DisplayMin)
				return g.W, g.W, true
			}
			w := l.mathFont(b).MaxWidth(l.op(b).char, rtl(b))
			return w, w, true
		}
		return 0, 0, false
	}
	row := func() (float32, float32, bool) {
		mn, mx := l.mathRowWidths(b, kids)
		return mn, mx, true
	}
	each := func(f func(at func(i int) float32) float32) (float32, float32, bool) {
		n, x := make([]float32, len(kids)), make([]float32, len(kids))
		for i, c := range kids {
			n[i], x[i] = l.contribution(c)
		}
		return f(func(i int) float32 { return n[i] }), f(func(i int) float32 { return x[i] }), true
	}
	fm := l.mathFont(b)
	switch kind := l.mathKind(b, tag, kids); kind {
	case "mspace":
		return 0, 0, true
	case "mfrac":
		return each(func(at func(int) float32) float32 { return max(at(0), at(1)) })
	case "msqrt":
		mn, mx, _ = row()
		s := fm.MaxWidth('√', rtl(b))
		return mn + s, mx + s, true
	case "mroot":
		s := fm.MaxWidth('√', rtl(b))
		return each(func(at func(int) float32) float32 {
			before, after := degreeKerns(fm, at(1))
			return before + at(1) + after + s + at(0)
		})
	case "msub", "msup":
		return each(func(at func(int) float32) float32 { return at(0) + at(1) + fm.Consts[text.SpaceAfterScript] })
	case "msubsup":
		return each(func(at func(int) float32) float32 {
			return at(0) + max(at(1), at(2)) + fm.Consts[text.SpaceAfterScript]
		})
	case "munder", "mover":
		return each(func(at func(int) float32) float32 { return max(at(0), at(1)) })
	case "munderover":
		return each(func(at func(int) float32) float32 { return max(at(0), at(1), at(2)) })
	case "mmultiscripts":
		return each(func(at func(int) float32) float32 {
			// (the widest pair so far counts for each, as in Chrome)
			w, most := at(0), float32(0)
			for i := 1; i+1 < len(kids); i += 2 {
				if mathTag(kids[i]) == "mprescripts" {
					i++
				}
				if i+1 < len(kids) {
					most = max(most, at(i), at(i+1))
					w += most + fm.Consts[text.SpaceAfterScript]
				}
			}
			return w
		})
	}
	return row()
}

// degreeKerns are the spaces before and after a radical's index, w wide.
func degreeKerns(fm *text.MathFont, w float32) (before, after float32) {
	return max(0, fm.Consts[text.RadicalKernBeforeDegree]), max(-w, fm.Consts[text.RadicalKernAfterDegree])
}

// mathKind is how b, an element named tag with kids in it, is laid out:
// "mrow" for one that hasn't the parts it's to have.
func (l *Layout) mathKind(b *Box, tag string, kids []*Box) string {
	switch tag {
	case "mfrac", "mroot", "msub", "msup", "munder", "mover":
		if len(kids) != 2 {
			return "mrow"
		}
	case "msubsup", "munderover":
		if len(kids) != 3 {
			return "mrow"
		}
	case "mspace", "msqrt", "mpadded":
	case "mmultiscripts":
		if len(kids) == 0 || mathTag(kids[0]) == "mprescripts" {
			return "mrow"
		}
		n, seen := 0, false
		for _, c := range kids[1:] {
			if mathTag(c) == "mprescripts" && c.Node != nil {
				if seen || n%2 != 0 {
					return "mrow"
				}
				seen, n = true, 0
				continue
			}
			n++
		}
		if n%2 != 0 {
			return "mrow"
		}
	default:
		return "mrow"
	}
	// Limits that move beside an operator when there's less room.
	if (tag == "munder" || tag == "mover" || tag == "munderover") && !b.displayMath() {
		if o := l.coreOp(kids[0]); o != nil && l.op(o).movable {
			return map[string]string{"munder": "msub", "mover": "msup", "munderover": "msubsup"}[tag]
		}
	}
	return tag
}

// math lays out what's in formula's part b, whose content is w wide, and
// gives its height (and width, if what's in it makes that another).
func (l *Layout) math(b *Box, w, ownH float32) (h, cw float32) {
	s := b.stretch
	tag, kids := mathTag(b), mathKids(b)
	b.maths = nil
	b.top, b.bottom = b.strut(0), b.strut(2)
	b.selfCollapse = false
	left, top := b.B[3]+b.P[3], b.B[0]+b.P[0]
	for _, c := range b.Children {
		if isAbs(c) {
			c.staticX, c.staticY = left, top
			if rtl(b) {
				c.staticX = left + w
			}
		}
	}
	if mathToken[tag] {
		return l.mathToken(b, w, s)
	}
	fm := l.mathFont(b)
	k := &fm.Consts
	display := b.displayMath()
	pick := func(a, d text.MathConst) float32 {
		if display {
			return k[d]
		}
		return k[a]
	}
	var out mathBox
	var made mathMade
	centred := tag == "math" && b.Kind == Block && b.Style.Display.Kind == style.DisplayBlock
	switch l.mathKind(b, tag, kids) {
	case "mspace":
		up := max(0, l.mathLength(b, "height", 0, 0))
		b.Baseline = top + up
		b.LastBaseline = b.Baseline
		return max(ownH, 0), w
	case "mfrac":
		num, den := l.mathLay(kids[0], w, mathStretch{}), l.mathLay(kids[1], w, mathStretch{})
		rule := max(0, l.mathLength(b, "linethickness", k[text.FractionRuleThickness], k[text.FractionRuleThickness]))
		axis := k[text.AxisHeight]
		if rule > 0 {
			num.y = max(pick(text.FractionNumeratorShiftUp, text.FractionNumeratorDisplayStyleShiftUp),
				axis+rule/2+pick(text.FractionNumeratorGapMin, text.FractionNumDisplayStyleGapMin)+num.down)
			den.y = -max(pick(text.FractionDenominatorShiftDown, text.FractionDenominatorDisplayStyleShiftDown),
				rule/2+pick(text.FractionDenominatorGapMin, text.FractionDenomDisplayStyleGapMin)+den.up-axis)
			out.up, out.down = axis+rule/2, -axis+rule/2
		} else {
			up, down := pick(text.StackTopShiftUp, text.StackTopDisplayStyleShiftUp), pick(text.StackBottomShiftDown, text.StackBottomDisplayStyleShiftDown)
			if d := pick(text.StackGapMin, text.StackDisplayStyleGapMin) - (down - den.up + up - num.down); d > 0 {
				up, down = up+d/2, down+d/2
			}
			num.y, den.y = up, -down
			out.up, out.down = num.up+num.y, den.down-den.y
		}
		out.w = max(num.w, den.w)
		num.x, den.x = (out.w-num.w)/2, (out.w-den.w)/2
		out.add(num)
		out.add(den)
		if rule > 0 {
			made.bar = [4]float32{left, out.up - axis - rule/2, w, rule}
		}
		centred = true
	case "msqrt", "mroot":
		base := l.mathRow(b, kids, w, mathStretch{})
		var index mathPlace
		if tag == "mroot" {
			p := l.mathLay(kids[0], w, mathStretch{})
			base = mathBox{w: p.w, up: p.up, down: max(0, p.down), at: []mathPlace{p}}
			index = l.mathLay(kids[1], w, mathStretch{})
		}
		out = l.radical(b, fm, base, index, &made, pick(text.RadicalVerticalGap, text.RadicalDisplayStyleVerticalGap))
	case "msub", "msup", "msubsup", "mmultiscripts":
		out = l.scripts(b, fm, tag, kids, w, s)
	case "munder", "mover", "munderover":
		out = l.underOver(b, fm, tag, kids, w, s)
		centred = true
	case "mpadded":
		out = l.mathRow(b, kids, w, mathStretch{}) // (Chrome stretches nothing through it)
		dx, dy := max(0, l.mathLength(b, "lspace", 0, 0)), l.mathLength(b, "voffset", 0, 0)
		for i := range out.at {
			out.at[i].x += dx
			out.at[i].y += dy
		}
		for name, v := range map[string]*float32{"height": &out.up, "depth": &out.down} {
			if !strings.Contains(b.Node.Attr(name), "%") {
				*v = max(0, l.mathLength(b, name, *v, *v))
			}
		}
	default:
		out = l.mathRow(b, kids, w, s)
	}
	shift := float32(0)
	if centred {
		if shift = (w - out.w) / 2; tag == "math" {
			shift = max(0, shift) // (what's too wide starts where it's to)
		}
	}
	back := rtl(b)
	for _, p := range out.at {
		x := p.x + shift
		if back {
			x = w - x - p.w
		}
		p.c.X = left + x + p.c.M[3]
		p.c.Y = top + out.up - p.y - p.up + p.c.M[0]
	}
	if n := len(out.at); n > 0 && made.glyphs == nil {
		made.italic = out.at[n-1].italic()
		if tag == "mfrac" || mathScripted(tag) {
			made.italic = 0
		}
	}
	made.y += top
	made.bar[1] += top
	if made.glyphs != nil {
		if back {
			made.x = w - made.x - made.w()
			made.bar[0] = w - made.bar[0] - made.bar[2]
		}
		made.x += left
		made.bar[0] += left
	}
	b.maths = &made
	b.Baseline = top + out.up
	b.LastBaseline = b.Baseline
	return out.up + out.down, w
}

// w is how wide what's drawn is.
func (m *mathMade) w() (w float32) {
	for _, g := range m.glyphs {
		w = max(w, g.X+g.Advance())
	}
	return w
}

// mathToken lays out token b: its text on a line as tall as its ink, or
// what an operator is stretched into.
func (l *Layout) mathToken(b *Box, w float32, s mathStretch) (h, cw float32) {
	left, top := b.B[3]+b.P[3], b.B[0]+b.P[0]
	if !textOnly(b) {
		if l.inlineContent(b) {
			h = l.inline(b, w, -1, nil, left, top)
			for _, ln := range b.Lines {
				ln.X += left
				ln.Y += top
				if !ln.Empty {
					if b.Baseline < 0 {
						b.Baseline = ln.Y + ln.Baseline
					}
					b.LastBaseline = ln.Y + ln.Baseline
				}
			}
			return h, w
		}
		t, bt := b.top, b.bottom
		h = l.blocks(b, w, -1, false, false, &floats{}, 0, 0)
		b.top, b.bottom = t, bt
		b.passBaselines()
		return h, w
	}
	if mathTag(b) == "mo" {
		if h, cw, ok := l.mathOperator(b, w, s); ok {
			return h, cw
		}
	}
	if len(b.Children) == 0 {
		b.Baseline, b.LastBaseline = top, top
		return 0, w
	}
	// (its text isn't broken, and its glyphs are wanted for their ink)
	m := l.measuring
	l.measuring = 0
	_, mx := l.textWidths(b)
	b.Lines = l.fitLines(l.ifcOf(b, false), max(w, mx+1), -1, nil, 0, 0)
	l.measuring = m
	var up, down float32
	some := false
	ink := func(gs []text.Glyph) {
		for _, g := range gs {
			if _, y0, _, y1, ok := l.Text.InkBox(g); ok {
				if a, d := -(y0 + g.Y), y1+g.Y; some {
					up, down = max(up, a), max(down, d)
				} else {
					up, down, some = a, d, true
				}
			}
		}
	}
	for _, ln := range b.Lines {
		for i := range ln.Frags {
			f := &ln.Frags[i]
			if r, w := utf8.DecodeRuneInString(f.Text); w == len(f.Text) && r >= 0x1d400 && r <= 0x1d7ff && b.Style.TextTransform == "math-auto" {
				// (Chrome's letters are as tall as they were upright)
				if x := l.Text.Shape(strings.TrimSpace(b.Node.TextContent()), l.font(b.Style)); len(x.Lines) > 0 {
					ink(x.Lines[0].Glyphs)
				}
				continue
			}
			ink(f.Glyphs)
		}
	}
	h = max(0, up+down)
	for _, ln := range b.Lines {
		ln.X = left - ln.shift
		if rtl(b) {
			ln.X += w - ln.used
		}
		d := ln.Baseline - up
		for i := range ln.Frags {
			ln.Frags[i].Y -= d
			ln.Frags[i].Baseline -= d
		}
		ln.Y, ln.H, ln.Baseline = top, h, up
		if b.Baseline < 0 {
			b.Baseline = top + up
			b.LastBaseline = b.Baseline
		}
	}
	if b.Baseline < 0 {
		b.Baseline, b.LastBaseline = top+h, top+h
	}
	return h, w
}

// textWidths is how wide the text in token b is, at least and at most.
func (l *Layout) textWidths(b *Box) (mn, mx float32) {
	it := l.ifcOf(b, false)
	l.atomics(it, -1, -1, false)
	for _, lr := range it.breakLines(1e9, 0, false) {
		mx = max(mx, it.rangeWidth(lr, 0, true))
	}
	return mx, mx
}

// mathOperator lays out <mo> b stretched or large; false if it's as its
// text is (MathML Core 3.2.4.3).
func (l *Layout) mathOperator(b *Box, w float32, s mathStretch) (h, cw float32, ok bool) {
	p := l.op(b)
	if p.char == 0 {
		return 0, 0, false
	}
	fm, back := l.mathFont(b), rtl(b)
	axis := fm.Consts[text.AxisHeight]
	var g text.Stretched
	var up, down, over float32
	cw = w
	switch {
	case p.stretchy && p.across:
		if s.how != stretchAcross {
			return 0, 0, false
		}
		if g, ok = fm.Stretch(p.char, back, false, s.w); !ok {
			return 0, 0, false
		}
		// (its box stays as wide as it was: only what's drawn is wider)
		up, down, over = g.Up, g.Down, (w-g.W)/2
	case p.stretchy && s.how != stretchDown:
		// (as it is, its middle on the baseline, as Chrome has it)
		if g, ok = l.opSelf(b, fm, p.char); !ok {
			return 0, 0, false
		}
		up = (g.Up + g.Down) / 2
		down = up
	case p.stretchy:
		a, d := s.up, s.down
		if p.symmetric {
			half := max(a-axis, d+axis)
			a, d = half+axis, half-axis
		}
		one, ok := l.opSelf(b, fm, p.char)
		if !ok {
			return 0, 0, false
		}
		whole := one.Up + one.Down
		least := max(0, l.mathLength(b, "minsize", whole, whole))
		most := l.mathLength(b, "maxsize", whole, 1e9)
		most = max(most, least)
		switch t := a + d; {
		case t <= 0:
			a = least/2 + axis
			d = least - a
		case t < least:
			a = max(0, a-axis)*least/t + axis
			d = least - a
		case most < t:
			a = max(0, a-axis)*most/t + axis
			d = most - a
		}
		if g, ok = fm.Stretch(p.char, back, true, a+d); !ok {
			g = one
		}
		off := ((g.Up - g.Down) - (a - d)) / 2
		up, down = g.Up-off, g.Down+off
	case p.large && b.displayMath():
		if g, ok = fm.Stretch(p.char, back, true, fm.DisplayMin); !ok {
			if g, ok = l.opSelf(b, fm, p.char); !ok {
				return 0, 0, false
			}
		}
		up, down = g.Up, g.Down
		if p.symmetric {
			off := (g.Up - g.Down - 2*axis) / 2
			up, down = g.Up-off, g.Down+off
		}
	default:
		return 0, 0, false
	}
	top := b.B[0] + b.P[0]
	m := &mathMade{glyphs: g.Glyphs, x: b.B[3] + b.P[3] + over, italic: g.Italic}
	// (its glyphs' baseline)
	m.y = top + up
	if p.stretchy && !p.across || p.large && !p.stretchy {
		m.y = top + g.Up
	}
	b.maths = m
	b.Baseline = top + up
	b.LastBaseline = b.Baseline
	return up + down, cw, true
}

// opSelf is <mo> b's character as it is, in whichever font has it.
func (l *Layout) opSelf(b *Box, fm *text.MathFont, r rune) (text.Stretched, bool) {
	if g, ok := fm.Base(r, rtl(b)); ok {
		return g, true
	}
	x := l.Text.Shape(string(r), l.font(b.Style))
	if len(x.Lines) == 0 || len(x.Lines[0].Glyphs) != 1 {
		return text.Stretched{}, false
	}
	g := x.Lines[0].Glyphs[0]
	_, y0, _, y1, ok := l.Text.InkBox(g)
	return text.Stretched{Glyphs: []text.Glyph{g}, W: g.Advance(), Up: -y0, Down: y1}, ok
}

// radical lays out a root round base, with its index if it has one.
func (l *Layout) radical(b *Box, fm *text.MathFont, base mathBox, index mathPlace, made *mathMade, gap float32) mathBox {
	k := &fm.Consts
	rule, extra := k[text.RadicalRuleThickness], k[text.RadicalExtraAscender]
	g, ok := fm.Stretch('√', rtl(b), true, base.up+base.down+gap+rule)
	if !ok {
		g, _ = fm.Base('√', rtl(b))
	}
	out := mathBox{at: base.at}
	tall := g.Up + g.Down
	out.up = base.up + gap + rule + extra
	out.down = max(base.down, tall+extra-out.up)
	var before float32
	if index.c != nil {
		b0, after := degreeKerns(fm, index.w)
		before = b0 + index.w + after
		index.x = b0
		// (its bottom so far up)
		index.y = -out.down + fm.DegreeRaise*tall + index.down
	}
	for i := range out.at {
		out.at[i].x += before + g.W
	}
	out.w = before + g.W + base.w
	bar := out.up - extra // (its top, above the baseline)
	if index.c != nil {
		// (one that's taller than the root makes room below too, in Chrome)
		if more := index.up + index.y - out.up; more > 0 {
			out.up += more
			low := max(0, index.up+index.down-fm.DegreeRaise*tall)
			out.down += low
			index.y -= low
		}
		out.at = append(out.at, index)
	}
	made.glyphs, made.x = g.Glyphs, before
	made.y = out.up - bar + g.Up
	made.bar = [4]float32{before + g.W, out.up - bar, base.w, rule}
	return out
}

// scripts lays out what has scripts beside it (MathML Core 3.4.1, 3.4.3).
func (l *Layout) scripts(b *Box, fm *text.MathFont, tag string, kids []*Box, avail float32, s mathStretch) mathBox {
	k := &fm.Consts
	// (Chrome stretches nothing in them)
	s = mathStretch{}
	base := l.mathLay(kids[0], avail, s)
	var tucks float32 // what its slant moves those below it
	if it := base.italic(); it != 0 {
		if o := l.coreOp(kids[0]); o != nil && l.op(o).large {
			tucks = it
		}
	}
	type pair struct{ sub, sup *mathPlace }
	var post, pre []pair
	var mark *mathPlace // <mprescripts>
	one := func(c *Box) *mathPlace { p := l.mathLay(c, avail, s); return &p }
	switch tag {
	case "msub", "munder":
		post = []pair{{sub: one(kids[1])}}
	case "msup", "mover":
		post = []pair{{sup: one(kids[1])}}
	case "msubsup", "munderover":
		post = []pair{{one(kids[1]), one(kids[2])}}
	default:
		to := &post
		for i := 1; i < len(kids); i++ {
			if mathTag(kids[i]) == "mprescripts" {
				mark, to = one(kids[i]), &pre
				continue
			}
			*to = append(*to, pair{one(kids[i]), one(kids[i+1])})
			i++
		}
	}
	var down, up float32
	for _, ps := range [][]pair{post, pre} {
		for _, p := range ps {
			var d, u float32
			if p.sub != nil {
				d = max(k[text.SubscriptShiftDown], p.sub.up-k[text.SubscriptTopMax], k[text.SubscriptBaselineDropMin]+base.down)
			}
			if p.sup != nil {
				u = k[text.SuperscriptShiftUp]
				if b.Style.SaidValue("math-shift") == "compact" {
					u = k[text.SuperscriptShiftUpCramped]
				}
				u = max(u, k[text.SuperscriptBottomMin]+p.sup.down, base.up-k[text.SuperscriptBaselineDropMax])
			}
			if p.sub != nil && p.sup != nil {
				gap := d - p.sub.up + u - p.sup.down
				if least := k[text.SubSuperscriptGapMin]; gap < least {
					if x := k[text.SuperscriptBottomMaxWithSubscript] - (u - p.sup.down); x > 0 {
						x = min(x, least-gap)
						u, gap = u+x, gap+x
					}
					if x := least - gap; x > 0 {
						d += x
					}
				}
			}
			down, up = max(down, d), max(up, u)
		}
	}
	if len(post)+len(pre) == 0 {
		// (Chrome has room for a script with nothing in it)
		down = max(k[text.SubscriptShiftDown], k[text.SubscriptBaselineDropMin]+base.down)
		up = max(k[text.SuperscriptShiftUp], k[text.SuperscriptBottomMin], base.up-k[text.SuperscriptBaselineDropMax])
	}
	var out mathBox
	space := k[text.SpaceAfterScript]
	put := func(p *mathPlace, x, y float32) {
		if p != nil {
			p.x, p.y = x, y
			out.at = append(out.at, *p)
			if y > 0 {
				out.up = max(out.up, p.up+y)
			} else if y < 0 {
				if len(kids) > 2 {
					out.down = max(out.down, -y)
				}
				out.down = max(out.down, p.down-y)
			}
		}
	}
	width := func(p *mathPlace) float32 {
		if p == nil {
			return 0
		}
		return p.w
	}
	out.up, out.down = max(0, base.up), max(0, base.down)
	if len(post)+len(pre) == 0 {
		out.up, out.down = max(out.up, up), max(out.down, down)
	}
	var x float32
	for _, p := range pre {
		x += space
		w := max(width(p.sub), width(p.sup))
		put(p.sub, x+w-width(p.sub), -down)
		put(p.sup, x+w-width(p.sup), up)
		x += w
	}
	base.x = x
	out.add(base)
	if mark != nil {
		put(mark, x, 0)
	}
	x += base.w
	out.w = x
	for _, p := range post {
		put(p.sub, x-tucks, -down)
		put(p.sup, x, up)
		if p.sub != nil {
			out.w = max(out.w, x-tucks+p.sub.w+space)
		}
		if p.sup != nil {
			out.w = max(out.w, x+p.sup.w+space)
		}
		x += max(width(p.sub), width(p.sup)) + space
	}
	return out
}

// underOver lays out what has something under it, over it or both
// (MathML Core 3.4.2).
func (l *Layout) underOver(b *Box, fm *text.MathFont, tag string, kids []*Box, avail float32, s mathStretch) mathBox {
	k := &fm.Consts
	ps := make([]mathPlace, len(kids))
	var later []int
	var wide float32
	for i, c := range kids {
		if i == 0 && s.how != 0 && l.coreOp(c) != nil {
			ps[i] = l.mathLay(c, avail, s)
			wide = max(wide, ps[i].w)
			continue
		}
		if o := l.coreOp(c); o != nil {
			if p := l.op(o); p.stretchy && p.across {
				later = append(later, i)
				continue
			}
		}
		ps[i] = l.mathLay(c, avail, mathStretch{})
		wide = max(wide, ps[i].w)
	}
	for _, i := range later {
		ps[i] = l.mathLay(kids[i], avail, mathStretch{how: stretchAcross, w: wide})
	}
	base := ps[0]
	var under, over *mathPlace
	switch tag {
	case "munder":
		under = &ps[1]
	case "mover":
		over = &ps[1]
	default:
		under, over = &ps[1], &ps[2]
	}
	large, arrow := false, false
	if o := l.coreOp(kids[0]); o != nil {
		p := l.op(o)
		large, arrow = p.large, p.stretchy && p.across
	}
	says := func(name string) bool { return strings.EqualFold(strings.TrimSpace(b.Node.Attr(name)), "true") }
	out := mathBox{up: max(0, base.up), down: max(0, base.down)}
	lo, hi := -base.w/2, base.w/2
	if under != nil {
		var gap, extra float32
		switch {
		case large:
			gap = max(k[text.LowerLimitBaselineDropMin], k[text.LowerLimitGapMin]+under.up)
		case arrow:
			gap = max(k[text.StretchStackBottomShiftDown], k[text.StretchStackGapBelowMin]+under.up)
		default:
			extra = k[text.UnderbarExtraDescender]
			if !says("accentunder") {
				gap = k[text.UnderbarVerticalGap]
			}
			gap += under.up
		}
		under.y = -(base.down + gap)
		under.x = -under.w / 2
		lo, hi = min(lo, under.x), max(hi, under.x+under.w)
		out.down = max(out.down, under.down-under.y+extra)
	}
	if over != nil {
		var gap, extra float32
		switch {
		case large:
			gap = max(k[text.UpperLimitBaselineRiseMin], k[text.UpperLimitGapMin]+over.down)
		case arrow:
			gap = max(k[text.StretchStackTopShiftUp], k[text.StretchStackGapAboveMin]+over.down)
		default:
			extra = k[text.OverbarExtraAscender]
			if !says("accent") {
				gap = k[text.OverbarVerticalGap]
			} else {
				gap = max(0, k[text.AccentBaseHeight]-base.up)
			}
			gap += over.down
		}
		over.y = base.up + gap
		over.x = -over.w / 2
		lo, hi = min(lo, over.x), max(hi, over.x+over.w)
		out.up = max(out.up, over.up+over.y+extra)
	}
	base.x = -base.w / 2
	for _, p := range []*mathPlace{&base, under, over} {
		if p != nil {
			p.x -= lo
			out.add(*p)
		}
	}
	out.w = hi - lo
	return out
}

// maths paints what formula's part b draws itself: operators stretched,
// bars and roots.
func (pt *painter) maths(b *Box) {
	m := b.maths
	if m == nil || pt.hit != nil || pt.ink || b.Style.Hidden() || len(m.glyphs) == 0 && m.bar[3] <= 0 || !pt.visible(b.X, b.Y, b.W, b.H) {
		return
	}
	c := b.Style.Color
	if len(m.glyphs) > 0 && c.A > 0 {
		t := pt.t
		t.Text.DrawGlyphs(t.List, m.glyphs, t.X+(b.X+m.x+pt.dx)*t.Scale, t.Y+(b.Y+m.y+pt.dy)*t.Scale, t.Scale, rc(c), t.Opacity)
	}
	if m.bar[3] > 0 {
		pt.fillShape(b.X+m.bar[0], b.Y+m.bar[1], m.bar[2], m.bar[3], corners{}, c)
	}
}

// mathSized gives how wide what's in b is, if it's sized as a formula's
// part is.
func (l *Layout) mathSized(b *Box, mn, mx *float32) bool {
	if !isMath(b) {
		return false
	}
	n, x, ok := l.mathWidths(b)
	if ok {
		*mn, *mx = n, x
	}
	return ok
}
