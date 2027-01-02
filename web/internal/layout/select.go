package layout

import (
	"slices"
	"strings"
	"unicode"

	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/internal/wordseg"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// The page's text, as the user selects and searches it: a place in it is
// a text fragment (in the page's order) and a glyph in it.

// TextPos is a place in the page's text: before glyph G of text fragment
// F. Places are good for one layout (Restyle keeps them).
type TextPos struct{ F, G int }

// Before says whether p comes before q.
func (p TextPos) Before(q TextPos) bool { return p.F < q.F || p.F == q.F && p.G < q.G }

// TextRange is the text from From to To.
type TextRange struct{ From, To TextPos }

// Empty says whether r holds no text.
func (r TextRange) Empty() bool { return !r.From.Before(r.To) }

// Ordered is r with From first.
func (r TextRange) Ordered() TextRange {
	if r.To.Before(r.From) {
		r.From, r.To = r.To, r.From
	}
	return r
}

// textFrag is a text fragment, its line and the block the line is in.
type textFrag struct {
	f     *Frag
	line  *Line
	block *Box
}

// texts are the page's text fragments, in order.
func (pg *Page) texts() []textFrag {
	if pg.textList != nil || pg.Root == nil {
		return pg.textList
	}
	pg.textList = []textFrag{}
	pg.textIdx = map[*Frag]int{}
	var walk func(b *Box)
	walk = func(b *Box) {
		if skips(b) {
			return
		}
		for li := range b.Lines {
			ln := b.Lines[li]
			for i := range ln.Frags {
				f := &ln.Frags[i]
				switch f.Kind {
				case FragText:
					if f.extra { // (a piece of the one before, or what the line's cut short with)
						if len(f.Src) > 0 {
							pg.textIdx[f] = len(pg.textList) - 1
						}
						continue
					}
					if f.Box.wbr {
						pg.textIdx[f] = max(0, len(pg.textList)-1)
						continue
					}
					pg.textIdx[f] = len(pg.textList)
					pg.textList = append(pg.textList, textFrag{f, ln, b})
				case FragAtomic:
					walk(f.Box)
				}
			}
		}
		for _, c := range b.Children {
			// (An atomic inline's walked where it is in its line.)
			if c.Kind != Inline && c.Kind != Text && c.Kind != Atomic {
				walk(c)
			}
		}
	}
	walk(pg.Root)
	return pg.textList
}

// runeAt is the rune in f.Text glyph g starts at (len for the end).
func runeAt(f *Frag, g int, n int) int {
	if len(f.Glyphs) == 0 {
		if g > 0 {
			return n
		}
		return 0
	}
	if g >= len(f.Glyphs) {
		return n
	}
	r := f.Glyphs[g].Cluster - f.Glyphs[0].Cluster
	return max(0, min(n, r))
}

// glyphEnd is how many glyphs f has (its end, as a TextPos G).
func glyphEnd(f *Frag) int {
	if len(f.Glyphs) == 0 && f.Text != "" {
		return 1
	}
	return len(f.Glyphs)
}

// glyphX is where glyph g starts, from f's left: right to left, its
// right edge.
func glyphX(f *Frag, g int) float32 {
	if f.RTL {
		switch {
		case g <= 0:
			return f.W
		case g >= len(f.Glyphs):
			return 0
		}
		return f.Glyphs[g-1].Start() // (where the last ends: spacing is on glyphs' right)
	}
	if g <= 0 {
		return 0
	}
	if g >= len(f.Glyphs) {
		return f.W
	}
	return f.Glyphs[g].Start()
}

// Text is the text in r: lines of a paragraph joined by spaces, blocks by
// new lines.
func (pg *Page) Text(r TextRange) string {
	pg.settled()
	r = r.Ordered()
	ts := pg.texts()
	var sb strings.Builder
	var prev *textFrag
	for i := max(0, r.From.F); i <= r.To.F && i < len(ts); i++ {
		t := &ts[i]
		runes := []rune(t.f.Text)
		from, to := 0, len(runes)
		if i == r.From.F {
			from = runeAt(t.f, r.From.G, len(runes))
		}
		if i == r.To.F {
			to = runeAt(t.f, r.To.G, len(runes))
		}
		if from >= to {
			continue
		}
		if prev != nil {
			sb.WriteString(joiner(prev, t, sb.String()))
		}
		sb.WriteString(string(runes[from:to]))
		prev = t
	}
	return sb.String()
}

// joiner is what goes between two fragments' text: nothing on a line; a
// new line for each forced break between lines (a new line kept, a <br>:
// blank lines too); where text wrapped, a space if collapsed white space
// was there (kept white space is in the text); a new line between blocks.
func joiner(a, b *textFrag, so string) string {
	switch {
	case a.block != b.block:
		return "\n"
	case a.line != b.line:
		n, in := 0, false
		for _, ln := range a.block.Lines {
			if ln == a.line {
				in = true
			}
			if ln == b.line {
				break
			}
			if in && ln.Forced {
				n++
			}
		}
		if n > 0 {
			return strings.Repeat("\n", n)
		}
		if a.f.Box.Style.PreservesSpaces() || strings.HasSuffix(so, " ") || strings.HasPrefix(b.f.Text, " ") {
			return ""
		}
		return " "
	}
	return ""
}

// TextAt is the place in the text nearest (x, y) in the view with the
// page scrolled down by sy: on the text there, or the nearest text on the
// line, or nearby.
func (pg *Page) TextAt(x, y, sy float32) (TextPos, bool) {
	pg.settled()
	return pg.textAt(x, y, sy, false)
}

// CharAt is TextAt for the character under (x, y), not the nearest place
// between two.
func (pg *Page) CharAt(x, y, sy float32) (TextPos, bool) {
	pg.settled()
	return pg.textAt(x, y, sy, true)
}

func (pg *Page) textAt(x, y, sy float32, char bool) (TextPos, bool) {
	if pg.Root == nil {
		return TextPos{}, false
	}
	pt := &painter{pg: pg, sy: sy, dy: -sy, sx: pg.SX, dx: -pg.SX, vw: pg.W, vh: pg.H, hit: &hitState{x: x, y: y, texts: true}}
	pt.root()
	best, bestD := -1, float32(0)
	var bx float32
	for i, h := range pt.hit.frags {
		// Distance: by lines first, then along them.
		dy := float32(0)
		if y < h.y0 {
			dy = h.y0 - y
		} else if y > h.y1 {
			dy = y - h.y1
		}
		dx := float32(0)
		if x < h.x {
			dx = h.x - x
		} else if x > h.x+h.f.W {
			dx = x - h.x - h.f.W
		}
		d := dy*1e4 + dx
		if best < 0 || d < bestD {
			best, bestD, bx = i, d, h.x
		}
	}
	if best < 0 {
		return TextPos{}, false
	}
	f := pt.hit.frags[best].f
	pg.texts()
	idx, ok := pg.textIdx[f]
	if !ok {
		return TextPos{}, false
	}
	lx := x - bx
	g := 0
	for g < len(f.Glyphs) {
		gl := f.Glyphs[g]
		mid := gl.X + gl.Advance()/2
		if char && f.RTL {
			mid = gl.X
		} else if char {
			mid = gl.X + gl.Advance()
		}
		if f.RTL && lx > mid || !f.RTL && lx < mid {
			break
		}
		g++
	}
	if len(f.Glyphs) == 0 && (lx > f.W/2) != f.RTL {
		g = glyphEnd(f)
	}
	return TextPos{idx, g}, true
}

// hitFrag is a text fragment seen in a hit test, where it is in the view.
type hitFrag struct {
	f      *Frag
	x      float32
	y0, y1 float32 // the line's top and bottom
}

// WordAt is the word the character at p is in (for a double click), or
// what's there between words; at a line's end, the last.
func (pg *Page) WordAt(p TextPos) TextRange {
	pg.settled()
	ts := pg.texts()
	if p.F < 0 || p.F >= len(ts) {
		return TextRange{p, p}
	}
	// the line's text, and where p is in it
	a, b := p.F, p.F
	near := func(x, y int) bool { return ts[x].line == ts[y].line && ts[x].block == ts[y].block }
	for a > 0 && near(a-1, a) {
		a--
	}
	for b+1 < len(ts) && near(b, b+1) {
		b++
	}
	var text []rune
	starts := make([]int, 0, b-a+2)
	at := 0
	for i := a; i <= b; i++ {
		starts = append(starts, len(text))
		rs := []rune(ts[i].f.Text)
		if i == p.F {
			at = len(text) + runeAt(ts[i].f, p.G, len(rs))
		}
		text = append(text, rs...)
	}
	starts = append(starts, len(text))
	if len(text) == 0 {
		return TextRange{p, p}
	}
	w := wordseg.At(text, min(at, len(text)-1))
	pos := func(r int, end bool) TextPos {
		i := 0
		for i+2 < len(starts) && (starts[i+1] < r || starts[i+1] == r && !end) {
			i++
		}
		f := ts[a+i].f
		r -= starts[i]
		if r >= starts[i+1]-starts[i] {
			return TextPos{a + i, glyphEnd(f)}
		}
		g := 0
		for g < len(f.Glyphs) && f.Glyphs[g].Cluster-f.Glyphs[0].Cluster < r {
			g++
		}
		return TextPos{a + i, g}
	}
	return TextRange{pos(w.From, false), pos(w.To, true)}
}

// All is the whole page's text.
func (pg *Page) All() TextRange {
	pg.settled()
	ts := pg.texts()
	if len(ts) == 0 {
		return TextRange{}
	}
	return TextRange{TextPos{0, 0}, TextPos{len(ts) - 1, glyphEnd(ts[len(ts)-1].f)}}
}

// Find is where query is in the page's text, ignoring case, in order.
func (pg *Page) Find(query string) []TextRange {
	pg.settled()
	q := []rune(strings.TrimSpace(query))
	if len(q) == 0 {
		return nil
	}
	for i := range q {
		q[i] = unicode.ToLower(q[i])
	}
	ts := pg.texts()
	// The text, and where each rune of it is.
	type at struct{ f, r int }
	var text []rune
	var where []at
	var prev *textFrag
	so := ""
	for i := range ts {
		t := &ts[i]
		if prev != nil {
			if j := joiner(prev, t, so); j != "" {
				text = append(text, ' ')
				where = append(where, at{i, -1})
			}
		}
		for k, r := range []rune(t.f.Text) {
			text = append(text, unicode.ToLower(r))
			where = append(where, at{i, k})
		}
		so = t.f.Text
		prev = t
	}
	glyphOf := func(f, r int) int {
		fr := ts[f].f
		n := len([]rune(fr.Text))
		for g := 0; g < glyphEnd(fr); g++ {
			if runeAt(fr, g, n) >= r {
				return g
			}
		}
		return glyphEnd(fr)
	}
	var out []TextRange
	for i := 0; i+len(q) <= len(text); i++ {
		match := true
		for k := range q {
			if text[i+k] != q[k] && !(unicode.IsSpace(q[k]) && unicode.IsSpace(text[i+k])) {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		a, b := where[i], where[i+len(q)-1]
		if a.r < 0 || b.r < 0 {
			continue
		}
		out = append(out, TextRange{TextPos{a.f, glyphOf(a.f, a.r)}, TextPos{b.f, glyphOf(b.f, b.r+1)}})
		i += len(q) - 1
	}
	return out
}

// PosTop is the top of the line a text place is on, in the document.
func (pg *Page) PosTop(p TextPos) (y float32, ok bool) {
	pg.settled()
	ts := pg.texts()
	if p.F < 0 || p.F >= len(ts) {
		return 0, false
	}
	return ts[p.F].line.Y, true
}

// TextEnds are the text nodes r starts and ends in.
func (pg *Page) TextEnds(r TextRange) (a, b *dom.Node, ok bool) {
	pg.settled()
	r = r.Ordered()
	ts := pg.texts()
	if r.Empty() || r.From.F < 0 || r.To.F >= len(ts) {
		return nil, nil, false
	}
	a, b = ts[r.From.F].f.Box.Node, ts[r.To.F].f.Box.Node
	return a, b, a != nil && b != nil
}

// LineOf is the line a text place is on: its top in the document, and its
// height.
func (pg *Page) LineOf(p TextPos) (y, h float32, ok bool) {
	pg.settled()
	ts := pg.texts()
	if p.F < 0 || p.F >= len(ts) {
		return 0, 0, false
	}
	return ts[p.F].line.Y, ts[p.F].line.H, true
}

// Highlight colours: the selection's, and find's matches (the current
// one brighter).
var (
	selColor     = style.Color{R: 0, G: 117 / 255.0, B: 1, A: 0.3}
	markColor    = style.Color{R: 1, G: 235 / 255.0, B: 0, A: 0.6}
	currentColor = style.Color{R: 1, G: 150 / 255.0, B: 50 / 255.0, A: 0.8}
)

// Highlight is what a custom highlight marks: the text in Ranges, by its
// name's ::highlight().
type Highlight struct {
	Name   string
	Target bool // what the address points at instead: ::target-text
	// Composing: what an input method's writing, which is underlined.
	Composing bool
	Ranges    []TextRange
	// Holds says whether it has an element in it, whole (nil: none): an
	// image's painted over.
	Holds func(*dom.Node) bool
}

// marks paints the highlights and the selection over image b, shown at
// (x, y, w, h), if they have it in them. The selection lets it show
// through, a highlight of the page's as much as its colour does.
func (pt *painter) marks(b *Box, x, y, w, h float32) {
	pg := pt.pg
	n := b.Node
	if n == nil || n.Tag == "canvas" || pg.Highlighted == nil && pg.SelectedHolds == nil { // (a canvas isn't marked)
		return
	}
	c := style.Of(n)
	if c == nil {
		return
	}
	now := c.Style.Color
	fill := func(col style.Color) {
		if col.A > 0 {
			pt.p.Rect(x+pt.dx, y+pt.dy, w, h, zc(col))
		}
	}
	for _, hl := range pg.Highlighted {
		if hl.Target || hl.Composing || hl.Holds == nil || !hl.Holds(n) {
			continue
		}
		if s := c.Highlight("highlight("+hl.Name+")", now, nil); s != nil {
			if s.Color {
				now = s.Style.Color
			}
			fill(s.Style.Background.Color)
		}
	}
	if pg.SelectedHolds == nil || !pg.SelectedHolds(n) || b.unselectable() {
		return
	}
	if s := c.Highlight("selection", now, nil); s == nil || !s.Color && !s.Background {
		fill(selColor)
	} else {
		fill(washed(s.Style.Background.Color))
	}
}

// washed is a selection's colour as it's put over an image: an opaque one
// the clearest that looks the same on white (from 0.6 to 0.8), as Chrome
// has it.
func washed(c style.Color) style.Color {
	if c.A < 1 {
		return c
	}
	for a := 153; ; a += 17 {
		k := float32(a) / 255
		on := func(v float32) float32 { return (v - (1 - k)) / k }
		w := style.Color{R: on(c.R), G: on(c.G), B: on(c.B), A: k}
		if a >= 204 || w.R >= 0 && w.G >= 0 && w.B >= 0 {
			w.R, w.G, w.B = max(0, w.R), max(0, w.G), max(0, w.B)
			return w
		}
	}
}

// hlSpan is part of a text fragment that's highlighted: glyphs a to b,
// by a pseudo-element's style.
type hlSpan struct {
	a, b int
	name string // "selection", "highlight(name)"
}

// SetHighlights sets the custom highlights.
func (pg *Page) SetHighlights(hs []Highlight) {
	pg.Highlighted, pg.hlSpans = hs, nil
	if !slices.ContainsFunc(hs, func(h Highlight) bool { return len(h.Ranges) > 0 }) {
		return // (the page's texts needn't be gone through)
	}
	ts := pg.texts()
	for _, h := range hs {
		name := "highlight(" + h.Name + ")"
		if h.Target {
			name = "target-text"
		} else if h.Composing {
			name = "composing"
		}
		// (where its ranges overlap, it's painted once)
		rs := make([]TextRange, 0, len(h.Ranges))
		for _, r := range h.Ranges {
			rs = append(rs, r.Ordered())
		}
		slices.SortFunc(rs, func(a, b TextRange) int {
			switch {
			case a.From.Before(b.From):
				return -1
			case b.From.Before(a.From):
				return 1
			}
			return 0
		})
		joined := rs[:0]
		for _, r := range rs {
			if n := len(joined); n > 0 && !r.Empty() && !joined[n-1].To.Before(r.From) {
				if joined[n-1].To.Before(r.To) {
					joined[n-1].To = r.To
				}
				continue
			}
			if !r.Empty() {
				joined = append(joined, r)
			}
		}
		for _, r := range joined {
			if r.Empty() {
				continue
			}
			for i := max(0, r.From.F); i <= r.To.F && i < len(ts); i++ {
				if a, b := r.in(i, ts[i].f); a < b {
					if pg.hlSpans == nil {
						pg.hlSpans = map[int][]hlSpan{}
					}
					pg.hlSpans[i] = append(pg.hlSpans[i], hlSpan{a: a, b: b, name: name})
				}
			}
		}
	}
}

// in is what of fragment f, the i'th, is in r: glyphs a to b.
func (r TextRange) in(i int, f *Frag) (a, b int) {
	if i < r.From.F || i > r.To.F || r.Empty() {
		return 0, 0
	}
	b = glyphEnd(f)
	if i == r.From.F {
		a = r.From.G
	}
	if i == r.To.F {
		b = min(b, r.To.G)
	}
	return a, b
}

// glyphSpan is where f's glyphs a to b are, across it.
func glyphSpan(f *Frag, a, b int) (x0, x1 float32) {
	if len(f.Glyphs) == 0 {
		return 0, f.W
	}
	x0, x1 = glyphX(f, a), glyphX(f, b)
	return min(x0, x1), max(x0, x1)
}

// hlPart is a stretch of a fragment's text with the same highlights:
// their styles, the topmost last, and the colours they come to.
type hlPart struct {
	f     Frag
	a, b  int
	now   style.Color  // currentcolor over them all
	c, em style.Color  // the text's, and its emphasis marks'
	line  *style.Color // its own lines' (nil: as they are)
	sk    strokeOf
	on    []*style.HighlightStyle
}

// highlights paints the selection, custom highlights and find's marks
// behind a fragment's text, which is drawn in c, and is its parts, if any
// has a highlight with a style of its own (nil: the text's drawn as it
// is).
func (pt *painter) highlights(f *Frag, c style.Color) (parts []hlPart) {
	pg := pt.pg
	if pg.Selected.Empty() && len(pg.Marks) == 0 && pg.hlSpans == nil {
		return nil
	}
	pg.texts()
	i, ok := pg.textIdx[f]
	if !ok {
		return nil
	}
	// (positions are in the whole of a line's text that's cut short)
	whole, skipped := f, 0
	if f.extra {
		whole = pg.textList[i].f
		skipped = max(0, slices.IndexFunc(whole.Glyphs, func(g text.Glyph) bool { return len(f.Glyphs) > 0 && g.Cluster == f.Glyphs[0].Cluster }))
	}
	here := func(a, b int) (int, int) {
		n := glyphEnd(f)
		return min(max(0, a-skipped), n), min(max(0, b-skipped), n)
	}
	fill := func(a, b int, c style.Color) {
		if a < b && c.A > 0 {
			x0, x1 := glyphSpan(f, a, b)
			x, y, w, h := pt.snap(f.X+x0, f.Y, x1-x0, f.H)
			pt.p.Rect(x+pt.dx, y+pt.dy, w, h, zc(c))
		}
	}
	sa, sb := here(pg.Selected.Ordered().in(i, whole))
	if f.Box.unselectable() {
		sa, sb = 0, 0
	}
	cuts := []int{0, glyphEnd(f), min(sa, sb), sb}
	for _, sp := range pg.hlSpans[i] {
		sp.a, sp.b = here(sp.a, sp.b)
		cuts = append(cuts, sp.a, sp.b)
	}
	slices.Sort(cuts)
	cuts = slices.Compact(cuts)
	own := f.drawn().Style
	for k := 1; k < len(cuts); k++ {
		parts = append(parts, hlPart{f: *f, a: cuts[k-1], b: cuts[k], now: own.Color, c: c, sk: pt.strokeOf(f), em: pt.readable(f.Box, own.EmphasisColor())})
	}
	el := f.Box.Node
	if el != nil && el.Type != dom.ElementNode {
		el = el.ParentElement()
	}
	var of *style.Computed
	if el != nil {
		of = style.Of(el)
	}
	styled := false
	layer := func(p *hlPart, name string) bool {
		if of == nil {
			return false
		}
		if pt.hlStyles == nil {
			pt.hlStyles = style.HighlightCache{}
		}
		var s *style.HighlightStyle
		if name == "composing" {
			st := *of.Style
			st.Background = style.Background{}
			st.TextDecoration = style.TextDecoration{Underline: true, Style: "solid", Color: p.now, Thickness: style.Length{Kind: style.Auto}}
			s = &style.HighlightStyle{Style: &st, Decoration: true}
		} else {
			s = of.Highlight(name, p.now, pt.hlStyles)
		}
		if name == "target-text" && (s == nil || !s.Color && !s.Background) {
			// (Chrome's colours, unless the page gives it either)
			h := style.HighlightStyle{Style: of.Style}
			if s != nil {
				h = *s
			}
			st := *h.Style
			st.Color, st.Background = style.RGB8(0, 0, 0), style.Background{Color: style.RGB8(0xe9, 0xd2, 0xfd)}
			h.Style, h.Color, h.Background = &st, true, true
			s = &h
		}
		if s == nil {
			return false
		}
		styled = true
		fill(p.a, p.b, s.Style.Background.Color)
		p.on, p.sk = append(p.on, s), strokeOf{} // (Chrome doesn't stroke it)
		if s.Color {
			p.now, p.c, p.line = s.Style.Color, s.Style.Color, &s.Style.Color
			if own.Emphasis.Color == nil {
				p.em = p.c
			}
		}
		if s.Emphasis {
			p.em = s.Style.EmphasisColor()
		}
		return true
	}
	for _, sp := range pg.hlSpans[i] {
		sp.a, sp.b = here(sp.a, sp.b)
		for k := range parts {
			if p := &parts[k]; sp.a <= p.a && sp.b >= p.b {
				layer(p, sp.name)
			}
		}
	}
	for k, m := range pg.Marks {
		c := markColor
		if k == pg.Current {
			c = currentColor
		}
		a, b := here(m.Ordered().in(i, whole))
		fill(a, b, c)
	}
	for k := range parts {
		if p := &parts[k]; sa < sb && sa <= p.a && sb >= p.b {
			if !layer(p, "selection") {
				fill(p.a, p.b, selColor)
			} else if s := p.on[len(p.on)-1]; !s.Color && !s.Background {
				fill(p.a, p.b, selColor)
			}
		}
	}
	if !styled {
		return nil
	}
	return parts
}

// unselectable says whether user-select keeps b's text from showing as
// selected.
func (b *Box) unselectable() bool {
	n := b.Node
	if n == nil {
		n = b.Element()
	}
	if dom.Inert(n) {
		return true
	}
	for ; n != nil; n = dom.FlatParent(n) {
		if c := style.Of(n); n.Type == dom.ElementNode && c != nil {
			switch c.UserSelect {
			case "none":
				return true
			case "", "auto":
				continue
			}
			return false
		}
	}
	return false
}

// highlighted draws a fragment's text, in parts, with their highlights'
// colours, shadows and lines.
func (pt *painter) highlighted(f *Frag, parts []hlPart) {
	for i := range parts {
		p := &parts[i]
		x0, x1 := glyphSpan(f, p.a, p.b)
		p.f.X, p.f.W = f.X+x0, x1-x0
		if len(f.Glyphs) > 0 {
			p.f.Glyphs = slices.Clone(f.Glyphs[p.a:p.b])
			for k := range p.f.Glyphs {
				p.f.Glyphs[k].X -= x0
			}
		}
	}
	// (each part's own lines, its highlights', then its text)
	lines := func(p *hlPart, over bool) {
		pt.lineColor = p.line
		pt.decorations(&p.f, over, nil)
		pt.lineColor = nil
		for _, s := range p.on {
			if td := s.Style.TextDecoration; s.Decoration && !td.None() {
				box := *f.Box
				st := *f.drawn().Style
				st.TextUnderlineOffset = s.Style.TextUnderlineOffset
				box.Style, box.Deco = &st, []Deco{decoOf(s.Style, st.Font.Size)}
				g := p.f
				g.Box, g.look = &box, nil
				pt.decorations(&g, over, nil)
			}
		}
	}
	for i := range parts {
		p := &parts[i]
		for _, s := range p.on {
			if !s.Shadow {
				continue
			}
			shadows := s.Style.TextShadow
			if way, _ := turnedIn(f.Box); way != 0 && len(shadows) > 0 {
				shadows = turnShadows(shadows, way > 0)
			}
			for k := len(shadows) - 1; k >= 0; k-- {
				if sh := shadows[k]; sh.Color.A > 0 {
					pt.textShadow(&p.f, sh)
				}
			}
		}
		lines(p, false)
	}
	for i := range parts {
		pt.glyphs(&parts[i].f, parts[i].c, parts[i].sk, 0, 0)
		pt.emphasis(f, parts[i].a, parts[i].b, parts[i].em, 0, 0)
	}
	for i := range parts {
		lines(&parts[i], true)
	}
}

// BlockAt is the text of the block p is in (for a triple click).
func (pg *Page) BlockAt(p TextPos) TextRange {
	pg.settled()
	ts := pg.texts()
	if p.F < 0 || p.F >= len(ts) {
		return TextRange{p, p}
	}
	a, b := p.F, p.F
	for a > 0 && ts[a-1].block == ts[p.F].block {
		a--
	}
	for b+1 < len(ts) && ts[b+1].block == ts[p.F].block {
		b++
	}
	return TextRange{TextPos{a, 0}, TextPos{b, glyphEnd(ts[b].f)}}
}
