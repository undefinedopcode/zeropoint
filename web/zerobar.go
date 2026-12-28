package web

import (
	"strings"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// Scrollbars: the page's own and scrolled boxes' can be dragged by their
// thumbs, and a press on a track pages toward it; the one the pointer's
// on (or holds) is drawn wider. A press on one is the scrollbar's: the
// page sees nothing of it, as with a browser's own scrollbars.

const barPage = 0.875 // how much of the view a press on a track pages by

// barHold is a scrollbar the pointer holds, by its thumb or its track.
type barHold struct {
	node   *dom.Node // nil: the page's own
	grab   float32   // where on the thumb it was taken, from its top
	top    float32   // the track's top, in the view
	span   float32   // how far the thumb moves along it
	rng    float32   // how far it scrolls
	paging bool      // pressed on the track: dragging doesn't move it
	size   *sizeHold // it's the corner the box is resized by
}

// barHot is the scrollbar the pointer's on (or holds), drawn wider.
type barHot struct {
	on   bool
	node *dom.Node // nil: the page's own
	grip zp.Cursor // it's a grip: its cursor (0: a scrollbar)
}

// pageBar is the page's own scrollbar, if it has one, in the view.
func (z *Zero) pageBar() (layout.Bar, bool) {
	h := z.laid.h
	if z.page == nil || h <= 0 || z.page.Height <= h {
		return layout.Bar{}, false
	}
	if rs := z.page.RootStyle(); rs != nil && rs.ScrollbarWidth == "none" {
		return layout.Bar{}, false // (none to take hold of)
	}
	if _, down := z.pinned(); down {
		return layout.Bar{}, false
	}
	th := max(24, h*h/z.page.Height)
	rng := z.page.Height - h
	return layout.Bar{H: h, ThumbY: (h - th) * z.scrollY / rng, ThumbH: th, Range: rng, Offset: z.scrollY}, true
}

// pinned says whether the reader can't scroll the page across, and down:
// its viewport hides its overflow (as behind a dialog), or it's in an
// iframe with scrolling="no". Its scripts still can.
func (z *Zero) pinned() (x, y bool) {
	if h := z.host; h != nil && h.el != nil {
		switch strings.ToLower(h.el.Attr("scrolling")) {
		case "no", "off", "noscroll":
			return true, true
		}
	}
	return z.page.ViewPinned()
}

// barAt is the scrollbar at (x, y) in the view, if there's one there:
// the page's, or a scrolled box's.
func (z *Zero) barAt(x, y float32) (layout.Bar, bool) {
	if z.page == nil {
		return layout.Bar{}, false
	}
	if b, ok := z.pageBar(); ok && x >= z.laid.w-layout.BarGrab && x <= z.laid.w && y >= 0 && y <= b.H {
		return b, true
	}
	h := z.hitThere(x, y)
	return h.bar, h.onBar
}

// barPointer gives the pointer to a scrollbar if it's on one (or holds
// one), and reports whether it took it.
func (z *Zero) barPointer(e zp.WebPointer) bool {
	if h := z.bar; h != nil {
		switch e.Action {
		case zp.WebMove:
			if h.size != nil {
				z.resizeBox(h, e.X, e.Y)
			} else if !h.paging && h.span > 0 {
				ty := max(0, min(e.Y-h.grab-h.top, h.span))
				z.barScroll(h.node, ty/h.span*h.rng, h.rng)
			}
		case zp.WebRelease:
			z.bar = nil
			z.barHover(e.X, e.Y)
		}
		return true // a held scrollbar has the pointer
	}
	switch e.Action {
	case zp.WebMove:
		if !e.Held {
			z.barHover(e.X, e.Y)
		}
	case zp.WebLeave:
		z.setBarHot(barHot{})
	case zp.WebPress:
		if e.Button != zp.ButtonLeft {
			return false
		}
		b, ok := z.barAt(e.X, e.Y)
		if !ok {
			return false
		}
		if b.Grip {
			z.holdGrip(b, e.X, e.Y)
			return true
		}
		h := &barHold{node: b.Node, top: b.Y, span: b.H - b.ThumbH, rng: b.Range}
		switch {
		case e.Y < b.ThumbY:
			h.paging = true
			z.barScroll(b.Node, b.Offset-b.H*barPage, b.Range)
		case e.Y > b.ThumbY+b.ThumbH:
			h.paging = true
			z.barScroll(b.Node, b.Offset+b.H*barPage, b.Range)
		default:
			h.grab = e.Y - b.ThumbY
		}
		z.bar = h
		z.setBarHot(barHot{on: true, node: b.Node})
		return true
	}
	return false
}

// barHover notes the scrollbar the pointer's on, if any.
func (z *Zero) barHover(x, y float32) {
	b, ok := z.barAt(x, y)
	h := barHot{on: ok, node: b.Node}
	if ok && b.Grip {
		h.grip = z.gripCursor(b)
	}
	z.setBarHot(h)
}

func (z *Zero) setBarHot(h barHot) {
	if h == z.barHot {
		return
	}
	z.barHot = h
	if z.page != nil {
		z.page.HotBar = nil
		if h.on && h.grip == 0 {
			z.page.HotBar = h.node
		}
	}
	if h.on {
		z.mu.Lock()
		z.cursor = h.cursor()
		z.mu.Unlock()
	}
	z.redraw()
}

// barScroll scrolls the page (node nil) or a scrolled box to y, kept in
// its range.
func (z *Zero) barScroll(node *dom.Node, y, rng float32) {
	y = max(0, min(y, rng))
	z.stopGlide(node)
	if node == nil {
		z.scrollTo(y)
		return
	}
	if z.page != nil {
		if b := z.page.BoxOf(node); b != nil {
			if _, my := z.page.ScrollRange(b); my < 0 {
				y -= rng // (it starts at its bottom)
			}
		}
	}
	if z.page != nil && z.page.SetScrollY(node, y) {
		z.scrolledIn(node)
		z.redraw()
	}
}

// redraw asks for a frame.
func (z *Zero) redraw() {
	z.mu.Lock()
	wake := z.wake
	z.mu.Unlock()
	if wake != nil {
		wake()
	}
}
