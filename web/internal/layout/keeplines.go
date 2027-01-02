package layout

import "fmt"

// Lines kept from layout to layout (Memo): a paragraph whose signature
// and width are as they were, with no floats beside it, has the lines it
// had. Shaping, breaking and building lines is most of a layout, and most
// of what a script changes isn't most of the page's text.

type lineKey struct {
	sig uint64
	w   float32
}

// keptLines are a block's lines as they were built, before they were
// placed or cut short.
type keptLines struct {
	lines []Line // their Frags' Boxes are nil: boxes says which they are
	boxes []int32
	kids  int // how many inlineKids it had
	h     float32
	atoms []keptAtom
	outs  []keptOut
	// above is the room there was above emphasis marks on the first line
	// (-1: it hasn't any).
	above float32
	reach float32 // how far down no float may be: h, and a line more
}

// keptAtom is an atomic inline in the lines (kid i), as big as it was.
type keptAtom struct {
	i          int32
	w, h, base float32
	m          [4]float32
}

// keptOut is an out-of-flow box in the lines (kid i), and where its
// static position was.
type keptOut struct {
	i, line int32
	x       float32
	below   bool
	align   float32
}

func atomState(i int, b *Box) keptAtom {
	return keptAtom{int32(i), b.W, b.H, b.lineBase(), b.M}
}

// inlineKids are the boxes in b's lines, in order, appended to out: the
// same ones for the same signature.
func inlineKids(b *Box, out []*Box) []*Box {
	for _, c := range b.Children {
		out = append(out, c)
		if c.Kind == Inline {
			out = inlineKids(c, out)
		}
	}
	return out
}

// lineKeyOf is what b's lines are kept by at a width; false if they
// aren't kept.
func (l *Layout) lineKeyOf(b *Box, w float32) (lineKey, bool) {
	// (turned text has styles its signature doesn't know)
	return lineKey{b.sig, w}, l.signed && b.sig != 0 && !l.turned && finite(w)
}

// clear says whether no float is beside y to y+h, within l to r.
func (fs *floats) clear(y, h, l, r float32) bool {
	if fs == nil || len(fs.list) == 0 {
		return true
	}
	x0, x1 := fs.lineBand(y, h, l, r)
	return h > 0 && x0 == l && x1 == r
}

// reuseLines gives b the lines it had, if they're kept and still right,
// and returns their height.
func (l *Layout) reuseLines(k lineKey, b *Box, ownH float32, fc *floats, cx, cy float32) (float32, bool) {
	kl := l.Memo.keptLines(k)
	if kl == nil || !fc.clear(cy, kl.reach, cx, cx+k.w) || kl.above >= 0 && kl.above != roomOver(b) {
		return 0, false
	}
	kids := inlineKids(b, l.lnKids[:0])
	l.lnKids = kids[:0]
	if len(kids) != kl.kids {
		return 0, false
	}
	if len(kl.atoms) > 0 {
		kids = append([]*Box(nil), kids...) // (they've lines of their own to lay out)
	}
	for _, a := range kl.atoms {
		// What's in them is laid out as ever; their sizes are the lines'.
		c := kids[a.i]
		l.atomic(c, k.w, ownH)
		if atomState(int(a.i), c) != a {
			return 0, false
		}
	}
	n := 0
	for i := range kl.lines {
		n += len(kl.lines[i].Frags)
	}
	lines, frags := make([]Line, len(kl.lines)), make([]Frag, 0, n)
	b.Lines = make([]*Line, len(lines))
	for i := range lines {
		lines[i] = kl.lines[i]
		at := len(frags)
		frags = append(frags, kl.lines[i].Frags...)
		lines[i].Frags = frags[at:len(frags):len(frags)]
		b.Lines[i] = &lines[i]
	}
	for i, j := range kl.boxes {
		frags[i].Box = kids[j]
		if frags[i].Kind == FragBox {
			edges(kids[j], k.w)
		}
	}
	for _, o := range kl.outs {
		c := kids[o.i]
		c.staticLine, c.lineX, c.staticBelow = b.Lines[o.line], o.x, o.below
		c.staticAlign, c.staticSpace, c.staticSafe, c.lineAlign = [2]float32{o.align}, [2]float32{}, [2]uint8{}, o.align
	}
	l.Memo.lineHits++
	return kl.h, true
}

