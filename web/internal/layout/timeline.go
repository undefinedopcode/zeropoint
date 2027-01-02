package layout

import (
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Where scrollers are, and things in them, for scroll and view timelines:
// as the page is laid out, whatever's scrolled, transformed or stuck.

// ScrollAxis is a scroller on one axis, from where it starts.
type ScrollAxis struct {
	At, Most   float64    // how far it's scrolled, and may be
	Port       float64    // its size
	Pad        [2]float64 // its scroll-padding, at the start and the end
	horizontal bool
	flip       bool // it starts at the right, or the bottom
	from       float64
}

// scrolls says whether b is a scroll container.
func scrolls(b *Box) bool {
	if b.Style == nil || b.Kind == Inline {
		return false
	}
	in := func(o string) bool { return o != "visible" && o != "clip" && o != "" }
	if !in(b.Style.OverflowX) && !in(b.Style.OverflowY) {
		return false
	}
	return !viewports(b)
}

// ScrollsOn says whether b scrolls across (horizontal) or down.
func ScrollsOn(b *Box, horizontal bool) bool {
	if !scrolls(b) {
		return false
	}
	s := seenStyle(b)
	o, clip := s.OverflowY, uint8(2)
	if horizontal {
		o, clip = s.OverflowX, 1
	}
	return o != "visible" && o != "clip" && uint8(s.OverflowClip)&clip == 0
}

// AcrossAxis says whether axis (block, inline, x or y) runs across c (nil:
// the viewport).
func (pg *Page) AcrossAxis(c *Box, axis string) bool {
	s := pg.rootStyle()
	if c != nil {
		s = seenStyle(c)
	}
	vertical := s != nil && s.WritingMode != "" && s.WritingMode != "horizontal-tb"
	switch axis {
	case "x":
		return true
	case "y":
		return false
	case "inline":
		return !vertical
	}
	return vertical
}

// viewports says whether b's overflow is the viewport's.
func viewports(b *Box) bool {
	if b.Style != nil && rowish(b.Style.Display.Kind) {
		return true // (a table's rows and columns, and groups of them, have no overflow)
	}
	if b.Node == nil {
		return false
	}
	if b.Node.Is(atom.Html) {
		return true
	}
	if !b.Node.Is(atom.Body) {
		return false
	}
	for n := b.Node.Prev; n != nil; n = n.Prev {
		if n.Is(atom.Body) {
			return false // (a page's first body's, shown or not)
		}
	}
	return !hasContain(b) && b.Parent != nil && b.Parent.Style != nil && b.Parent.Node != nil && b.Parent.Node.Is(atom.Html) && !hasContain(b.Parent) &&
		b.Parent.Style.OverflowX == "visible" && b.Parent.Style.OverflowY == "visible"
}

// rowish says whether k is a table's row, column, or group of them.
func rowish(k style.DisplayKind) bool {
	switch k {
	case style.DisplayTableRow, style.DisplayTableRowGroup, style.DisplayTableHeaderGroup, style.DisplayTableFooterGroup,
		style.DisplayTableColumn, style.DisplayTableColumnGroup:
		return true
	}
	return false
}

// ScrollParent is the nearest scroll container b's placed in (nil: the
// viewport).
func (pg *Page) ScrollParent(b *Box) *Box {
	for b != nil {
		if isAbs(b) {
			b = containingBlock(b)
		} else {
			b = b.Parent
		}
		if b == nil || b == pg.Root {
			return nil
		}
		if b.Node != nil && b.Pseudo == "" && scrolls(b) {
			return b
		}
	}
	return nil
}

// ScrollAxisOf is scroller c (nil: the viewport, scrolled to vx, vy) on an
// axis (block, inline, x or y); false if it doesn't scroll.
func (pg *Page) ScrollAxisOf(c *Box, axis string, vx, vy float32) (a ScrollAxis, ok bool) {
	pg.settled()
	var s *style.Style
	if c == nil {
		s = pg.rootStyle()
	} else {
		if !scrolls(c) {
			return a, false
		}
		s = seenStyle(c)
	}
	mode := ""
	if s != nil {
		mode = s.WritingMode
	}
	a.horizontal = pg.AcrossAxis(c, axis)
	if c != nil && !ScrollsOn(c, a.horizontal) {
		return a, false
	}
	var x, y, w, h, mx, my, sx, sy float32
	if c == nil {
		w, h = pg.W, pg.H
		mx, my = max(0, pg.Width+pg.Left-pg.W), max(0, pg.Height-pg.H)
		if pg.RightOrigin() {
			mx = -max(0, pg.Width+pg.Left-pg.W)
		}
		sx, sy = vx, vy
	} else {
		x, y, w, h = paddingBox(c)
		w, h = Client(c)
		mx, my = Reach(c)
		if s.OverflowX == "clip" || s.OverflowX == "visible" {
			mx = 0
		}
		if s.OverflowY == "clip" || s.OverflowY == "visible" {
			my = 0
		}
		sx, sy = pg.scrollOf(c)
	}
	pad := func(i int, of float32) float64 {
		if s == nil || s.ScrollPadding[i].Kind == style.Auto {
			return 0
		}
		return float64(max(0, s.ScrollPadding[i].Resolve(of)))
	}
	if a.horizontal {
		a.flip = mx < 0 || mode == "vertical-rl" && c == nil && pg.RightOrigin() || c != nil && scrollsLeft(c)
		a.At, a.Most, a.Port, a.from = float64(abs(sx)), float64(abs(mx)), float64(w), float64(x)
		a.Pad = [2]float64{pad(3, w), pad(1, w)}
	} else {
		a.At, a.Most, a.Port, a.from = float64(abs(sy)), float64(abs(my)), float64(h), float64(y)
		a.Pad = [2]float64{pad(0, h), pad(2, h)}
		a.flip = my < 0
	}
	if a.flip {
		a.Pad[0], a.Pad[1] = a.Pad[1], a.Pad[0]
	}
	return a, true
}

func scrollsLeft(c *Box) bool {
	right, _ := startsAt(c)
	return right
}

// Place is where a box at x, y, w by h is along a scroller, from where it
// starts, unscrolled, and its size.
func (a ScrollAxis) Place(x, y, w, h float32) (at, size float64) {
	at, size = float64(y), float64(h)
	if a.horizontal {
		at, size = float64(x), float64(w)
	}
	at -= a.from
	if a.flip {
		at = a.Port - at - size
	}
	return at, size
}
