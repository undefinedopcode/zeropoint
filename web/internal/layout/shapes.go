package layout

import (
	"strings"
	"unicode"

	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Shaping across elements. Text beside other text in the same font, with
// no edge between, is shaped as one with it: they kern, and make
// ligatures. Beside text in another font or past an edge (a margin, a
// border, vertical-align) its letters only join, as Arabic's do; past an
// atomic box, a break or an isolate they don't.

// maxShaped is how many characters are shaped as one: a change to any
// shapes them all again.
const maxShaped = 2048

// shapeAll shapes the text items.
func (l *Layout) shapeAll(it *ifc) {
	var group []int   // items shaped as one
	var ts text.Style // in this
	var spacing [2]float32
	var before rune             // what's before it, to join to
	joint, seen := false, false // the next goes on from the last; can see it
	flush := func(after rune) {
		if len(group) == 0 {
			return
		}
		ts.Before, ts.After = 0, 0
		a, b := it.items[group[0]].from, it.items[group[len(group)-1]].to
		if before != 0 && joins(it.edgeLetter(a, 1, b)) {
			ts.Before = before
		}
		if after != 0 && joins(it.edgeLetter(b-1, -1, a-1)) {
			ts.After = after
		}
		l.shapeGroup(it, group, ts)
		group = group[:0]
	}
	// One character of a vertical line (text-combine-upright) goes with
	// nothing. (First: what's beside it asks what it is.)
	alone := func(in *item) bool {
		return in.s.Standing != "" && in.s.SaidValue("text-combine-upright") == "all"
	}
	for i := range it.items {
		if in := &it.items[i]; in.kind == itText && alone(in) {
			f := l.font(in.s)
			f.Dir = it.dirOf(in)
			l.shapeItem(it, in, f, nil)
		}
	}
	for i := range it.items {
		in := &it.items[i]
		switch in.kind {
		case itText:
			if alone(in) {
				flush(0)
				joint, seen = false, false
				continue
			}
			f := l.font(in.s)
			f.Dir = it.dirOf(in)
			sp := [2]float32{in.s.LetterSpacing, in.s.WordSpacing}
			joint = joint && !in.box.wbr
			if joint && len(group) > 0 && f == ts && sp == spacing && in.to-it.items[group[0]].from <= maxShaped {
				group = append(group, i)
				seen = true
				continue
			}
			var last, next rune
			if seen && in.from > 0 {
				if r := it.edgeLetter(in.from-1, -1, max(-1, in.from-9)); joins(r) {
					last = r
				}
				if r := it.edgeLetter(in.from, 1, in.from+8); joins(r) {
					next = r
				}
			}
			flush(next)
			before, ts, spacing = last, f, sp
			group = append(group, i)
			joint, seen = !in.box.wbr, true
		case itOpen, itClose:
			switch bidiStyle(in.s) {
			case "normal":
			case "embed", "bidi-override":
				joint = false
			default:
				joint, seen = false, false
			}
			if in.s.VerticalAlign.Keyword != "baseline" || edged(in.box, in.kind == itClose) {
				joint = false
			}
		case itOOF:
			joint = false
		default:
			joint, seen = false, false
		}
		if !seen {
			flush(0)
		}
	}
	flush(0)
}

// shapeGroup shapes items, in ts, as one.
func (l *Layout) shapeGroup(it *ifc, items []int, ts text.Style) {
	if len(items) > 1 && ts.Size > 0 {
		from := it.items[items[0]].from
		ends := make([]int, len(items))
		for i, k := range items {
			ends[i] = it.items[k].to - from
		}
		str := strings.ReplaceAll(string(it.runes[from:from+ends[len(ends)-1]]), "\t", " ")
		if ps := l.Text.ShapeParts(str, ts, ends); ps != nil {
			for i, k := range items {
				l.shapeItem(it, &it.items[k], ts, ps[i])
			}
			return
		}
	}
	for _, k := range items {
		l.shapeItem(it, &it.items[k], ts, nil)
	}
}

// edged says whether inline box b has a margin, border or padding where it
// starts (or, end, ends).
func edged(b *Box, end bool) bool {
	if end && b.NoEnd || !end && b.NoStart {
		return false
	}
	s := b.Style
	side := 3
	if end != (s.Direction == "rtl") {
		side = 1
	}
	return s.Margin[side] != (style.Length{}) && s.Margin[side].Resolve(100) != 0 || s.Padding[side].Resolve(100) != 0 ||
		s.Border[side].Style != "none" && s.Border[side].Style != "hidden" && s.Border[side].Width > 0
}

// edgeLetter is the first character from i on (by step, up to end) that
// says how letters join: marks don't. 0 for none.
func (it *ifc) edgeLetter(i, step, end int) rune {
	for ; i != end && i >= 0 && i < len(it.runes); i += step {
		if r := it.runes[i]; r == 0x200c || r == 0x200d || !unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) {
			return r
		}
	}
	return 0
}

// joins says whether r joins the letters beside it.
func joins(r rune) bool { return r == 0x200d || r >= 0x600 && cursive(r) }
