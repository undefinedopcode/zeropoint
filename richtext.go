package zeropoint

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/go-text/typesetting/font"

	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/internal/text"
)

// Span is a run of RichText in one style.
type Span struct {
	Text   string
	Bold   bool
	Italic bool
	Code   bool   // monospace, a little smaller, on a tinted ground
	Strike bool   // a line through it
	Link   string // a URL: in the accent, underlined under the pointer; a click sends LinkClicked
	Color  Color  // zero: the text's (a link's: the accent)
}

// LinkClicked reports a click on a RichText's link (ID the RichText's).
type LinkClicked struct{ ID, URL string }

func (LinkClicked) isEvent() {}

// richSpec is a RichText's spans, and where each ends in its text (in
// runes).
type richSpec struct {
	spans []Span
	ends  []int
	theme *Theme
	links bool
}

// RichText is a paragraph whose spans differ in style (bold, italic,
// code, links), wrapped as one text. Its links send LinkClicked{ID: id};
// give it an ID if it has any. Newlines in spans break lines.
func RichText(t *Theme, id string, spans ...Span) *El {
	var sb strings.Builder
	spec := &richSpec{theme: t}
	n := 0
	for _, s := range spans {
		if s.Text == "" {
			continue
		}
		sb.WriteString(s.Text)
		n += len([]rune(s.Text))
		spec.spans, spec.ends = append(spec.spans, s), append(spec.ends, n)
		spec.links = spec.links || s.Link != ""
	}
	e := Text(sb.String())
	e.rich = spec
	if id != "" {
		e.ID(id)
	}
	return e.widget("rich-text")
}

// spanAt is the span holding rune i, or -1.
func (r *richSpec) spanAt(i int) int {
	k := sort.SearchInts(r.ends, i+1)
	if k >= len(r.spans) {
		return -1
	}
	return k
}

// codeScale is inline code's size, of the text's.
const codeScale = 0.88

// richRuns are n's spans as runs of text styles.
func (n *node) richRuns(c *frameCtx) []text.Run {
	base := n.textStyle(c)
	runs := make([]text.Run, len(n.el.rich.spans))
	for i, s := range n.el.rich.spans {
		st := base
		if s.Bold {
			st.Weight = font.WeightBold
		}
		st.Italic = s.Italic
		if s.Code {
			st.Family, st.Size = "monospace", base.Size*codeScale
		}
		runs[i] = text.Run{End: n.el.rich.ends[i], Style: st}
	}
	return runs
}

// shapeText shapes n's text (rich or not) wrapped as w says.
func (n *node) shapeText(c *frameCtx, w text.Wrap) *text.Block {
	if n.el.rich != nil {
		return c.text.ShapeRich(n.el.text, n.richRuns(c), w)
	}
	return c.text.ShapeWrap(n.el.text, n.textStyle(c), w)
}

// richState is a RichText node's: the block as painted, where, and the
// link under the pointer.
type richState struct {
	block *text.Block
	x, y  float32 // its top left (physical)
	hover int     // the span of the link under the pointer, or -1
	selA  int     // the selection: where it started
	selB  int     // and where it's been dragged to
}