// keepLines keeps b's lines, h high in all, just built.
func (l *Layout) keepLines(k lineKey, b *Box, h float32, fc *floats, cx, cy float32) {
	kl := &keptLines{h: h, above: -1, reach: h + l.metrics(b.Style).lineHeight(b.Style)}
	if !fc.clear(cy, kl.reach, cx, cx+k.w) {
		return
	}
	if len(b.Lines) > 0 && b.Lines[0].room.over > 0 {
		kl.above = roomOver(b)
	}
	kids := inlineKids(b, l.lnKids[:0])
	l.lnKids = kids[:0]
	at := make(map[*Box]int32, len(kids))
	for i, c := range kids {
		at[c] = int32(i)
		switch c.Kind {
		case Atomic:
			kl.atoms = append(kl.atoms, atomState(i, c))
		case Block:
			if isFloat(c) {
				return
			}
			line := -1
			for j, ln := range b.Lines {
				if ln == c.staticLine {
					line = j
				}
			}
			if line < 0 {
				return
			}
			kl.outs = append(kl.outs, keptOut{int32(i), int32(line), c.lineX, c.staticBelow, c.lineAlign})
		}
	}
	kl.kids = len(kids)
	n := 0
	for _, ln := range b.Lines {
		n += len(ln.Frags)
	}
	frags := make([]Frag, 0, n)
	kl.lines, kl.boxes = make([]Line, len(b.Lines)), make([]int32, 0, n)
	for i, ln := range b.Lines {
		kl.lines[i] = *ln
		from := len(frags)
		for _, f := range ln.Frags {
			j, ok := at[f.Box]
			if !ok {
				return
			}
			f.Box = nil // (it would hold on to the tree)
			frags, kl.boxes = append(frags, f), append(kl.boxes, j)
		}
		kl.lines[i].Frags = frags[from:]
	}
	l.Memo.lines[k] = kl
}

// keptLines are what's kept by k, or nil.
func (m *Memo) keptLines(k lineKey) *keptLines {
	kl := m.lines[k]
	if kl == nil {
		if kl = m.oldLines[k]; kl != nil {
			m.lines[k] = kl
		} else if o := m.over; o != nil {
			if kl = o.lines[k]; kl == nil {
				kl = o.oldLines[k]
			}
			if kl != nil {
				m.lines[k] = kl
			}
		}
	}
	return kl
}

// checkLines compares lines kept with ones just built (Check); glyphs
// says whether the ones built have theirs.
func checkLines(b *Box, kept, now []*Line, glyphs bool) {
	if s := linesDiffer(kept, now, glyphs); s != "" {
		mismatch("lines", b, s, "")
	}
}

func linesDiffer(a, b []*Line, glyphs bool) string {
	if len(a) != len(b) {
		return fmt.Sprintf("%d lines, not %d", len(a), len(b))
	}
	for i := range a {
		x, y := *a[i], *b[i]
		fx, fy := x.Frags, y.Frags
		x.Frags, y.Frags = nil, nil
		if fmt.Sprint(x) != fmt.Sprint(y) || len(fx) != len(fy) {
			return fmt.Sprintf("line %d: %+v (%d), not %+v (%d)", i, x, len(fx), y, len(fy))
		}
		for j := range fx {
			p, q := fx[j], fy[j]
			if p.Box != q.Box || p.Kind != q.Kind || p.X != q.X || p.Y != q.Y || p.W != q.W || p.H != q.H || p.Baseline != q.Baseline ||
				p.Start != q.Start || p.End != q.End || p.RTL != q.RTL || p.Ascent != q.Ascent || p.Metrics != q.Metrics {
				return fmt.Sprintf("line %d, piece %d: %+v, not %+v", i, j, p, q)
			}
			if glyphs && (p.Text != q.Text || p.SrcEnd != q.SrcEnd || p.C0 != q.C0 || fmt.Sprint(p.Src) != fmt.Sprint(q.Src) || !sameGlyphs(p, q)) {
				return fmt.Sprintf("line %d, piece %d: %q, not %q", i, j, p.Text, q.Text)
			}
		}
	}
	return ""
}

func sameGlyphs(p, q Frag) bool {
	if len(p.Glyphs) != len(q.Glyphs) {
		return false
	}
	for i := range p.Glyphs {
		if p.Glyphs[i] != q.Glyphs[i] {
			return false
		}
	}
	return true
}
