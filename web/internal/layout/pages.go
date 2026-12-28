package layout

import (
	"cmp"
	"math"
	"slices"
	"strings"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Printing: a page laid out in one long flow is broken into sheets by
// moving down what a sheet's end would cut: lines (two at least kept
// together at each end of a paragraph), images, rows, boxes that say
// break-inside: avoid; and by what's told to break. Boxes it's in grow by
// as much. Side by side, columns break each on their own. Sheet k is then
// what's between k and k+1 times a sheet's height.

// Paged is a page broken into sheets (Paginate).
type Paged struct {
	W, H  float32 // a sheet's room
	Count int
	// Backgrounds paints backgrounds and shadows. (Without, only those
	// of elements with print-color-adjust: exact are, and text that would
	// be too light on white is darkened.)
	Backgrounds bool
	heads       []repeat
	// Down is how much lower floats should be laid out (Layout.FloatDown),
	// for what's beside them on the sheets they went to to make room.
	Down map[*dom.Node]float32
}

// repeat is a table's header, shown again at the top of a sheet.
type repeat struct {
	b     *Box
	sheet int
}

// pager breaks a page into sheets h tall.
type pager struct {
	h      float32
	first  map[*Box]float32
	bottom float32 // how far down there's something
	// A table's header repeated: how tall, and the sheet it's on itself.
	head   float32
	headOn int
	heads  []repeat
	// The floats that went to a later sheet than what they're beside, and
	// where what isn't in floats went.
	pushed  []pushed
	inFloat int
	went    []went
}

type pushed struct {
	b, in *Box
	top   float32 // as laid out
	sheet int
}

type went struct {
	x0, x1, top float32
	sheet       int
}

// at notes that what's at top in b, laid out, goes down by d.
func (p *pager) at(b *Box, x, w, top, d float32) {
	if p.inFloat == 0 && b.H > 0 {
		p.went = append(p.went, went{x, x + w, top, p.sheet(top + d)})
	}
}

// down is how much lower than it was laid out each float pushed to a
// later sheet would be beside what's at the top of that sheet.
func (p *pager) down() map[*dom.Node]float32 {
	var out map[*dom.Node]float32
	for _, f := range p.pushed {
		to := float32(math.Inf(1))
		for _, w := range p.went {
			if w.sheet == f.sheet && w.x0 < f.in.X+f.in.W-1 && w.x1 > f.in.X+1 {
				to = min(to, w.top)
			}
		}
		if d := to - f.top; d > 1 && d < p.h {
			if out == nil {
				out = map[*dom.Node]float32{}
			}
			out[f.b.Node] = d
		}
	}
	return out
}

// columns moves multicol box b down by dy, and breaks its columns between
// sheets: a sheet's are filled, and the last one's balanced.
func (p *pager) columns(b *Box, dy float32) float32 {
	p.moveAll(b, dy)
	h0, cs := b.H, b.cols
	h := balance(b, 0, -1, columnCount(b), cs.w, cs.gap, func(y float32) (float32, float32) {
		k := p.sheet(b.Y + y)
		return float32(k+1)*p.h - (b.Y + y), p.top(k+1) - b.Y
	})
	b.H = max(h0, h+b.B[0]+b.P[0]+b.P[2]+b.B[2])
	p.note(b)
	return b.H - h0
}

// columnCount is how many columns multicol box b has room for.
func columnCount(b *Box) int {
	n, _, _ := columnsIn(b.Style, max(0, b.W-b.B[1]-b.B[3]-b.P[1]-b.P[3]))
	return n
}

const pageEps = 0.05

// Paginate breaks the page into sheets h tall. It can't be laid out again
// from what's kept of it after (Memo.Reset).
func (pg *Page) Paginate(h float32) *Paged {
	pd := &Paged{W: pg.W, H: h, Count: 1}
	pg.Paged = pd
	if pg.Root == nil || h < 1 {
		return pd
	}
	p := &pager{h: h, first: map[*Box]float32{}}
	p.frag(pg.Root, 0)
	for _, n := range pg.TopLayer {
		if b := pg.BoxOf(n); b != nil && !viewFixed(b) {
			p.bottom = max(p.bottom, b.Y+b.H)
		}
	}
	pd.Count = min(max(1, int(math.Ceil(float64((p.bottom-0.5)/h)))), 10000)
	pd.heads, pd.Down = p.heads, p.down()
	pg.Height = float32(pd.Count) * h
	return pd
}

func (p *pager) sheet(y float32) int { return int(math.Floor(float64((y + pageEps) / p.h))) }

// top is where what's in the flow starts on sheet k.
func (p *pager) top(k int) float32 {
	y := float32(k) * p.h
	if p.head > 0 && k > p.headOn {
		y += p.head
	}
	return y
}

// fit is where something at y goes, whose first need can't be broken:
// there, or at the next sheet's top.
func (p *pager) fit(y, need float32) float32 {
	k := p.sheet(y)
	y = max(y, p.top(k))
	if y+need > float32(k+1)*p.h+pageEps && y > p.top(k)+pageEps && need <= p.h-p.head {
		return p.top(k + 1)
	}
	return y
}

// punit is a line, or a block, of what's in a box.
type punit struct {
	ln       *Line
	b        *Box
	top, bot float32 // as it was
	need     float32
	to, end  float32 // where it went, and ends
}

// inFlow calls f for the blocks in b, those in its inline boxes too.
func inFlow(b *Box, f func(*Box)) {
	for _, c := range b.Children {
		switch c.Kind {
		case Block:
			f(c)
		case Inline:
			inFlow(c, f)
		}
	}
}

// units are b's lines and blocks in flow, from the top down.
func (p *pager) units(b *Box) []punit {
	var us []punit
	var ls []*Line
	for _, ln := range b.Lines {
		if !ln.Empty {
			ls = append(ls, ln)
		}
	}
	for i, ln := range ls {
		last := i
		if i == 0 && len(ls) > 1 {
			last = 1 // orphans
		}
		if len(ls)-last-1 < 2 && (i == 0 && len(ls) <= 3 || i == len(ls)-2) {
			last = len(ls) - 1 // widows
		}
		us = append(us, punit{ln: ln, top: ln.Y, bot: ln.Y + ln.H, need: ls[last].Y + ls[last].H - ln.Y})
	}
	inFlow(b, func(c *Box) {
		if !isAbs(c) {
			us = append(us, punit{b: c, top: c.Y, bot: c.Y + c.H})
		}
	})
	slices.SortStableFunc(us, func(x, y punit) int { return cmp.Compare(x.top, y.top) })
	for i := len(us) - 1; i >= 0; i-- {
		if c := us[i].b; c != nil {
			us[i].need = p.lead(c)
			j := i + 1
			for j+1 < len(us) && us[j].b != nil && us[j].bot-us[j].top < 0.5 {
				j++ // (nothing's there)
			}
			if j < len(us) && us[j].b != nil && us[j].top >= us[i].bot-0.5 && (keeps(c, false) || keeps(us[j].b, true)) {
				if all := us[j].top + us[j].need - us[i].top; all <= p.h {
					us[i].need = all // (kept with what's next)
				}
			}
		}
	}
	return us
}

func avoidPage(k string) bool { return k == "avoid" || k == "avoid-page" }

func forcedPage(k string) bool {
	switch k {
	case "page", "always", "all", "left", "right", "recto", "verso":
		return true
	}
	return false
}

// whole says b isn't to be broken.
func (p *pager) whole(b *Box) bool {
	s := b.Style
	if b.Replaced != nil || b.vwrap || b.foreign != nil || skips(b) {
		return true
	}
	if s == nil {
		return false
	}
	return avoidPage(s.Breaks.Inside) && b.H <= p.h || len(s.Transforms) > 0 && b.H <= p.h || sizeContained(s)
}

// lead is how much of b's start can't be broken.
func (p *pager) lead(b *Box) float32 {
	if v, ok := p.first[b]; ok {
		return v
	}
	v := b.H
	if b.cols != nil && !p.whole(b) {
		bk := breaks{abs: true}
		bk.add(b, -b.Y)
		bk.merge()
		v = b.B[0] + b.P[0]
		if len(bk.mono) > 0 {
			v = max(v, bk.mono[0].b)
		}
	} else if !p.whole(b) {
		v = 0
		us := p.units(b)
		for i := range us {
			if i > 0 && us[i].top > us[0].top+0.5 && us[i].top >= us[0].bot-0.5 {
				break
			}
			if i == 0 || us[i].top <= us[0].top+0.5 {
				v = max(v, us[i].top-b.Y+us[i].need)
			}
		}
		if len(us) == 0 {
			v = b.B[0] + b.P[0]
		}
	}
	p.first[b] = v
	return v
}

// breaksBefore and breaksAfter say a sheet is to end before b, or after
// it: it says so, or the first or last thing in it does.
func breaksBefore(b *Box) bool {
	for b != nil {
		if b.Style != nil && forcedPage(b.Style.Breaks.Before) {
			return true
		}
		b = endIn(b, true)
	}
	return false
}

func breaksAfter(b *Box) bool {
	for b != nil {
		if b.Style != nil && forcedPage(b.Style.Breaks.After) {
			return true
		}
		b = endIn(b, false)
	}
	return false
}

// keeps says b, or the first (or last) thing in it, isn't to be parted
// from what's before (or after) it.
func keeps(b *Box, first bool) bool {
	for ; b != nil; b = endIn(b, first) {
		if s := b.Style; s != nil && (first && avoidPage(s.Breaks.Before) || !first && avoidPage(s.Breaks.After)) {
			return true
		}
	}
	return false
}

// endIn is the first or last block in b, if there's nothing before or
// after it there.
func endIn(b *Box, first bool) (out *Box) {
	if len(b.Lines) > 0 && slices.ContainsFunc(b.Lines, func(l *Line) bool { return !l.Empty }) || b.Replaced != nil {
		return nil
	}
	inFlow(b, func(c *Box) {
		if !outOfFlow(c) && (out == nil || !first) {
			out = c
		}
	})
	return out
}

// forcedIn says something in b breaks a sheet.
func forcedIn(b *Box) (yes bool) {
	i := 0
	inFlow(b, func(c *Box) {
		s := c.Style
		yes = yes || s != nil && (i > 0 && forcedPage(s.Breaks.Before) || forcedPage(s.Breaks.After)) || forcedIn(c)
		i++
	})
	return yes
}

// frag moves b down by dy, and what's in it by as much or more, so that
// no sheet's end cuts it. It gives how much taller b is for it.
func (p *pager) frag(b *Box, dy float32) float32 {
	y0, h0 := b.Y, b.H
	k := p.sheet(b.Y + dy)
	fits := b.Y+dy+max(b.H, reachOf(b).bottom-b.Y) <= float32(k+1)*p.h+pageEps && b.Y+dy >= p.top(k)-pageEps
	if p.whole(b) || fits && !forcedIn(b) {
		p.at(b, b.X, b.W, b.Y, dy)
		p.moveAll(b, dy)
		return 0
	}
	if b.cols != nil {
		p.at(b, b.X, b.W, b.Y, dy)
		return p.columns(b, dy)
	}
	us := p.units(b)
	p.moved(b, dy)
	defer p.note(b)
	table := b.tg != nil && isTable(b)
	outer, outerOn := p.head, p.headOn
	var head *Box
	if table && p.head == 0 {
		for _, c := range b.Children {
			if dk(c) == style.DisplayTableHeaderGroup && c.Kind == Block && c.H > 0 && c.H <= p.h/4 {
				head = c
				break
			}
		}
	}
	base, first := dy, dy
	var bandNew, bandOld float32 // the ends of what's above
	for i := 0; i < len(us); {
		// What's side by side with the next: a band.
		j, end := i+1, us[i].bot
		for j < len(us) && us[j].top < end-0.5 {
			end = max(end, us[j].bot)
			j++
		}
		band := us[i:j]
		bandEnd := float32(math.Inf(-1))
		for m := range band {
			u := &band[m]
			s := base
			for o := range band[:m] { // (under one of them)
				if v := &band[o]; v.bot <= u.top+0.5 {
					s = max(s, v.end-v.bot)
				}
			}
			y := u.top + s
			if len(band) == 1 && i > 0 {
				pk := p.sheet(bandNew)
				if u.b != nil && (breaksBefore(u.b) || us[i-1].b != nil && breaksAfter(us[i-1].b)) && !outOfFlow(u.b) {
					if at := p.top(pk); bandNew > at+pageEps {
						y = p.top(pk + 1)
					} else {
						y = at
					}
					y += max(0, u.b.M[0]) // (its margin's kept)
				} else if yk := p.sheet(y); yk > pk || bandNew <= p.top(yk)+pageEps && bandNew > 0 {
					y = min(y, max(bandNew, p.top(yk))) // (a margin's cut off at a sheet's end)
				}
			}
			float := u.b != nil && isFloat(u.b)
			if at := p.fit(y, u.need); at != y {
				if float && u.b.Node != nil && p.sheet(at) > p.sheet(y) {
					p.pushed = append(p.pushed, pushed{u.b, b, u.top, p.sheet(at)})
				}
				y = at
			}
			u.to = y
			d := y - u.top
			if float {
				p.inFloat++
			}
			if u.ln != nil {
				p.at(b, b.X, b.W, u.top, d)
			}
			if i == 0 && m == 0 {
				first = d
			}
			if u.b != nil {
				g := p.frag(u.b, d)
				u.end = u.bot + d + g
				if u.b == head {
					p.head, p.headOn = head.H, p.sheet(head.Y)
				}
			} else {
				u.end = u.bot + d + p.line(u.ln, d)
			}
			bandEnd = max(bandEnd, u.end)
			if float {
				p.inFloat--
			}
		}
		// What reached the bottom of them all does still.
		for m := range band {
			if u := &band[m]; u.b != nil && len(band) > 1 && u.bot >= end-0.6 && u.end < bandEnd && u.b.Replaced == nil {
				u.b.H += bandEnd - u.end
				p.note(u.b)
			}
		}
		base = bandEnd - end
		bandNew, bandOld = bandEnd, end
		i = j
	}
	if b.Marker != nil {
		p.markers(b.Marker, first)
	}
	if head != nil && p.head > 0 {
		for k := p.headOn + 1; k <= p.sheet(bandNew-1); k++ {
			p.heads = append(p.heads, repeat{head, k})
		}
	}
	p.head, p.headOn = outer, outerOn
	if len(us) > 0 && bandOld <= y0+h0+1 {
		b.H = max(h0, h0+base-dy)
	}
	if table {
		b.tg.h += b.H - h0
		p.spans(b)
	}
	grow := b.H - h0
	// What's positioned goes with what it's beside.
	inFlow(b, func(c *Box) {
		if !isAbs(c) || viewFixed(c) {
			return
		}
		d := dy
		for _, u := range us {
			if u.bot <= c.Y+0.5 {
				d = u.end - u.bot
			} else if u.top <= c.Y+0.5 {
				d = u.to - u.top
			}
		}
		if in := c.Style.Inset; in[0].IsAuto() && !in[2].IsAuto() && containingBlock(c) == b {
			d = dy + grow
		}
		if !in4(c) && containingBlock(c) == b && c.H >= h0-1 {
			d = dy // (it covers b)
		}
		g := p.frag(c, d)
		if containingBlock(c) == b && c.Y-d <= y0+1 && c.H-g >= h0-1 {
			c.H = max(c.H, b.H)
		}
	})
	return grow
}

// in4 says an absolutely positioned box's top and bottom are left auto.
func in4(c *Box) bool { return c.Style.Inset[0].IsAuto() && c.Style.Inset[2].IsAuto() }

// spans makes the cells of a table that span rows reach the last of them.
func (p *pager) spans(b *Box) {
	for _, c := range b.tg.cells {
		if r := c.row + c.rs - 1; c.rs > 1 && r < len(b.tg.rows) {
			if e := b.tg.rows[r]; e != nil && e.Y+e.H > c.b.Y {
				c.b.H = max(c.b.H, e.Y+e.H-c.b.Y)
				p.note(c.b)
			}
		}
	}
}

// line moves a line down by d; one too tall for a sheet is broken in the
// boxes on it. It gives how much taller it is.
func (p *pager) line(ln *Line, d float32) (grow float32) {
	ln.Y += d
	for i := range ln.Frags {
		f := &ln.Frags[i]
		f.Y += d
		f.Baseline += d
		if f.Kind == FragAtomic && f.Box != nil {
			g := p.frag(f.Box, d)
			f.H += g
			grow = max(grow, g)
		}
	}
	ln.H += grow
	p.bottom = max(p.bottom, ln.Y+ln.H)
	return grow
}

func (p *pager) markers(m *Box, d float32) {
	for _, ln := range m.Lines {
		p.line(ln, d)
	}
}

// moved moves b's own box down.
func (p *pager) moved(b *Box, d float32) {
	b.Y += d
	b.inked, b.farOK, b.viewOf = false, false, 0
}

// note says there's something as far down as b goes.
func (p *pager) note(b *Box) {
	b.inked, b.farOK = false, false
	if b.Node != nil && (b.Node.Tag == "html" || b.Node.Tag == "body") || b.Style != nil && b.Style.Hidden() {
		return
	}
	p.bottom = max(p.bottom, b.Y+b.H)
}

// moveAll moves b and all that's in it down.
func (p *pager) moveAll(b *Box, d float32) {
	p.moved(b, d)
	p.note(b)
	if b.cols != nil { // (what's in it shows further up)
		defer func(v float32) { p.bottom = v }(p.bottom)
	}
	for _, ln := range b.Lines {
		p.shiftLine(ln, d)
	}
	if b.Marker != nil {
		for _, ln := range b.Marker.Lines {
			p.shiftLine(ln, d)
		}
	}
	inFlow(b, func(c *Box) {
		if !viewFixed(c) {
			p.moveAll(c, d)
		}
	})
}

func (p *pager) shiftLine(ln *Line, d float32) {
	ln.Y += d
	for i := range ln.Frags {
		f := &ln.Frags[i]
		f.Y += d
		f.Baseline += d
		if f.Kind == FragAtomic && f.Box != nil {
			p.moveAll(f.Box, d)
		}
	}
	if !ln.Empty {
		p.bottom = max(p.bottom, ln.Y+ln.H)
	}
}

// PaintSheet draws sheet k at the top left of p.
func (pg *Page) PaintSheet(p *zp.Painter, k int, images PaintImages) {
	pd := pg.Paged
	pg.Paint(p, float32(k)*pd.H, images)
	for _, r := range pd.heads {
		if r.sheet != k {
			continue
		}
		p.Clip(0, 0, pd.W, r.b.H+1, 0, func() {
			w, h := p.Size()
			pt := &painter{p: p, t: canvasx.Of(p), pg: pg, sy: r.b.Y, dy: -r.b.Y, vw: w, vh: h, images: images, xf: identityH, canvas: pg.Canvas()}
			pt.seen = paintings.Add(1)
			pt.frame(r.b, func() { pt.atomic(r.b) })
		})
	}
}

// offSheet says something at y, h tall, is on another sheet than the one
// being drawn: none of it's drawn then, what reaches past it neither (its
// shadow, the tops of its letters).
func (pt *painter) offSheet(y, h float32) bool {
	pd := pt.pg.Paged
	return pd != nil && h > 0 && pt.xf == identityH && (y+pt.dy >= pd.H-0.5 || y+h+pt.dy <= 0.5)
}

// Link is where a link shows on a sheet, from its top left.
type Link struct {
	Sheet      int
	X, Y, W, H float32
	Node       *dom.Node
}

// Links are where ns show on the sheets.
func (pg *Page) Links(ns []*dom.Node) (out []Link) {
	h := pg.Paged.H
	for _, n := range ns {
		for _, r := range pg.linkRects(n) {
			for k := int(max(0, r[1]) / h); k < pg.Paged.Count && float32(k)*h < r[1]+r[3]; k++ {
				y0, y1 := max(r[1], float32(k)*h), min(r[1]+r[3], float32(k+1)*h)
				if y1-y0 >= 1 && r[2] >= 1 {
					out = append(out, Link{k, r[0], y0 - float32(k)*h, r[2], y1 - y0, n})
				}
			}
		}
	}
	return out
}

// linkRects are where a link's pieces are.
func (pg *Page) linkRects(n *dom.Node) (out [][4]float32) {
	for _, p := range pg.piecesOf(n) {
		out = append(out, [4]float32{p.x, p.y, p.w, p.h})
	}
	return out
}

// plainPrint says b's background and shadows are left out.
func (pt *painter) plainPrint(b *Box) bool {
	pd := pt.pg.Paged
	return pd != nil && !pd.Backgrounds && (b == nil || b.Style.SaidValue("print-color-adjust") != "exact")
}

// onWhite is text's colour c as it's printed without backgrounds: too
// light for paper, it's darkened (as Chrome does).
func onWhite(c style.Color) style.Color {
	d := func(v float32) float32 { return (1 - v) * (1 - v) }
	if d(c.R)+d(c.G)+d(c.B) > 1 {
		return c
	}
	v := max(c.R, c.G, c.B)
	m := max(0, (v-0.33)/v)
	return style.Color{R: c.R * m, G: c.G * m, B: c.B * m, A: c.A}
}

// printControl draws a form control as it stands, in its content box.
func (pt *painter) printControl(b *Box, x, y, w, h float32) {
	r, s := b.Replaced, b.Style
	label, on, known := r.Label, false, false
	if pt.pg.Field != nil && b.Node != nil {
		var t string
		if t, on, known = pt.pg.Field(b.Node); known && t != "" {
			label = t
			r = &Replaced{Control: r.Control}
		} else if b.Node.Tag == "input" && strings.EqualFold(b.Node.Attr("type"), "password") {
			label = strings.Repeat("•", len([]rune(label)))
		}
	}
	if !known && b.Node != nil {
		on = b.Node.HasAttr("checked")
	}
	c := s.Color
	if pt.plainPrint(b) {
		c = onWhite(c)
	}
	st := zp.TextStyle{Font: "sans-serif", Size: s.Font.Size, Bold: s.Font.Weight >= 600}
	if len(s.Font.Families) > 0 {
		st.Font = fontStyle(s.Font).Family
	}
	if r.Placeholder {
		c.A *= 0.55
	}
	st.Color = zc(c)
	_, lh := pt.p.MeasureText("X", st)
	switch r.Control {
	case "checkbox", "radio":
		rad, line := float32(2), zp.RGB(118, 118, 118)
		if r.Control == "radio" {
			rad = w / 2
		}
		pt.p.Box(x, y, w, h, zp.BoxStyle{Fill: zp.RGB(255, 255, 255), Border: line, BorderWidth: 1, Radius: [4]float32{rad, rad, rad, rad}})
		if ink := zp.RGB(20, 20, 20); on && r.Control == "radio" {
			q := w / 4
			pt.p.Box(x+q, y+q, w-2*q, h-2*q, zp.BoxStyle{Fill: ink, Radius: [4]float32{q, q, q, q}})
		} else if on {
			pt.p.Polyline([]float32{x + w*0.22, y + h*0.52, x + w*0.42, y + h*0.72, x + w*0.78, y + h*0.28}, max(1, w/8), ink)
		}
	case "textarea":
		pt.p.Clip(x, y, w, h, 0, func() {
			ty := y
			for _, para := range strings.Split(label, "\n") {
				line := ""
				for _, word := range strings.SplitAfter(para, " ") {
					if tw, _ := pt.p.MeasureText(line+strings.TrimRight(word, " "), st); tw > w && line != "" {
						pt.p.Text(x, ty, line, st)
						ty, line = ty+lh, ""
					}
					line += word
				}
				pt.p.Text(x, ty, line, st)
				ty += lh
			}
		})
	default:
		arrow := r.Control == "select"
		if arrow {
			label, _, _ = cut(label, "\x00")
		}
		if label == "" && !arrow {
			return
		}
		tw, _ := pt.p.MeasureText(label, st)
		tx := x
		if r.Control == "button" || s.TextAlign == "center" {
			tx = x + max(0, (w-tw)/2)
		} else if s.TextAlign == "right" || s.TextAlign == "end" {
			tx = x + max(0, w-tw)
		}
		pt.p.Clip(x, y, w, h, 0, func() {
			pt.p.Text(tx, y+(h-lh)/2, label, st)
			if arrow && w > 24 {
				ax, ay := x+w-12, y+h/2-1.5
				pt.p.Polyline([]float32{ax, ay, ax + 3.5, ay + 3.5, ax + 7, ay}, 1.2, st.Color)
			}
		})
	}
}

// printBox draws a field the page hasn't styled, which a window would
// show as its own: a plain box, and what's in it.
func (pt *painter) printBox(b *Box) bool {
	r := b.Replaced
	if r == nil || r.Control == "checkbox" || r.Control == "radio" {
		return false
	}
	st := zp.BoxStyle{Border: zp.RGB(118, 118, 118), BorderWidth: 1, Radius: [4]float32{3, 3, 3, 3}}
	if r.Control == "button" && !pt.plainPrint(b) {
		st.Fill = zp.RGB(239, 239, 239)
	}
	x, y, w, h := pt.snap(b.X, b.Y, b.W, b.H)
	pt.p.Box(x+pt.dx, y+pt.dy, w, h, st)
	pt.replaced(b)
	return true
}