// paintRich draws a RichText: code's grounds, the glyphs in their spans'
// colours, strike lines, and the hovered link's underline.
func (n *node) paintRich(l *render.List, c *frameCtx, b *text.Block, content render.Rect, op float32) {
	r := n.el.rich
	t := r.theme
	if t == nil {
		t = c.theme
	}
	if n.rich == nil {
		n.rich = &richState{hover: -1}
	}
	n.rich.block, n.rich.x, n.rich.y = b, content.X, content.Y
	fg := n.fg.cur
	sc := c.scale
	codeBg := t.Text.WithAlpha(0.08)
	th := max(1, float32(math.Round(float64(sc))))
	for i, line := range b.Lines {
		y := content.Y + float32(i)*b.LineHeight
		start := b.Starts[i]
		end := start + line.Runes
		// Each span's part of this line.
		each := func(f func(k int, s Span, xs [][2]float32)) {
			for k, s := range r.spans {
				a := 0
				if k > 0 {
					a = r.ends[k-1]
				}
				z := r.ends[k]
				if z <= start || a >= end {
					continue
				}
				f(k, s, line.Spans(max(a, start)-start, min(z, end)-start))
			}
		}
		if a, z, ok := n.richSelection(); ok && z > start && a < end {
			for _, x := range line.Spans(max(a, start)-start, min(z, end)-start) {
				l.AddQuad(render.Quad{Rect: render.Rect{X: content.X + x[0], Y: y, W: x[1] - x[0], H: b.LineHeight}, Fill: t.Accent.WithAlpha(0.32).r(), Opacity: op})
			}
		}
		each(func(k int, s Span, xs [][2]float32) {
			if !s.Code {
				return
			}
			h := min(b.LineHeight, line.Ascent+line.Descent) * 0.95
			for _, x := range xs {
				l.AddQuad(render.Quad{
					Rect:  render.Rect{X: content.X + x[0] - 2*sc, Y: y + (b.LineHeight-h)/2, W: x[1] - x[0] + 4*sc, H: h},
					Radii: render.Radii{4 * sc, 4 * sc, 4 * sc, 4 * sc}, Fill: codeBg.r(), Opacity: op,
				})
			}
		})
		color := func(cluster int) render.Color {
			k := r.spanAt(start + cluster)
			if k < 0 {
				return fg.r()
			}
			switch s := r.spans[k]; {
			case s.Color.A > 0:
				return s.Color.r()
			case s.Link != "":
				return linkColor(t).r()
			}
			return fg.r()
		}
		c.text.DrawLine(l, line, content.X, y+b.Lead, color, fg.r(), op)
		base := float32(math.Round(float64(y + b.Lead + line.Ascent)))
		each(func(k int, s Span, xs [][2]float32) {
			col := fg
			if s.Color.A > 0 {
				col = s.Color
			} else if s.Link != "" {
				col = linkColor(t)
			}
			for _, x := range xs {
				if s.Strike {
					l.AddQuad(render.Quad{Rect: render.Rect{X: content.X + x[0], Y: float32(math.Round(float64(base - line.Ascent*0.32))), W: x[1] - x[0], H: th}, Fill: col.r(), Opacity: op})
				}
				if s.Link != "" && k == n.rich.hover {
					off := max(th, float32(math.Round(float64(line.Descent*0.35))))
					l.AddQuad(render.Quad{Rect: render.Rect{X: content.X + x[0], Y: base + off, W: x[1] - x[0], H: th}, Fill: col.r(), Opacity: op})
				}
			}
		})
	}
}

// richLinkAt is the span of n's link at the physical point (x, y), or -1.
func (n *node) richLinkAt(x, y float32) int {
	if n.el.rich == nil || !n.el.rich.links || n.rich == nil || n.rich.block == nil {
		return -1
	}
	b := n.rich.block
	i := int(math.Floor(float64((y - n.rich.y) / b.LineHeight)))
	if i < 0 || i >= len(b.Lines) {
		return -1
	}
	line, start := b.Lines[i], b.Starts[i]
	x -= n.rich.x
	r := n.el.rich
	for k, s := range r.spans {
		if s.Link == "" {
			continue
		}
		a := 0
		if k > 0 {
			a = r.ends[k-1]
		}
		z := r.ends[k]
		if z <= start || a >= start+line.Runes {
			continue
		}
		for _, xs := range line.Spans(max(a, start)-start, min(z, start+line.Runes)-start) {
			if x >= xs[0] && x < xs[1] {
				return k
			}
		}
	}
	return -1
}

