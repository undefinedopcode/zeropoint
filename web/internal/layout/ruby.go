package layout

import (
	"unicode"

	"github.com/go-text/typesetting/font"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Ruby: annotations (<rt>) over what they're for, or under it. A base and
// its annotation make a column as wide as the wider of them; the other is
// spread out in it (ruby-align). An annotation wider than its base hangs
// over the text beside it a little. The base is in its line as any text is;
// the annotation is a box of its own there that takes no room in it, but
// which its line, as with emphasis marks, is kept clear of others for.

// rubyCol is a column of an ifc's.
type rubyCol struct {
	ruby, note  *Box
	open, close int // its units
	from, to    int // the base's runes
	// lead and trail are what's added at the base's ends, where that isn't
	// in with its text.
	lead, trail float32
	hs, he      float32 // how far it hangs over what's before and after it
	// loose: it's wider than its lines are, and is broken as its base may
	// be, the annotation's lines over the base's.
	loose bool
	lines int // how many of them it's on so far
}

// filled is what's added to an ifc's runes for them to fill a column.
type filled struct {
	after map[int]float32 // the room after each
	lead  map[int]float32 // and before
}

// rubySpot is where a column's annotation goes on a line it's on: how far
// its baseline is below the line's top, and what of the base's there.
type rubySpot struct {
	col   int
	y     float32
	x0, w float32
	// start and end are the line's pieces it's over, once it's closed on
	// it; in and out the room its column has before and after its base
	// there, less what hangs over what's beside it, over and past.
	start, end          int
	in, out, over, past float32
}

// addRuby adds what's in ruby box c to it, in columns (add adds a box).
func (it *ifc) addRuby(c *Box, add func(*Box)) {
	kids := c.Children
	for i := 0; i < len(kids); {
		j := i
		for j < len(kids) && !kids[j].note {
			j++
		}
		if j == len(kids) {
			// (white space after the last annotation isn't anything)
			if i > 0 && blank(kids[i:]) {
				return
			}
			for _, k := range kids[i:] {
				add(k)
			}
			return
		}
		n, note := len(it.cols), kids[j]
		it.cols = append(it.cols, rubyCol{ruby: c, note: note, open: len(it.units), from: len(it.runes)})
		it.items = append(it.items, item{kind: itRuby, box: note, s: note.Style, pair: n})
		at := int32(len(it.items) - 1)
		it.units = append(it.units, unit{kind: uRubyOpen, it: at})
		for _, k := range kids[i:j] {
			add(k)
		}
		it.cols[n].close, it.cols[n].to = len(it.units), len(it.runes)
		it.units = append(it.units, unit{kind: uRubyClose, it: at})
		i = j + 1
	}
}

// blank says whether boxes hold nothing but collapsible white space.
func blank(bs []*Box) bool {
	for _, b := range bs {
		if b.Kind != Text || b.Style.PreservesSpaces() {
			return false
		}
		for _, r := range b.Text {
			if !isSpace(r) {
				return false
			}
		}
	}
	return true
}

// colAt is the column unit u opens or closes.
func (it *ifc) colAt(u int) *rubyCol { return &it.cols[it.items[it.units[u].it].pair] }

// inCol says whether runes i-1 and i are in one column, which isn't to be
// broken.
func (it *ifc) inCol(i int) bool {
	for k := range it.cols {
		if c := &it.cols[k]; !c.loose && c.from < i && i < c.to {
			return true
		}
	}
	return false
}

// rubies sizes it's columns, for lines w wide (w < 0: to measure it, as
// narrow as it goes or not), and lays out their annotations.
func (l *Layout) rubies(it *ifc, w, cbH float32, narrow bool) {
	if len(it.cols) == 0 {
		return
	}
	it.spread = filled{after: map[int]float32{}, lead: map[int]float32{}}
	for i := len(it.cols) - 1; i >= 0; i-- { // (those in others first)
		c := &it.cols[i]
		c.lead, c.trail, c.hs, c.he, c.loose, c.lines = 0, 0, 0, 0, false, 0
		var nit *ifc
		if l.inlineContent(c.note) {
			nit = l.ifcOf(c.note, false)
			if len(nit.cols) == 0 {
				nit.spread = filled{}
			}
		}
		nmin, nw := l.contribution(c.note)
		var bw float32
		for u := c.open + 1; u < c.close; u++ {
			bw += it.width(u, bw)
		}
		wide := max(bw, nw)
		if narrow && it.breaks(c, -1) || w >= 0 && wide > w+eps && nmin <= w+eps && it.breaks(c, w) {
			c.loose = true
			if w >= 0 {
				l.atomic(c.note, w, cbH)
				noteLines(c.note, l.metrics(c.note.Style))
			}
			continue
		}
		align := c.ruby.Style.SaidValue("ruby-align")
		if d := wide - bw; d > 0 {
			lead, trail := it.spread.fill(it, c.open+1, c.close, d, align)
			c.lead, c.trail = lead.out, trail.out
			most := c.note.Style.Font.Size / 2
			if c.close == c.open+1 {
				most = 0 // (it's over nothing)
			}
			c.hs = min(most, lead.all, it.beside(c, -1))
			c.he = min(most, trail.all, it.beside(c, 1))
		}
		if w < 0 {
			continue
		}
		if d := wide - nw; d > 0 && nit != nil && len(nit.cols) == 0 {
			nit.spread = filled{after: map[int]float32{}, lead: map[int]float32{}}
			nit.spread.fill(nit, 0, len(nit.units), d, align)
		}
		edges(c.note, w)
		n := c.note
		n.forced = &[2]float32{max(0, wide-n.M[1]-n.M[3]-n.B[1]-n.B[3]-n.P[1]-n.P[3]), -1}
		l.block(n, wide, cbH, false, nil, 0, 0)
		n.forced = nil
		n.rel[0], n.rel[1] = relOffset(n, w, cbH)
		noteLines(n, l.metrics(n.Style))
	}
}

// noteLines makes annotation b, on one line, as high as its font's text is,
// not its line.
func noteLines(b *Box, m lm) {
	if len(b.Lines) == 0 || b.Lines[0].Empty {
		return
	}
	b.unplace() // (it may be as an earlier layout left it)
	top := b.B[0] + b.P[0]
	d := top + m.a - (b.Lines[0].Y + b.Lines[0].Baseline)
	for _, ln := range b.Lines {
		ln.Y += d
	}
	b.Baseline, b.LastBaseline = top+m.a, top+m.a
	last := b.Lines[len(b.Lines)-1]
	b.H = last.Y + last.Baseline + m.d + b.P[2] + b.B[2]
}

// breaks says whether c's base has somewhere to break, and what's between
// such places fits in lines w wide (-1: any).
func (it *ifc) breaks(c *rubyCol, w float32) bool {
	was := c.loose
	c.loose = true
	defer func() { c.loose = was }()
	some, x := false, float32(0)
	for u := c.open + 1; u < c.close; u++ {
		if un := it.units[u]; un.kind == uRune {
			in := &it.items[un.it]
			if int(un.r) > c.from && (it.canBreak(int(un.r)) || in.any && w >= 0 || in.anyMC && w < 0) {
				some, x = true, 0
			}
			if it.isHangSpace(u) {
				continue
			}
		}
		if x += it.width(u, x); w >= 0 && x > w+eps {
			return false
		}
	}
	return some
}

// beside is how far column c may hang over the text before it (way -1) or
// after it (1): half of it, if it isn't larger than the base.
func (it *ifc) beside(c *rubyCol, way int) float32 {
	switch c.ruby.Style.SaidValue("ruby-overhang") {
	case "none":
		return 0
	case "spaces":
		defer func(was bool) { it.onlySpaces = was }(it.onlySpaces)
		it.onlySpaces = true
	}
	u := c.open - 1
	if way > 0 {
		u = c.close + 1
	}
	for ; u >= 0 && u < len(it.units); u += way {
		switch it.units[u].kind {
		case uOpen, uClose:
			if it.items[it.units[u].it].edge != 0 {
				return 0
			}
			continue
		case uRune:
		default:
			return 0
		}
		in := &it.items[it.units[u].it]
		if in.kind != itText || in.s.Font.Size > c.ruby.Style.Font.Size {
			return 0
		}
		if it.onlySpaces && !unicode.IsSpace(it.runes[it.units[u].r]) {
			return 0
		}
		var w float32
		for ; u >= 0 && u < len(it.units) && it.units[u].kind == uRune && &it.items[it.units[u].it] == in; u += way {
			w += it.width(u, 0)
		}
		return w / 2
	}
	return 0
}

// ends is what's added at an end of a column: all, and what of it is
// outside its text.
type ends struct{ all, out float32 }

// fill spreads units from to to of it over d more than they take.
func (sp *filled) fill(it *ifc, from, to int, d float32, align string) (lead, trail ends) {
	first, last := -1, -1 // the ends' units that are runes
	var gaps []int        // the runes there may be more room after
	for u := from; u < to; u++ {
		if it.units[u].kind != uRune {
			continue
		}
		r := int(it.units[u].r)
		if first < 0 {
			first = r
		} else if p := last; it.items[it.ritem[p]].kind == itText && it.items[it.ritem[r]].kind == itText && !unicode.Is(unicode.M, it.runes[r]) &&
			(it.runes[p] == ' ' || noInk(it.runes[p]) || noInk(it.runes[r])) {
			if it.runes[p] == ' ' || noInk(it.runes[p]) {
				gaps = append(gaps, p)
			} else {
				gaps = append(gaps, -r) // (it's the ideograph's)
			}
		}
		last = r
	}
	var each float32
	switch n := float32(len(gaps)); {
	case align == "start":
		trail.all = d
	case align == "center" || n == 0:
		lead.all, trail.all = d/2, d/2
	case align == "space-between":
		each = d / n
	default:
		each = d / (n + 1)
		lead.all, trail.all = each/2, each/2
	}
	for _, r := range gaps {
		if r < 0 {
			sp.lead[-r] += each
		} else {
			sp.after[r] += each
		}
	}
	text := func(r int) bool {
		return r >= 0 && it.items[it.ritem[r]].kind == itText && !it.items[it.ritem[r]].rtl
	}
	if text(first) {
		sp.lead[first] += lead.all
	} else {
		lead.out = lead.all
	}
	if text(last) {
		sp.after[last] += trail.all
	} else {
		trail.out = trail.all
	}
	return lead, trail
}

// hangEnd is how far what ends before unit u of a line from from hangs
// past where it ends: at a line's end it doesn't.
// (A soft hyphen shows there, though.)
func (it *ifc) hangEnd(from, u int) float32 {
	if r := it.softEnd(from, u); r >= 0 {
		return it.items[it.ritem[r]].hyphen.Width
	}
	if len(it.cols) == 0 {
		return 0
	}
	for u--; u >= from; u-- {
		switch it.units[u].kind {
		case uClose:
			continue
		case uRubyClose:
			return it.colAt(u).he
		}
		return 0
	}
	return 0
}

// emsOf are how far above and below its baseline the em boxes of a text
// item's fonts reach, those its runes from to to are in.
func (l *Layout) emsOf(in *item, from, to int) (up, down float32) {
	if in.line == nil {
		return 0, 0
	}
	if in.ems == nil {
		in.ems = []tallRun{}
		var face *font.Face
		for i := range in.line.Glyphs {
			g := &in.line.Glyphs[i]
			if g.Face == nil || g.Cluster < 0 {
				continue
			}
			n := len(in.ems) - 1
			if g.Face != face {
				face = g.Face
				a, d, _ := l.Text.FaceBox(face, g.Size())
				ea, ed := l.Text.FaceEm(face, g.Size())
				r := tallRun{from: g.Cluster, to: g.Cluster + 1, up: min(round(a), upTo(ea)), down: min(round(d), upTo(ed))}
				if in.s.Standing != "" {
					r.up, r.down = g.Size()/2, g.Size()/2
				}
				in.ems = append(in.ems, r)
				continue
			}
			in.ems[n].from, in.ems[n].to = min(in.ems[n].from, g.Cluster), max(in.ems[n].to, g.Cluster+1)
		}
	}
	for _, r := range in.ems {
		if r.from < to && r.to > from {
			up, down = max(up, r.up), max(down, r.down)
		}
	}
	return up, down
}

// noteEms are those of annotation b's text, with b's own edges.
func (l *Layout) noteEms(b *Box) (up, down float32) {
	if b.ifc != nil {
		for i := range b.ifc.items {
			if in := &b.ifc.items[i]; in.kind == itText {
				a, z := in.from, in.to
				for a < z && b.ifc.runes[a] == ' ' {
					a++
				}
				for z > a && b.ifc.runes[z-1] == ' ' {
					z--
				}
				u, d := l.emsOf(in, a-in.from, z-in.from)
				up, down = max(up, u), max(down, d)
			} else if in.kind == itAtomic && len(b.Lines) > 0 {
				ln := b.Lines[0]
				up, down = max(up, ln.Baseline), max(down, ln.H-ln.Baseline)
			}
		}
	}
	m := l.metrics(b.Style)
	if v := b.B[0] + b.P[0]; v > 0 {
		up = m.a + v
	}
	if v := b.B[2] + b.P[2]; v > 0 {
		down = m.d + v
	}
	return up + b.M[0], down + b.M[2]
}

// placeNotes puts the annotations on a line over their bases, or under
// them: notes are the boxes of the columns on it, pieces what's on it.
func (l *Layout) placeNotes(it *ifc, boxes []lbox, pieces []linePiece) {
	for bi := len(boxes) - 1; bi > 0; bi-- { // (those in others first)
		n := &boxes[bi]
		if !n.note {
			continue
		}
		c := &it.cols[n.col]
		up, down, any := float32(0), float32(0), false
		reach := func(u, d float32) {
			if !any {
				up, down, any = u, d, true
			}
			up, down = max(up, u), max(down, d)
		}
		for i := range pieces {
			p := &pieces[i]
			switch {
			case p.oof:
			case p.kind == FragText && p.a >= c.from && p.b <= c.to:
				in, bx := &it.items[p.item], &boxes[p.box]
				u, d := l.emsOf(in, p.a-in.from, p.b-in.from)
				reach(u-bx.shift, d+bx.shift)
			case p.kind == FragAtomic && !boxes[p.box].note && it.items[p.item].from >= c.from && it.items[p.item].to <= c.to:
				bx := &boxes[p.box]
				reach(-bx.shift-bx.top, bx.shift+bx.bot)
			}
		}
		for j := bi + 1; j < len(boxes); j++ {
			if in := &boxes[j]; in.note && in.col > n.col && it.cols[in.col].open > c.open && it.cols[in.col].close < c.close {
				reach(in.up-in.shift, in.down+in.shift)
			}
		}
		if !any {
			p := &boxes[n.parent]
			reach(p.m.a-p.shift, p.m.d+p.shift)
		}
		nu, nd := l.noteEms(c.note)
		if c.ruby.Style.SaidValue("ruby-position") == "under" {
			n.shift = down + nu
		} else {
			n.shift = -(up + nd)
		}
		n.up, n.down = nu, nd
	}
}

// placeLoose puts the lines of annotations that are broken over those of
// their bases (b's lines, just made).
func (l *Layout) placeLoose(it *ifc, lines []*Line) {
	type at struct {
		n    int
		y, x float32
	}
	first := map[int]*at{}
	for _, ln := range lines {
		for _, sp := range ln.notes {
			c := &it.cols[sp.col]
			if !c.loose {
				continue
			}
			y, x := ln.Y+sp.y, ln.X+sp.x0
			a := first[sp.col]
			if a == nil {
				a = &at{y: y, x: x}
				first[sp.col] = a
			}
			if ls := c.note.Lines; a.n < len(ls) {
				nl := ls[a.n]
				var w float32
				for _, f := range nl.Frags {
					w = max(w, f.X+f.W)
				}
				nl.Y = ls[0].Y + ls[0].Baseline + y - a.y - nl.Baseline
				nl.X = x - a.x + max(0, sp.w-w)/2
				c.note.H = nl.Y + nl.Baseline + l.metrics(c.note.Style).d + c.note.P[2] + c.note.B[2]
			}
			a.n++
		}
	}
}

// rubyBox says whether b is a <ruby>'s inline box.
func rubyBox(b *Box) bool {
	return b.Kind == Inline && b.Style != nil && b.Style.Display.Kind == style.DisplayRuby
}
