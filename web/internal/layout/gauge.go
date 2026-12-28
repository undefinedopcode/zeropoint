package layout

import (
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// <progress> and <meter>. One the page hasn't styled is drawn as Chrome
// draws it; one it has (appearance: none, a background, a border) is made
// of boxes the page's rules reach: a track (::-webkit-progress-bar,
// ::-webkit-meter-bar) and in it the part that's full
// (::-webkit-progress-value, ::-webkit-meter-optimum-value…).

// isGauge says whether n is a <progress> or a <meter>.
func isGauge(n *dom.Node) bool {
	return n != nil && n.Namespace == "" && (n.Is(atom.Progress) || n.Is(atom.Meter))
}

// drawnGauge says whether b's a progress bar or meter drawn as the
// browser's own.
func drawnGauge(b *Box) bool {
	return b.Pseudo == "" && isGauge(b.Node) && b.Style.Appearance != "none" && !b.Style.AuthorBox
}

// gauge makes the boxes of a styled progress bar or meter, n.
func (b *builder) gauge(n *dom.Node, c *style.Computed) []*Box {
	bar, value := "-webkit-progress-bar", "-webkit-progress-value"
	if n.Is(atom.Meter) {
		bar, value = "-webkit-meter-bar", [...]string{"-webkit-meter-optimum-value",
			"-webkit-meter-suboptimum-value", "-webkit-meter-even-less-good-value"}[dom.MeterLevel(n)]
	}
	track := b.part(n, c, bar, nil)
	if track == nil {
		return nil
	}
	if f, ok := dom.GaugeFull(n); ok {
		if v := b.part(n, c, value, func(s *style.Style) {
			full := style.Length{Kind: style.Fixed, Pct: float32(f) * 100}
			if turn(s.WritingMode) != 0 {
				s.Height = full
			} else {
				s.Width = full
			}
		}); v != nil {
			track.Children, v.Parent = []*Box{v}, track
		}
	}
	return []*Box{track}
}

// part is the box of n's pseudo-element name, its style changed by set.
func (b *builder) part(n *dom.Node, c *style.Computed, name string, set func(*style.Style)) *Box {
	s := *c.GeneratedStyle(name)
	if s.Display.Kind == style.DisplayNone {
		return nil
	}
	if set != nil {
		set(&s)
	}
	return &Box{Node: n, Style: &s, Pseudo: name, Anonymous: true, Kind: Block}
}

// drawGauge draws b's bar as Chrome's own: a pill half as tall as its
// box, full from its start as far as its value; one that doesn't know how
// far it is has a fifth of it go to and fro.
func (pt *painter) drawGauge(b *Box) {
	x, y, w, h := b.X+pt.dx, b.Y+pt.dy, b.W, b.H
	if w <= 0 || h <= 0 {
		return
	}
	n, s, meter := b.Node, b.Style, b.Node.Is(atom.Meter)
	c := style.Of(n)
	dark := c != nil && c.UsedDark()
	track, rim := zp.RGB(0xef, 0xef, 0xef), zp.RGBA(118, 118, 118, 0.5)
	if meter {
		rim = zp.RGB(0xcb, 0xcb, 0xcb)
	}
	if dark {
		track, rim = zp.RGB(0x3b, 0x3b, 0x3b), zp.RGB(0x85, 0x85, 0x85)
	}
	var fill zp.Color
	mode := 0
	if dark {
		mode = 1
	}
	switch {
	case meter:
		fill = [2][3]zp.Color{{zp.RGB(0x10, 0x7c, 0x10), zp.RGB(0xff, 0xb9, 0x00), zp.RGB(0xd8, 0x3b, 0x01)},
			{zp.RGB(0x74, 0xb3, 0x74), zp.RGB(0xf2, 0xc8, 0x12), zp.RGB(0xe9, 0x83, 0x5e)}}[mode][dom.MeterLevel(n)]
	case s.AccentColor != nil:
		fill = zc(*s.AccentColor)
	case dark:
		fill = zp.RGB(0x99, 0xc8, 0xff)
	default:
		fill = zp.RGB(0x00, 0x75, 0xff)
	}
	// Upright, it's full from the top; in a turned block, as it's laid out.
	up := turn(s.WritingMode) != 0
	if up {
		w, h = h, w
	}
	bh := h / 2
	off := (h - bh) / 2
	r := bh / 2
	// at is a part of the bar: from along it, long of it.
	at := func(from, long float32) (float32, float32, float32, float32) {
		if up {
			return x + off, y + from, bh, long
		}
		return x + from, y + off, long, bh
	}
	bx, by, bw, bh2 := at(0, w)
	pill := [4]float32{r, r, r, r}
	pt.p.Box(bx, by, bw, bh2, zp.BoxStyle{Fill: track, Radius: pill})
	from, part, round := float32(0), float32(0), float32(0)
	if f, ok := dom.GaugeFull(n); ok {
		part = w * float32(f)
	} else if !meter {
		part, round = w/5, r
		if pt.pg.Clock != nil {
			const there = 1500 * time.Millisecond
			t := float32(pt.pg.Clock().UnixNano()%int64(2*there)) / float32(there)
			from = (w - part) * min(t, 2-t)
		}
	}
	if s.Direction == "rtl" {
		from = w - part - from
	}
	if part > 0 {
		cx, cy, cw, ch := at(from, part)
		pt.p.Clip(cx, cy, cw, ch, round, func() {
			pt.p.Box(bx, by, bw, bh2, zp.BoxStyle{Fill: fill, Radius: pill})
		})
	}
	pt.p.Box(bx, by, bw, bh2, zp.BoxStyle{Border: rim, BorderWidth: 1, Radius: pill})
}
