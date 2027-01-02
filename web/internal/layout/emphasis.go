package layout

import (
	"math"
	"unicode"

	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Emphasis marks (text-emphasis): a mark half the text's size over or
// under each of its characters. A line whose marks reach past it is moved
// down (or the next is), but for what its neighbour's leading, or the
// block's padding or margin, has room for.

// emphasisMark is what a style's text is marked with.
type emphasisMark struct {
	glyphs []text.Glyph
	w      float32
	dy     float32 // its baseline below the text's
}

type markKey struct {
	s    *style.Style
	mode string
}

// emphasized says whether s's text has marks.
func emphasized(s *style.Style) bool { return s.Emphasis.Style != "" }

// lineMode is the writing mode text box b is laid out in ("" for
// horizontal).
func (l *Layout) lineMode(b *Box) string {
	if !l.turned {
		return ""
	}
	for q := b; q != nil; q = q.Parent {
		if q.vwrap && q.Parent != nil && q.Parent.Style != nil {
			if wm := flowOf(q.Parent); turn(wm) != 0 {
				return wm
			}
			return ""
		}
	}
	return ""
}

// marksUnder says whether s's marks go under its lines (in vertical text,
// at the side that's the bottom of them).
func marksUnder(s *style.Style, mode string) bool {
	switch turn(mode) {
	case 1:
		return s.Emphasis.Left
	case -1:
		return !s.Emphasis.Left
	}
	return s.Emphasis.Under
}

// markOf is what s's text is marked with, nil for nothing.
func (l *Layout) markOf(s *style.Style, m lm, b *Box) *emphasisMark {
	mode := l.lineMode(b)
	k := markKey{s, mode}
	if e, ok := l.marks[k]; ok {
		return e
	}
	var e *emphasisMark
	if r := s.Emphasis.Mark(mode == "vertical-rl" || mode == "vertical-lr"); r != 0 {
		f := l.font(s)
		f.Size /= 2
		if blk := l.Text.Shape(string(r), f); len(blk.Lines) > 0 {
			tm := l.Text.Metrics(f)
			e = &emphasisMark{glyphs: blk.Lines[0].Glyphs, w: blk.Lines[0].Width, dy: -m.a - round(tm.Descent)}
			if s.Standing != "" {
				half := (round(tm.Ascent) + round(tm.Descent)) / 2
				if e.dy = -m.a - half; marksUnder(s, mode) {
					e.dy = m.d + half
				}
			} else if marksUnder(s, mode) {
				e.dy = m.d + round(tm.Ascent)
			}
		}
	}
	if l.marks == nil {
		l.marks = map[markKey]*emphasisMark{}
	}
	l.marks[k] = e
	return e
}

// lineRoom is what a line has round its text: how far marks reach past
// its top and bottom, and the leading there that a neighbour's marks
// can use.
type lineRoom struct{ over, under, above, below float32 }

// room measures a line's boxes, from top to bot round its baseline.
func (l *Layout) room(it *ifc, boxes []lbox, top, bot float32) lineRoom {
	var r lineRoom
	t, b := bot, top // its content's
	for i := range boxes {
		bx := &boxes[i]
		if bx.note {
			r.over = max(r.over, top-(bx.shift-bx.up))
			r.under = max(r.under, bx.shift+bx.down-bot)
			t, b = min(t, bx.shift-bx.up), max(b, bx.shift+bx.down)
			continue
		}
		if bx.atomic {
			t, b = min(t, bx.shift+bx.top), max(b, bx.shift+bx.bot)
			continue
		}
		if !bx.text {
			continue
		}
		up, down := bx.ems[0], bx.ems[1]
		if emphasized(bx.s) {
			box := it.root
			if bx.item >= 0 {
				box = it.items[bx.item].box
			}
			mark := round(bx.s.Font.Size / 2)
			if marksUnder(bx.s, l.lineMode(box)) {
				down += mark
				r.under = max(r.under, bx.shift+down-bot)
			} else {
				up += mark
				r.over = max(r.over, top-(bx.shift-up))
			}
		}
		t, b = min(t, bx.shift-up), max(b, bx.shift+down)
	}
	r.above, r.below = max(0, t-top), max(0, bot-b)
	return r
}

// roomOver is the room above block b's first line that its marks can use.
func roomOver(b *Box) float32 {
	for p := b; p != nil; p = p.Parent { // (they're laid out again when it's otherwise)
		p.marksUp = true
		if p.ahead {
			break // (ahead tells the rest)
		}
	}
	r := b.P[0]
	if b.Kind == Block && b.B[0] == 0 && !bfcRoot(b, b.Parent == nil) {
		r += max(0, b.M[0], b.above) + b.before
	}
	return r
}

// roomUnder is the leading at the end of block b's last line, which has
// below, if what follows b can use it.
func roomUnder(b *Box, below float32) float32 {
	if b.B[2] != 0 || b.P[2] != 0 || !b.Style.Height.IsAuto() || bfcRoot(b, b.Parent == nil) {
		return 0
	}
	return below
}

// emphasis draws the marks of a fragment's text (its glyphs a to b), in
// c, moved by ox, oy.
func (pt *painter) emphasis(f *Frag, a, b int, c style.Color, ox, oy float32) {
	m := f.mark
	if m == nil || c.A <= 0 || len(f.Glyphs) == 0 {
		return
	}
	t := pt.t
	y := t.Y + (f.Baseline+m.dy+oy+pt.dy)*t.Scale
	rs := []rune(f.Text)
	for i := a; i < min(b, len(f.Glyphs)); {
		// A cluster's glyphs, and the characters they're for.
		cl := f.Glyphs[i].Cluster
		j := i + 1
		for j < len(f.Glyphs) && f.Glyphs[j].Cluster == cl {
			j++
		}
		x0, x1 := glyphSpan(f, i, j)
		from, to := cl-int(f.C0), len(rs)
		if j < len(f.Glyphs) {
			to = f.Glyphs[j].Cluster - int(f.C0)
		}
		i = j
		if from < 0 || to > len(rs) || from >= to {
			continue
		}
		var chars []rune
		for k, r := range rs[from:to] {
			if k == 0 || !unicode.In(r, unicode.M, unicode.Cf) {
				chars = append(chars, r)
			}
		}
		w := (x1 - x0) / float32(len(chars))
		for k, r := range chars {
			if !style.Emphasized(r) {
				continue
			}
			if f.RTL {
				k = len(chars) - 1 - k
			}
			x := f.X + x0 + w*(float32(k)+0.5) - m.w/2
			t.Text.DrawGlyphs(t.List, m.glyphs, t.X+(x+ox+pt.dx)*t.Scale, y, t.Scale, rc(c), t.Opacity)
		}
	}
}

func upTo(v float32) float32 { return float32(math.Ceil(float64(v) - 1e-3)) }
