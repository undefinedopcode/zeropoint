package layout

import (
	"slices"

	xbidi "golang.org/x/text/unicode/bidi"

	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/bidi"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Text in both directions (CSS Writing Modes 2): the levels of an inline
// formatting context's content by the Unicode bidi algorithm, its text
// in pieces of one level each, and lines' pieces in display order. What's
// only left to right, as most is, has no levels (ifc.levels is nil) and
// none of this is done for it.

// needsBidi says whether any of the content goes right to left, or could.
func (it *ifc) needsBidi() bool {
	if s := it.root.Style; s.Direction == "rtl" || bidiStyle(s) != "normal" && s.UnicodeBidi != "isolate" && s.UnicodeBidi != "embed" {
		return true
	}
	for i := range it.items {
		if in := &it.items[i]; in.kind == itOpen && in.s.Direction == "rtl" {
			return true
		}
	}
	return slices.ContainsFunc(it.runes, bidi.RTL)
}

func bidiStyle(s *style.Style) string {
	if s.UnicodeBidi == "" {
		return "normal"
	}
	return s.UnicodeBidi
}

// controls are the formatting characters an inline box with style s
// stands for, at its start and its end.
func controls(s *style.Style) (open, close []rune) {
	rtl := s.Direction == "rtl"
	pick := func(l, r rune) rune {
		if rtl {
			return r
		}
		return l
	}
	switch bidiStyle(s) {
	case "embed":
		return []rune{pick(bidi.LRE, bidi.RLE)}, []rune{bidi.PDF}
	case "isolate":
		return []rune{pick(bidi.LRI, bidi.RLI)}, []rune{bidi.PDI}
	case "bidi-override":
		return []rune{pick(bidi.LRO, bidi.RLO)}, []rune{bidi.PDF}
	case "isolate-override":
		return []rune{bidi.FSI, pick(bidi.LRO, bidi.RLO)}, []rune{bidi.PDF, bidi.PDI}
	case "plaintext":
		return []rune{bidi.FSI}, []rune{bidi.PDI}
	}
	return nil, nil
}

// bidi finds the content's levels, and splits its text where they change,
// each piece shaped in its direction. Forced breaks end paragraphs, whose
// open boxes open again in the next.
func (l *Layout) bidi(it *ifc) {
	if !it.needsBidi() {
		return
	}
	rs := it.root.Style
	it.levels = make([]int8, len(it.runes))
	it.base = make([]int8, len(it.units))
	base := 0
	if rs.Direction == "rtl" {
		base = 1
	}
	kind := bidiStyle(rs)
	var text []rune
	var at []int32 // each character's rune, -1 for a control's, -2-i for item i's isolating one
	var open []*style.Style
	put := func(cs []rune) {
		for _, c := range cs {
			text, at = append(text, c), append(at, -1)
		}
	}
	start := func() {
		text, at = text[:0], at[:0]
		if kind == "bidi-override" || kind == "isolate-override" {
			if base == 1 {
				put([]rune{bidi.RLO})
			} else {
				put([]rune{bidi.LRO})
			}
		}
		for _, s := range open {
			o, _ := controls(s)
			put(o)
		}
	}
	from := 0
	end := func(u int) {
		if kind == "plaintext" {
			base = max(0, bidi.First(text))
		}
		lv, got := bidi.Levels(text, base)
		// L1: tabs, and the white space before them, go as the paragraph.
		reset := false
		for i := len(text) - 1; i >= 0; i-- {
			switch c := bidi.Class(text[i]); {
			case text[i] == '\t':
				reset = true
			case c != xbidi.WS && at[i] >= 0:
				reset = false
			}
			if reset {
				lv[i] = int8(got)
			}
		}
		for i, r := range at {
			if r >= 0 {
				it.levels[r] = lv[i]
			} else if r < -1 {
				it.items[-2-r].isol, it.items[-2-r].lv = true, lv[i]
			}
		}
		for ; from < u; from++ {
			it.base[from] = int8(got)
		}
	}
	start()
	for u, un := range it.units {
		in := &it.items[un.it]
		switch un.kind {
		case uRune:
			text, at = append(text, it.runes[un.r]), append(at, un.r)
		case uOpen:
			o, _ := controls(in.s)
			put(o)
			if len(o) > 0 && isolates(o[0]) {
				at[len(at)-len(o)] = -2 - un.it
			}
			open = append(open, in.s)
		case uClose:
			_, c := controls(in.s)
			put(c)
			if len(c) > 0 && isolates(c[len(c)-1]) {
				at[len(at)-1] = -2 - un.it
			}
			if len(open) > 0 {
				open = open[:len(open)-1]
			}
		case uRubyOpen:
			// (a ruby column is by itself, whatever's round it)
			iso := bidi.LRI
			if it.cols[in.pair].ruby.Style.Direction == "rtl" {
				iso = bidi.RLI
			}
			put([]rune{iso})
			at[len(at)-1] = -2 - un.it
		case uRubyClose:
			put([]rune{bidi.PDI})
			at[len(at)-1] = -2 - un.it
		case uBreak:
			end(u + 1)
			start()
		}
	}
	end(len(it.units))
	l.splitLevels(it)
}

// splitLevels splits text items where their runes' levels change, and
// shapes what wasn't in its direction.
func (l *Layout) splitLevels(it *ifc) {
	items := make([]item, 0, len(it.items)+4)
	moved := make([]int32, len(it.items)) // an item's (or its first piece's) new place
	for i := range it.items {
		in := it.items[i]
		moved[i] = int32(len(items))
		switch in.kind {
		case itClose:
			in.pair = int(moved[in.pair])
		case itAtomic:
			in.rtl = it.levels[in.from]%2 == 1
		}
		if in.kind != itText {
			if in.kind == itAtomic {
				it.ritem[in.from] = moved[i]
			}
			items = append(items, in)
			continue
		}
		for a := in.from; a < in.to; {
			b := a + 1
			for b < in.to && it.levels[b] == it.levels[a] {
				b++
			}
			p := in
			p.from, p.to = a, b
			p.rtl = it.levels[a]%2 == 1
			for r := a; r < b; r++ {
				it.ritem[r] = int32(len(items))
			}
			items = append(items, p)
			a = b
		}
	}
	for i := range it.units {
		u := &it.units[i]
		if u.kind == uRune {
			u.it = it.ritem[u.r]
		} else {
			u.it = moved[u.it]
		}
	}
	it.items = items
}

// dirOf is the direction to shape an item's text in.
func (it *ifc) dirOf(in *item) text.Dir {
	switch {
	case it.levels == nil:
		return text.DirAuto
	case in.rtl:
		return text.DirRTL
	}
	return text.DirLTR
}

// invisible says whether r is a character that only directs others' order:
// it has no width, no glyph and no spacing.
func invisible(r rune) bool {
	switch {
	case r < 0x61c:
		return false
	case r == 0x61c, r == 0x200e, r == 0x200f, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
		return true
	}
	return false
}

// onlyControls says whether runes a to b are all invisible.
func (it *ifc) onlyControls(a, b int) bool {
	for _, r := range it.runes[a:b] {
		if !invisible(r) {
			return false
		}
	}
	return true
}

func isolates(r rune) bool { return r >= 0x2066 && r <= 0x2069 }

// boxSeg is a piece of an inline box on a line in display order: where
// it is, and whether its left and right edges are there.
type boxSeg struct {
	box         int
	x0, x1      float32
	left, right bool
}

// bidiLine places a line's pieces in display order from x: it sets their
// x, and returns the pieces its inline boxes are in (a box whose text
// isn't together is in several). perSpace is each of the line's gaps, which
// are after the runes gaps says.
func (l *Layout) bidiLine(it *ifc, lr lineRange, pieces []linePiece, boxes []lbox, x, perSpace float32, gaps []uint8, notes []rubySpot) []boxSeg {
	base, begin := it.base[lr.from], x
	// What each box has on the line: its start and end, and content.
	n := len(boxes)
	starts, ends, full := make([]bool, n), make([]bool, n), make([]bool, n)
	parentOf := func(p *linePiece) int {
		if p.kind == FragAtomic {
			return boxes[p.box].parent
		}
		return p.box
	}
	for i := range pieces {
		switch p := &pieces[i]; {
		case p.oof:
		case p.kind == FragBox && p.close:
			ends[p.box] = true
		case p.kind == FragBox:
			starts[p.box] = true
		case p.kind == FragText && it.onlyControls(p.a, p.b):
			p.x = x // (nothing to place)
		default:
			for b := parentOf(p); b > 0 && !full[b]; b = boxes[b].parent {
				full[b] = true
			}
		}
	}
	type leaf struct {
		piece int // -1: an empty box; -2: an isolate's edge
		box   int // what it's in
		w     float32
		x     float32 // where it goes
	}
	var leaves []leaf
	var lv []int8
	add := func(f leaf, level int8) { leaves, lv = append(leaves, f), append(lv, level) }
	near := func() int8 { // (what holds nothing goes with what's before it)
		if len(lv) > 0 {
			return lv[len(lv)-1]
		}
		return base
	}
	empty := func(b int) {
		// (an empty box in an empty box: only the innermost is a leaf)
		if full[b] {
			return
		}
		add(leaf{piece: -1, box: b}, near())
		for ; b > 0 && !full[b]; b = boxes[b].parent {
			full[b] = true
		}
	}
	// Each ruby column's leaves, from the one its annotation's at.
	cols := make([][2]int, len(notes))
	inside := func(sp *rubySpot) int8 { // the level of what's in a column
		c := &it.cols[sp.col]
		lv := it.items[it.units[c.open].it].lv + 1
		if (c.ruby.Style.Direction == "rtl") != (lv%2 == 1) {
			lv++
		}
		return lv
	}
	closed := func(at int) { // the columns that end before piece at do
		for k := len(notes) - 1; k >= 0; k-- {
			if sp := &notes[k]; sp.end == at {
				add(leaf{piece: -1, box: boxes[pieces[sp.start].box].parent, w: sp.out}, inside(sp))
				add(leaf{piece: -2}, it.items[it.units[it.cols[sp.col].open].it].lv)
				cols[k][1] = len(leaves)
			} else if at == len(pieces) && sp.end < 0 {
				cols[k][1] = len(leaves) // (it goes on)
			}
		}
	}
	for i := range pieces {
		closed(i)
		p := &pieces[i]
		switch {
		case p.oof:
		case p.kind == FragAtomic && boxes[p.box].note:
			// (its column's start, and the room there)
			for k := range notes {
				if notes[k].start == i && notes[k].col == boxes[p.box].col {
					cols[k][0] = len(leaves)
					add(leaf{piece: -2}, it.items[p.item].lv)
					add(leaf{piece: i, box: parentOf(p), w: notes[k].in}, inside(&notes[k]))
				}
			}
		case p.kind == FragBox:
			if p.close {
				empty(p.box)
			}
			if in := &it.items[p.item]; in.isol {
				add(leaf{piece: -2}, in.lv)
			}
		case p.kind == FragText && it.onlyControls(p.a, p.b):
			for r := p.a; r < p.b; r++ {
				if isolates(it.runes[r]) {
					add(leaf{piece: -2}, it.levels[r])
				}
			}
		default:
			w := p.w
			if p.kind == FragText && perSpace > 0 {
				for r := p.a; r < p.b; r++ {
					w += perSpace * float32(gaps[r-it.firstRune(lr)])
				}
			}
			k := it.items[p.item].from
			if p.kind == FragText {
				k = p.a
			}
			level := base
			if k < len(it.levels) && !(p.kind == FragText && p.trail) { // (ruby's columns may be all there is)
				level = it.levels[k]
			}
			add(leaf{piece: i, box: parentOf(p), w: w}, level)
		}
	}
	closed(len(pieces))
	for b := n - 1; b > 0; b-- { // (open at the line's end, with nothing on it)
		if !boxes[b].atomic {
			empty(b)
		}
	}

	// (Isolates' edges take part in the ordering, keeping what's on their
	// sides apart, but take no place.)
	order := slices.DeleteFunc(bidi.Order(lv), func(k int) bool { return leaves[k].piece == -2 })
	first, last := make([]int, n), make([]int, n)
	for b := range first {
		first[b] = -1
	}
	in := func(leafBox, b int) bool {
		for ; leafBox > 0; leafBox = boxes[leafBox].parent {
			if leafBox == b {
				return true
			}
		}
		return false
	}
	for v, k := range order {
		for b := leaves[k].box; b > 0; b = boxes[b].parent {
			if first[b] < 0 {
				first[b] = v
			}
			last[b] = v
		}
	}
	edges := func(b int) (left, right bool) {
		if boxes[b].s.Direction == "rtl" {
			return ends[b], starts[b]
		}
		return starts[b], ends[b]
	}
	var segs []boxSeg
	cur := make([]int, n) // a box's segment that's open, by its index + 1
	var chain []int
	for v, k := range order {
		f := &leaves[k]
		chain = chain[:0]
		for b := f.box; b > 0; b = boxes[b].parent {
			chain = append(chain, b)
		}
		for _, b := range slices.Backward(chain) {
			box := it.items[boxes[b].item].box
			if cur[b] == 0 {
				segs = append(segs, boxSeg{box: b, x0: x})
				cur[b] = len(segs)
			}
			if left, _ := edges(b); left && first[b] == v {
				cut := box.NoStart
				if boxes[b].s.Direction == "rtl" {
					cut = box.NoEnd
				}
				if !cut {
					sg := &segs[cur[b]-1]
					sg.left, sg.x0 = true, x+box.M[3]
					x += box.M[3] + box.B[3] + box.P[3]
				}
			}
		}
		f.x = x
		if f.piece >= 0 {
			pieces[f.piece].x = x
			pieces[f.piece].vw = f.w
		}
		x += f.w
		next := 0
		if v+1 < len(order) {
			next = leaves[order[v+1]].box
		}
		for _, b := range chain {
			box := it.items[boxes[b].item].box
			sg := &segs[cur[b]-1]
			sg.x1 = x
			if _, right := edges(b); right && last[b] == v {
				cut := box.NoEnd
				if boxes[b].s.Direction == "rtl" {
					cut = box.NoStart
				}
				if !cut {
					x += box.M[1] + box.B[1] + box.P[1]
					sg.right, sg.x1 = true, x-box.M[1]
				}
			}
			if !in(next, b) {
				cur[b] = 0
			}
		}
	}
	for k := range notes {
		sp := &notes[k]
		x0, x1 := float32(1e9), float32(-1e9)
		for i := cols[k][0]; i < cols[k][1]; i++ {
			if f := &leaves[i]; f.piece != -2 {
				x0, x1 = min(x0, f.x), max(x1, f.x+f.w)
			}
		}
		if x0 > x1 {
			x0, x1 = x, x
		}
		if sp.end >= 0 { // (from the end that's on the left, which may hang)
			if inside(sp)%2 == 1 {
				x0 = leaves[cols[k][1]-2].x - sp.past
			} else {
				x0 = leaves[cols[k][0]+1].x - sp.over
			}
		}
		if sp.end >= 0 {
			pieces[sp.start].x = x0
		}
		if sp.x0 = x0; sp.w == 0 {
			sp.w = x1 - x0
		}
	}
	// Where what's out of the flow would have been: after what's before
	// it, in the direction there (that of what's on both sides, or the
	// paragraph's).
	flow := func(p *linePiece) bool { return !p.oof && (p.kind == FragText || p.kind == FragAtomic) }
	odd := func(p *linePiece) bool { return it.levels[max(p.a, it.items[p.item].from)]%2 == 1 }
	var prev *linePiece
	for i := range pieces {
		p := &pieces[i]
		if flow(p) {
			prev = p
			continue
		}
		if !p.oof {
			continue
		}
		var next *linePiece
		for k := i + 1; k < len(pieces) && next == nil; k++ {
			if flow(&pieces[k]) {
				next = &pieces[k]
			}
		}
		p.rtl = base%2 == 1
		if prev != nil && next != nil && odd(prev) == odd(next) {
			p.rtl = odd(prev)
		}
		switch {
		case prev != nil && odd(prev) == p.rtl:
			p.x = prev.x
			if !p.rtl {
				p.x += prev.vw
			}
		case next != nil && odd(next) == p.rtl:
			p.x = next.x
			if p.rtl {
				p.x += next.vw
			}
		case p.rtl == (prev != nil): // (the line's left end)
			p.x = begin
		default:
			p.x = x
		}
	}
	return segs
}
