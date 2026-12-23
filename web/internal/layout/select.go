package layout

import (
	"strings"
	"unicode"

	zp "github.com/undefinedopcode/zeropoint"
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
		return f.Glyphs[g-1].X // (where the last ends: spacing is on glyphs' right)
	}
	if g <= 0 {
		return 0
	}
	if g >= len(f.Glyphs) {
		return f.W
	}
	return f.Glyphs[g].X
}

// Text is the text in r: lines of a paragraph joined by spaces, blocks by
// new lines.
func (pg *Page) Text(r TextRange) string {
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
		if mid := gl.X + gl.Advance()/2; f.RTL && lx > mid || !f.RTL && lx < mid {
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

// WordAt is the word round p (for a double click).
func (pg *Page) WordAt(p TextPos) TextRange {
	ts := pg.texts()
	if p.F < 0 || p.F >= len(ts) {
		return TextRange{p, p}
	}
	f := ts[p.F].f
	runes := []rune(f.Text)
	word := func(g int) bool {
		r := runeAt(f, g, len(runes))
		return r < len(runes) && (unicode.IsLetter(runes[r]) || unicode.IsDigit(runes[r]) || runes[r] == '_')
	}
	a, b := p.G, p.G
	for a > 0 && word(a-1) {
		a--
	}
	for b < glyphEnd(f) && word(b) {
		b++
	}
	return TextRange{TextPos{p.F, a}, TextPos{p.F, b}}
}

// All is the whole page's text.
func (pg *Page) All() TextRange {
	ts := pg.texts()
	if len(ts) == 0 {
		return TextRange{}
	}
	return TextRange{TextPos{0, 0}, TextPos{len(ts) - 1, glyphEnd(ts[len(ts)-1].f)}}
}

// Find is where query is in the page's text, ignoring case, in order.
func (pg *Page) Find(query string) []TextRange {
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
	ts := pg.texts()
	if p.F < 0 || p.F >= len(ts) {
		return 0, false
	}
	return ts[p.F].line.Y, true
}

// Highlight colours: the selection's, and find's matches (the current
// one brighter).
var (
	selColor     = style.Color{R: 0, G: 117 / 255.0, B: 1, A: 0.3}
	markColor    = style.Color{R: 1, G: 235 / 255.0, B: 0, A: 0.6}
	currentColor = style.Color{R: 1, G: 150 / 255.0, B: 50 / 255.0, A: 0.8}
)

// highlights paints the selection and find's marks behind a fragment's
// text.
func (pt *painter) highlights(f *Frag) {
	pg := pt.pg
	if pg.Selected.Empty() && len(pg.Marks) == 0 {
		return
	}
	pg.texts()
	i, ok := pg.textIdx[f]
	if !ok {
		return
	}
	span := func(r TextRange, c style.Color) {
		r = r.Ordered()
		if i < r.From.F || i > r.To.F || r.Empty() {
			return
		}
		a, b := 0, glyphEnd(f)
		if i == r.From.F {
			a = r.From.G
		}
		if i == r.To.F {
			b = r.To.G
		}
		if a >= b {
			return
		}
		x0, x1 := glyphX(f, a), glyphX(f, b)
		if len(f.Glyphs) == 0 {
			x0, x1 = 0, f.W
		}
		x0, x1 = min(x0, x1), max(x0, x1)
		pt.p.Rect(f.X+x0+pt.dx, f.Y+pt.dy, x1-x0, f.H, zp.Color(c))
	}
	for k, m := range pg.Marks {
		c := markColor
		if k == pg.Current {
			c = currentColor
		}
		span(m, c)
	}
	span(pg.Selected, selColor)
}

// BlockAt is the text of the block p is in (for a triple click).
func (pg *Page) BlockAt(p TextPos) TextRange {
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