// richHover follows the pointer over RichText's links: the one under it
// is underlined, with the pointing hand. It reports whether the pointer's
// on one.
func (w *Window) richHover() bool {
	sc := w.scale
	on := false
	for _, n := range w.hoverPath {
		if n.el.rich == nil || n.rich == nil {
			continue
		}
		k := n.richLinkAt(w.ptrX*sc, w.ptrY*sc)
		if k != n.rich.hover {
			n.rich.hover = k
			w.dirty = true
		}
		on = on || k >= 0
	}
	return on
}

// richClick sends LinkClicked for a click on a RichText's link; it
// reports whether it was one.
func (w *Window) richClick(n *node) bool {
	if n.el.rich == nil {
		return false
	}
	sc := w.scale
	k := n.richLinkAt(w.ptrX*sc, w.ptrY*sc)
	if k < 0 {
		return false
	}
	url := n.el.rich.spans[k].Link
	if name, ok := strings.CutPrefix(url, "#"); ok && w.scrollToAnchor(name) {
		return true
	}
	w.emit(LinkClicked{ID: n.el.id, URL: url})
	return true
}

// LinkURL makes e a link: a click sends LinkClicked{ID: e's ID, URL: url}
// (or, for "#name", scrolls to that Anchor), with the pointing hand.
func (e *El) LinkURL(url string) *El {
	e.linkURL = url
	return e.Cursor(CursorPointer)
}

// CopyOnClick puts s on the clipboard when e's clicked (as well as
// sending its Click): a code block's copy button.
func (e *El) CopyOnClick(s string) *El { e.copyText = s; return e }

// linkClick acts on a click on a LinkURL or CopyOnClick element; it
// reports whether it was a link.
func (w *Window) linkClick(n *node) bool {
	if n.el.copyText != "" {
		w.app.sys.SetClipboard(n.el.copyText, false)
	}
	url := n.el.linkURL
	if url == "" {
		return false
	}
	if name, ok := strings.CutPrefix(url, "#"); ok && w.scrollToAnchor(name) {
		return true
	}
	w.emit(LinkClicked{ID: n.el.id, URL: url})
	return true
}

// Anchor names e as a place in a document: a RichText's link to "#name"
// scrolls it to the top of the Scroll it's in, rather than sending
// LinkClicked.
func (e *El) Anchor(name string) *El { e.anchor = name; return e }

// scrollToAnchor scrolls the element anchored name (Anchor) to the top of
// its Scrolls; it reports whether there was one.
func (w *Window) scrollToAnchor(name string) bool {
	var a *node
	w.tree.walk(func(n *node) bool {
		if n.el.anchor == name {
			a = n
		}
		return a == nil
	})
	if a == nil {
		return false
	}
	path := pathTo(w.tree, a)
	for i := len(path) - 2; i >= 0; i-- {
		s := path[i]
		if s.el.role != roleScroll || !s.el.scrollY || s.contentH <= s.viewH {
			continue
		}
		dy := a.abs.Y - s.abs.Y - 8*w.scale
		if s.scrollBy(0, dy, w.scale, true, time.Now()) {
			w.dirty = true
		}
		break
	}
	return true
}

// Selecting text: a press and drag over a RichText selects its text;
// inside a SelectableText element the selection runs on through the
// RichTexts after it (or before), in the document's order. Ctrl+C
// copies it, it's the primary selection, and a press elsewhere clears
// it.

// SelectableText makes e a document whose RichTexts select as one text:
// a drag that starts in one, or between them, runs on through the
// others, and copying joins their parts with newlines. (Alone, a
// RichText selects within itself.)
func (e *El) SelectableText() *El { e.selScope = true; return e }

// textSel is the text selection: the RichTexts it can run through, in
// order, and where it started.
type textSel struct {
	nodes  []*node
	anchor selPoint
	scroll *node     // the Scroll they're in, to scroll while dragging past its edge
	tickAt time.Time // when it last scrolled so
}

// selPoint is a place in a selection's text: a node (its index in
// nodes) and a caret index in its text.
type selPoint struct{ k, i int }

