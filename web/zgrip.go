package web

import (
	"strconv"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Boxes the reader resizes by their corner (CSS resize): dragging it sets
// the element's own width and height, as browsers do.

// sizeHold is a box being resized.
type sizeHold struct {
	x, y float32 // where the pointer took it
	w, h float32 // its border box's size then
	left bool    // by its left corner
}

// cursor is h's: the arrow on a scrollbar.
func (h barHot) cursor() zp.Cursor {
	if h.grip != 0 {
		return h.grip
	}
	return zp.CursorDefault
}

func (z *Zero) gripCursor(b layout.Bar) zp.Cursor {
	box := z.page.BoxOf(b.Node)
	if box == nil {
		return zp.CursorDefault
	}
	switch w, h := z.page.Resizes(box); {
	case w && !h:
		return zp.CursorResizeCol
	case h && !w:
		return zp.CursorResizeRow
	case b.Left:
		return zp.CursorResizeNESW
	}
	return zp.CursorResizeNWSE
}

// holdGrip starts resizing the box whose corner b is.
func (z *Zero) holdGrip(b layout.Bar, x, y float32) {
	box := z.page.BoxOf(b.Node)
	if box == nil {
		return
	}
	z.bar = &barHold{node: b.Node, size: &sizeHold{x: x, y: y, w: box.W, h: box.H, left: b.Left}}
	z.setBarHot(barHot{on: true, node: b.Node, grip: z.gripCursor(b)})
}

// resizeBox makes the box held as big as the pointer at x, y has it.
func (z *Zero) resizeBox(h *barHold, x, y float32) {
	n, s := h.node, h.size
	if z.page == nil || !n.Connected() {
		return
	}
	box := z.page.BoxOf(n)
	if box == nil {
		return
	}
	dx, dy := x-s.x, y-s.y
	if s.left {
		dx = -dx
	}
	wide, tall := z.page.Resizes(box)
	w, ht := box.Resized(s.w+dx, s.h+dy)
	k := float32(1)
	if c := style.Of(n); c != nil {
		k = c.EffectiveZoom()
	}
	old := n.InlineStyle()
	blk := style.ParseBlock(old, nil)
	px := func(v float32) string { return strconv.FormatFloat(float64(v/k), 'f', -1, 32) + "px" }
	if wide {
		blk.Set("width", px(w), blk.Priority("width") == "important", nil)
	}
	if tall {
		blk.Set("height", px(ht), blk.Priority("height") == "important", nil)
	}
	if t := blk.Text(); t != old {
		setInline(z, n, t)
	}
}

// setInline gives n the style attribute t, as the browser's own doing.
func setInline(z *Zero, n *dom.Node, t string) {
	if e := z.scriptsOn(); e != nil {
		e.cssom = true // (whatever the page's policy says of inline styles)
		defer func() { e.cssom = false }()
	}
	n.SetAttr("style", t)
	z.wakeForWork()
	z.restyled()
}
