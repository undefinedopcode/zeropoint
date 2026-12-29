package layout

import (
	"math"
	"strings"
	"unicode/utf8"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"

	"golang.org/x/net/html/atom"
)

// How big form controls are, by Chrome's rules: a text field by its
// font's average and widest characters, a drop-down by its options, a
// date's by its parts.

// scrollbarW is a classic scrollbar's width: what a textarea and a list
// box leave room for (scrollbars themselves are overlaid).
const scrollbarW = 15

func ceil(v float32) float32 { return float32(math.Ceil(float64(v) - 1.0/1024)) }

// fieldSized says whether a control is sized by what's in it.
func fieldSized(s *style.Style) bool { return s.SaidValue("field-sizing") == "content" }

// charWidths are the average character's width in s's font and the
// widest's (at least the average), as text fields count them.
func (l *Layout) charWidths(s *style.Style) (avg, most float32) {
	m := l.Text.Metrics(l.font(s))
	if m.Avg <= 0 {
		return m.Zero, m.Zero
	}
	avg = max(m.Avg, round(m.Avg))
	return avg, max(avg, round(m.Max))
}

// inputType is the type of the <input> b is of.
func (b *Box) inputType() string { return strings.ToLower(b.Node.Attr("type")) }

// optionRow is the height of a list box's row.
func (l *Layout) optionRow(s *style.Style) float32 {
	return max(l.metrics(s).normal, 1.2*s.Font.Size) + 1
}

// controlSize is a form control's content size, as Chrome sizes them
// from their attributes and font.
func (l *Layout) controlSize(b *Box) (w, h float32) {
	r, s := b.Replaced, b.Style
	m := l.metrics(s)
	lh, em := m.lineHeight(s), s.Font.Size
	fit := fieldSized(s)
	switch r.Control {
	case "select":
		shown, all, _ := cut(r.Label, "\x00")
		if fit && ListRows(b.Node) == 1 {
			all = shown
		}
		rows, some := ListRows(b.Node), false
		for _, o := range strings.Split(all, "\x00") {
			var ow float32
			switch in, group := strings.CutPrefix(o, groupedMark); {
			case group && rows > 1:
				ow = l.labelWidth(b, in) + 18 // (indented under its group's)
			case group:
				ow = l.labelWidth(b, "    "+in)
			default:
				ow = l.labelWidth(b, o)
			}
			w = max(w, ow)
		}
		if rows > 1 {
			bold := *s
			bold.Font.Weight = 700
			for _, o := range dom.Options(b.Node) {
				some = some || !OptionHidden(o)
			}
			for c := b.Node.FirstChild; c != nil; c = c.Next {
				if cs := style.Of(c); c.Is(atom.Optgroup) {
					some = some || cs == nil || cs.Display.Kind != style.DisplayNone
				}
				if c.Is(atom.Optgroup) {
					w = max(w, l.measure(c.Attr("label"), &bold))
				}
			}
			if !some {
				return scrollbarW, float32(rows) * (l.optionRow(s) - 1)
			}
			return w + 4 + scrollbarW, float32(rows) * l.optionRow(s)
		}
		if s.Appearance == "none" {
			return ceil(w), max(lh, m.a+m.d)
		}
		return ceil(w) + 20, m.a + m.d + 2
	case "textarea":
		cols, rows := attrInt(b.Node, "cols", 20), attrInt(b.Node, "rows", 2)
		bar := textBar(s)
		if fit {
			if r.Label == "" {
				return 1, lh
			}
			for _, ln := range strings.Split(r.Label, "\n") {
				w = max(w, l.measure(ln, s))
			}
			return ceil(w) + bar, lh * float32(strings.Count(r.Label, "\n")+1)
		}
		avg, _ := l.charWidths(s)
		return ceil(avg*float32(cols)) + bar, float32(rows) * lh
	}
	h = max(lh, m.normal)
	switch b.inputType() {
	case "file":
		return ceil(34 * m.tm.Zero), max(lh, l.fileButton(b.Node))
	case "date", "datetime-local", "month", "week", "time":
		h = max(h+2, em+4)
		if b.inputType() == "time" {
			h = max(h, 1.05*em+6)
		}
		if l.DateWidth == nil {
			return 8*em + 10, h
		}
		return l.DateWidth(b.Node, em, func(t string) float32 { return l.measure(t, s) }), h
	case "number":
		if fit {
			return max(1, l.measure(r.Label, s)) + 15, h
		}
	default:
		if fit {
			return max(1, l.measure(r.Label, s)), h
		}
	}
	size := 20
	switch b.inputType() {
	case "number":
	default:
		size = attrInt(b.Node, "size", 20)
	}
	avg, most := l.charWidths(s)
	return ceil(avg*float32(size) + most - avg), h
}

// fileButton is the height of file input n's button, with its margins, as
// its ::file-selector-button has it; 0 if it isn't shown.
func (l *Layout) fileButton(n *dom.Node) float32 {
	c := style.Of(n)
	if c == nil {
		return 0
	}
	s := c.Pseudo("file-selector-button")
	if s == nil || s.Display.Kind == style.DisplayNone {
		return 0
	}
	edges := s.Padding[0].Resolve(0) + s.Padding[2].Resolve(0) + s.Border[0].Width + s.Border[2].Width
	h := l.metrics(s).lineHeight(s) + edges
	if !s.Height.IsAuto() && !s.Height.HasPct() {
		if h = s.Height.Resolve(0); s.BoxSizing != "border-box" {
			h += edges
		}
	}
	return max(h, edges) + s.Margin[0].Resolve(0) + s.Margin[2].Resolve(0)
}

// textBar is the room a textarea leaves for its scrollbar.
func textBar(s *style.Style) float32 {
	if s.OverflowY == "hidden" || s.OverflowY == "clip" {
		return 0
	}
	return scrollbarW
}

// textRows is the height of a textarea's text wrapped in a content box
// w wide.
func (l *Layout) textRows(b *Box, w float32) float32 {
	s := b.Style
	room, rows := w-textBar(s), 0
	for _, ln := range strings.Split(b.Replaced.Label, "\n") {
		rows++
		x := float32(0)
		for ln != "" {
			i := strings.IndexByte(ln, ' ')
			for i >= 0 && i+1 < len(ln) && ln[i+1] == ' ' {
				i++
			}
			word := ln
			if i >= 0 {
				word = ln[:i+1]
			}
			ln = ln[len(word):]
			ink := l.measure(strings.TrimRight(word, " "), s)
			if x > 0 && x+ink > room+0.05 {
				rows, x = rows+1, 0
			}
			if ink > room && room > 0 && ink > 0 {
				// (a word too long is broken)
				per := max(1, float32(math.Floor(float64(room/ink)*float64(utf8.RuneCountInString(strings.TrimRight(word, " "))))))
				n := float32(math.Ceil(float64(float32(utf8.RuneCountInString(strings.TrimRight(word, " "))) / per)))
				rows += int(n) - 1
				x = ink - (n-1)*per*ink/float32(utf8.RuneCountInString(word))
				continue
			}
			x += l.measure(word, s)
		}
	}
	return float32(rows) * l.metrics(s).lineHeight(s)
}