func (a selPoint) before(b selPoint) bool { return a.k < b.k || a.k == b.k && a.i < b.i }

// richRuneAt is the caret index in n's text nearest the physical point
// (x, y): before the first rune above it, after the last below.
func (n *node) richRuneAt(x, y float32) int {
	if n.rich == nil || n.rich.block == nil || len(n.rich.block.Lines) == 0 {
		if y >= n.abs.Y+n.abs.H/2 {
			return len([]rune(n.el.text))
		}
		return 0
	}
	b := n.rich.block
	i := int(math.Floor(float64((y - n.rich.y) / b.LineHeight)))
	if i < 0 {
		return 0
	}
	if i >= len(b.Lines) {
		return len([]rune(n.el.text))
	}
	return b.Starts[i] + b.Lines[i].RuneAt(x-n.rich.x)
}

// point is the place in the selection's text nearest the physical point
// (x, y): in the RichText under it, else at the end of the last one
// above it (or the start of the first, above them all).
func (s *textSel) point(x, y float32) selPoint {
	for k, n := range s.nodes {
		if r := n.abs; x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H {
			return selPoint{k, n.richRuneAt(x, y)}
		}
	}
	at := selPoint{0, 0}
	for k, n := range s.nodes {
		r := n.abs
		if y < r.Y || y < r.Y+r.H && x < r.X {
			break // it's before this one
		}
		at = selPoint{k, len([]rune(n.el.text))}
	}
	return at
}

// extend selects from the anchor to p, each RichText's part of it in
// its selA and selB.
func (w *Window) extend(p selPoint) {
	s := w.tsel
	lo, hi := s.anchor, p
	if hi.before(lo) {
		lo, hi = hi, lo
	}
	for k, n := range s.nodes {
		if n.rich == nil {
			n.rich = &richState{hover: -1}
		}
		a, b := 0, 0
		if k >= lo.k && k <= hi.k {
			b = len([]rune(n.el.text))
			if k == lo.k {
				a = lo.i
			}
			if k == hi.k {
				b = hi.i
			}
		}
		n.rich.selA, n.rich.selB = a, b
	}
	w.dirty = true
}

// richSelection is n's selection, in order, and whether it has one.
func (n *node) richSelection() (int, int, bool) {
	if n.rich == nil || n.rich.selA == n.rich.selB {
		return 0, 0, false
	}
	a, b := n.rich.selA, n.rich.selB
	return min(a, b), max(a, b), true
}

// richSelected is n's selected text.
func (n *node) richSelected() string {
	a, b, ok := n.richSelection()
	if !ok {
		return ""
	}
	r := []rune(n.el.text)
	return string(r[min(a, len(r)):min(b, len(r))])
}

// selectedText is the selection's text: its RichTexts' parts, a newline
// between each (a tab, between two side by side).
func (w *Window) selectedText() string {
	if w.tsel == nil {
		return ""
	}
	var sb strings.Builder
	var last *node
	for _, n := range w.tsel.nodes {
		s := n.richSelected()
		if s == "" {
			continue
		}
		if last != nil {
			if n.abs.X >= last.abs.X+last.abs.W && n.abs.Y < last.abs.Y+last.abs.H {
				sb.WriteByte('\t')
			} else {
				sb.WriteByte('\n')
			}
		}
		sb.WriteString(s)
		last = n
	}
	return sb.String()
}

