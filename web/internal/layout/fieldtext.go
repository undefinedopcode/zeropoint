package layout

import (
	"reflect"
	"strings"
	"time"
	"unicode/utf16"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// FieldText lays out the text of an <input> or <textarea> (or its
// placeholder) as the page's text is, in the element's style, for the
// control that edits it. It's made on the page's goroutine and used on
// the window's: it has its own copy of what it needs.
type FieldText struct {
	root style.Style
	lang string
	deco []Deco
	w    float32
	fams map[string]string // the page's web fonts among its families
	dots bool              // cut short with an ellipsis
	key  uint64
}

// NewFieldText is s's text in a field w wide, of one line (an <input>'s)
// or more. fonts changes when the page's fonts do, which web gives (as
// Layout.WebFont).
func NewFieldText(ts *text.System, s *style.Style, lang string, w float32, oneLine, dots bool, web func(style.Font, string) string, fonts int) *FieldText {
	f := &FieldText{root: *s, lang: lang, w: w, fams: map[string]string{}, dots: dots}
	r := &f.root
	if !s.TextDecoration.None() {
		f.deco = []Deco{decoOf(s, s.Font.Size)}
	}
	// Its spaces and new lines are kept, whatever its white-space says.
	if !r.PreservesSpaces() {
		r.WhiteSpaceCollapse = "preserve"
	}
	if oneLine {
		r.WhiteSpaceCollapse, r.TextWrap = "preserve", "nowrap"
	}
	if web != nil {
		fontStyleWith(r.Font, func(of style.Font, fam string) string {
			f.fams[fam] = web(of, fam)
			return f.fams[fam]
		})
	}
	if oneLine && r.LineHeight.Kind != style.LineNormal && ts != nil {
		// (an input's lines are no closer than its font has them)
		l := f.layout(ts)
		if m := l.metrics(r); m.lineHeight(r) < m.normal {
			r.LineHeight = style.LineHeight{}
		}
	}
	h := hashValue(0x51e1d, reflect.ValueOf(r).Elem())
	h = mixB(mixF(mixStr(mix(h, uint64(fonts)), lang), w), dots)
	for _, d := range f.deco {
		h = hashValue(h, reflect.ValueOf(d))
	}
	f.key = h
	return f
}

// Key is the same for two that lay text out the same.
func (f *FieldText) Key() uint64 { return f.key }

func (f *FieldText) layout(ts *text.System) *Layout {
	return &Layout{Text: ts, WebFont: func(_ style.Font, fam string) string { return f.fams[fam] }}
}

// Extent is how wide and how tall the field's text comes to be, from where
// it starts: its right, right to left (past there it isn't scrolled to).
// ink is how far down its letters go, which may be out of their lines.
func (f *FieldText) Extent(ts *text.System, value string) (w, h, ink float32) {
	for i, line := range strings.Split(value, "\n") {
		for _, r := range f.Rows(ts, line, i == 0, 1) {
			ink = max(ink, h+r.CaretTop+r.CaretHeight)
			h += r.Height
			if f.root.Direction == "rtl" {
				w = max(w, f.w-r.Line.Left())
			} else {
				w = max(w, r.Line.Width)
			}
		}
	}
	return w, h, ink
}

// Caret is where the caret before rune i of the field's text is, from where
// the text starts, and how tall it is.
func (f *FieldText) Caret(ts *text.System, value string, i int) (x, y, h float32) {
	var top float32
	for k, line := range strings.Split(value, "\n") {
		rows := f.Rows(ts, line, k == 0, 1)
		for j, r := range rows {
			// (at the end of a row that's broken, it's on the next)
			if i < r.Line.Runes || i == r.Line.Runes && j == len(rows)-1 {
				return r.Line.CaretX(i), top + r.CaretTop, r.CaretHeight
			}
			i -= r.Line.Runes
			top += r.Height
		}
		i-- // (the new line)
	}
	return 0, top, 0
}

// Rows lays out a line of the field's text (what's between two new
// lines; first: its first), scale device pixels to the page's.
func (f *FieldText) Rows(ts *text.System, line string, first bool, scale float32) []text.Row {
	l := f.layout(ts)
	l.intrinsic, l.heights, l.wants = map[widthKey][2]float32{}, map[hkey]float32{}, nil
	str := line
	if str == "" {
		str = "\u200b" // (where it would be)
	}
	s := &f.root
	root := &Box{Kind: Block, Style: s, lang: f.lang, goesOn: !first && !s.IndentEach}
	child := &Box{Kind: Text, Style: s, Text: str, Anonymous: true, Deco: f.deco, Parent: root}
	root.Children = []*Box{child}
	lines := l.lines(l.ifcOf(root, false), f.w, -1, nil, 0, 0)
	if f.dots {
		for i, ln := range lines {
			l.cutLine(root, ln, i == 0, 0, lineEnd(s), false)
		}
	}

	// The runes by their offsets, and which line each is on: the one
	// that has it, or the one before if none does (a space dropped at its
	// end, a soft hyphen).
	runes := []rune(line)
	at := make([]int32, len(runes)+1)
	for i, r := range runes {
		at[i+1] = at[i] + int32(max(1, utf16.RuneLen(r)))
	}
	of := make(map[int32]int, len(at))
	for i, o := range at {
		of[o] = i
	}
	starts := make([]int, len(lines)+1)
	starts[len(lines)] = len(runes)
	for i := len(lines) - 1; i > 0; i-- {
		starts[i] = starts[i+1]
		for j := range lines[i].Frags {
			if fr := &lines[i].Frags[j]; fr.Kind == FragText && !fr.extra {
				for _, o := range fr.Src {
					if r, ok := of[o]; ok {
						starts[i] = min(starts[i], r)
					}
				}
			}
		}
	}

	m := l.metrics(s)
	out := make([]text.Row, 0, len(lines))
	for i, ln := range lines {
		from, to := starts[i], max(starts[i], starts[i+1])
		cells := make([]text.Cell, to-from)
		has := make([]bool, to-from)
		var glyphs []text.Glyph
		var texts []Frag
		start := ln.X
		if s.Direction == "rtl" {
			start += ln.W
		}
		for j := range ln.Frags {
			fr := ln.Frags[j]
			if fr.Kind != FragText {
				continue
			}
			if line == "" {
				start = ln.X + fr.X
				continue
			}
			x := ln.X + fr.X
			for k := range fr.Src {
				r, ok := of[fr.Src[k]]
				if r -= from; !ok || r < 0 || r >= len(cells) || fr.extra {
					continue
				}
				a, b := x+runeX(&fr, k), x+runeX(&fr, k+1)
				if has[r] { // (one of the letters its case made of it)
					cells[r].To = b
					continue
				}
				cells[r], has[r] = text.Cell{From: a, To: b, RTL: fr.RTL}, true
			}
			if fr.hidden {
				continue
			}
			for _, g := range fr.Glyphs {
				c := g.Cluster - int(fr.C0)
				g.Cluster = -1
				if c >= 0 && c < len(fr.Src) && !fr.extra {
					if r, ok := of[fr.Src[c]]; ok {
						g.Cluster = r - from
					}
				}
				g = g.Shift(x, fr.Baseline-ln.Baseline)
				glyphs = append(glyphs, g)
			}
			texts = append(texts, fr)
		}
		// What's not drawn is where what's before it ends.
		end := start
		if len(cells) > 0 {
			for k := range cells {
				if has[k] {
					end = cells[k].From
					break
				}
			}
		}
		for k := range cells {
			if !has[k] {
				cells[k] = text.Cell{From: end, To: end, RTL: k > 0 && cells[k-1].RTL}
			}
			end = cells[k].To
		}
		row := text.Row{
			Line: text.Compose(cells, end, glyphs, scale, ln.Baseline*scale, ln.H*scale),
			Top:  ln.Y * scale, Height: ln.H * scale,
			CaretTop: (ln.Baseline - m.a) * scale, CaretHeight: (m.a + m.d) * scale,
		}
		if len(texts) > 0 && (len(s.TextShadow) > 0 || len(f.deco) > 0) {
			row.Adorn = f.adorn(ts, texts, ln, scale)
		}
		out = append(out, row)
	}
	return out
}

// adorn is a row's Row.Adorn: its texts' shadows and lines.
func (f *FieldText) adorn(ts *text.System, texts []Frag, ln *Line, scale float32) func(*render.List, float32, float32, float32, bool) {
	return func(l *render.List, x, y, opacity float32, over bool) {
		t := canvasx.Target{List: l, Text: ts, X: x + ln.X*scale, Y: y, Scale: scale, Opacity: opacity}
		pt := &painter{pg: &Page{}, t: t, vw: 1e6, vh: 1e6}
		p := canvasx.NewPainter(l, ts, 1e6, 1e6, scale, time.Time{}, true)
		canvasx.Rescale(p, t.X, t.Y, scale)
		pt.p = p.(*zp.Painter)
		for i := range texts {
			fr := &texts[i]
			if over {
				pt.decorations(fr, true, nil)
				continue
			}
			sh := fr.Box.Style.TextShadow
			for k := len(sh) - 1; k >= 0; k-- {
				if sh[k].Color.A > 0 {
					pt.textShadow(fr, sh[k])
				}
			}
			pt.decorations(fr, false, nil)
		}
	}
}

// Pieces are where the field's text from rune a to b is, from where the text
// starts: each row's, with the spaces that hang at the end of a broken one,
// and a new line, apart.
func (f *FieldText) Pieces(ts *text.System, value string, a, b int) (out [][4]float32) {
	var top float32
	at := 0
	for k, line := range strings.Split(value, "\n") {
		rs := []rune(line)
		rows := f.Rows(ts, line, k == 0, 1)
		start := 0
		for j, r := range rows {
			n := r.Line.Runes
			put := func(from, to int) {
				from, to = max(from, a-at-start), min(to, b-at-start)
				if from < to {
					x0, x1 := r.Line.CaretX(from), r.Line.CaretX(to)
					out = append(out, [4]float32{min(x0, x1), top + r.CaretTop, max(x0, x1) - min(x0, x1), r.CaretHeight})
				}
			}
			end := n
			if j < len(rows)-1 {
				for end > 0 && start+end <= len(rs) && rs[start+end-1] == ' ' {
					end--
				}
			}
			put(0, end)
			put(end, n)
			if last := j == len(rows)-1; last && at+start+n >= a && at+start+n < b && at+start+n < len([]rune(value)) {
				out = append(out, [4]float32{r.Line.CaretX(n), top + r.CaretTop, 0, r.CaretHeight})
			}
			start += n
			top += r.Height
		}
		at += len(rs) + 1
	}
	return out
}