// selectPress starts selecting text on a press: in the RichText under the
// pointer (unless on a link), or in a SelectableText between its
// RichTexts (unless on a control). It reports whether it did.
func (w *Window) selectPress() bool {
	sc := w.scale
	px, py := w.ptrX*sc, w.ptrY*sc
	var rich, scope *node
	for i := len(w.hoverPath) - 1; i >= 0; i-- {
		n := w.hoverPath[i]
		switch {
		case n.el.foldHead && scope == nil:
			return false // a Details' summary folds it
		case n.el.rich != nil && rich == nil && scope == nil:
			if n.richLinkAt(px, py) >= 0 {
				return false
			}
			rich = n
		case n.el.selScope:
			scope = n
		case rich == nil && scope == nil && interactive(n):
			return false // a control's press
		}
		if scope != nil {
			break
		}
	}
	if rich == nil && scope == nil {
		return false
	}
	w.clearRichSel()
	s := &textSel{}
	if scope != nil {
		scope.walk(func(n *node) bool {
			if n.style.Hidden {
				return false // folded away: not in the text
			}
			if n.el.rich != nil {
				s.nodes = append(s.nodes, n)
			}
			return true
		})
	} else {
		s.nodes = []*node{rich}
	}
	if len(s.nodes) == 0 {
		return false
	}
	path := pathTo(w.tree, s.nodes[0])
	for i := len(path) - 2; i >= 0; i-- {
		if n := path[i]; n.el.role == roleScroll && n.el.scrollY {
			s.scroll = n
			break
		}
	}
	w.tsel = s
	s.anchor = s.point(px, py)
	w.extend(s.anchor)
	w.drag = dragState{kind: dragRich, node: s.nodes[s.anchor.k]}
	return true
}

// selectDrag extends the selection to the pointer.
func (w *Window) selectDrag(px, py float32) {
	if w.tsel != nil {
		w.extend(w.tsel.point(px, py))
	}
}

// clearRichSel clears the text selection, if there is one.
func (w *Window) clearRichSel() {
	if s := w.tsel; s != nil {
		for _, n := range s.nodes {
			if n.rich != nil {
				n.rich.selA, n.rich.selB = 0, 0
			}
		}
		w.dirty = true
	}
	w.tsel = nil
}

// richCopy copies the text selection on Ctrl+C; it reports whether it
// did.
func (w *Window) richCopy(k Key, mods Mods) bool {
	if w.tsel == nil || mods&ModCtrl == 0 || mods&ModAlt != 0 || (k != Key('c') && k != Key('C')) {
		return false
	}
	if f := w.focus; f != nil && f.el.role == roleInput && f.edit.hasSelection() {
		return false // the field's own
	}
	if s := w.selectedText(); s != "" {
		w.app.sys.SetClipboard(s, false)
		return true
	}
	return false
}

// selectScrollMax is how fast a selecting drag past a Scroll's edge
// scrolls at most (logical pixels a second); it's slower nearer the edge.
const selectScrollMax = 2400

// selectTick scrolls the selection's Scroll while a selecting drag is
// past its top or bottom, the further past the faster, and extends the
// selection to what comes into view; paintFrame calls it.
func (w *Window) selectTick(now time.Time) {
	s := w.tsel
	if w.drag.kind != dragRich || s == nil || s.scroll == nil || s.scroll.contentH <= s.scroll.viewH {
		if s != nil {
			s.tickAt = time.Time{}
		}
		return
	}
	sc := w.scale
	v := s.scroll
	py := w.ptrY * sc
	top, bottom := v.abs.Y, v.abs.Y+v.viewH
	var over float32
	switch {
	case py < top:
		over = py - top
	case py > bottom:
		over = py - bottom
	default:
		s.tickAt = time.Time{}
		return
	}
	if !s.tickAt.IsZero() {
		dt := float32(min(now.Sub(s.tickAt), 50*time.Millisecond).Seconds())
		speed := min(selectScrollMax*sc, 120*sc+abs32(over)*12) // physical px a second
		dy := speed * dt
		if over < 0 {
			dy = -dy
		}
		if v.scrollBy(0, dy, sc, false, now) {
			w.dirty = true
		}
		w.selectDrag(w.ptrX*sc, py)
	}
	s.tickAt = now
	w.wakeBy(now.Add(16 * time.Millisecond))
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// linkColor is a link's words' color: the accent, or in Halo what reads.
func linkColor(t *Theme) Color {
	if t.spec().halo {
		return haloOnTint(t)
	}
	return t.Accent
}
