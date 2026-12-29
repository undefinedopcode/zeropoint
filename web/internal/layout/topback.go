package layout

import (
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// ::backdrop: the box under each element in the top layer, over all that's
// under that. It's in no flow, and nothing's in it: it's laid out when it's
// wanted, and again when its style or the view isn't what it was.

type topBack struct {
	box   *Box
	style *style.Style
	w, h  float32
}

// Backdrop is the box of n's ::backdrop, n being in the top layer; nil if
// it has none.
func (pg *Page) Backdrop(n *dom.Node) *Box {
	c := style.Of(n)
	if c == nil || c.Backdrop == nil || c.Backdrop.Display.Kind == style.DisplayNone || c.Style.Display.Kind == style.DisplayNone {
		return nil
	}
	of := pg.BoxOf(n)
	if of == nil || of.Parent != nil && isColumn(dk(of.Parent)) {
		return nil
	}
	s := c.Backdrop
	if t, ok := pg.backs[n]; ok && t.style == s && t.w == pg.W && t.h == pg.H {
		return t.box
	}
	b := &Box{Kind: Block, Anonymous: true, Pseudo: "backdrop", Style: s, Parent: pg.Root}
	l := &Layout{WebFont: pg.webFont, vh: pg.H, intrinsic: map[widthKey][2]float32{}, heights: map[hkey]float32{}}
	l.absolute(b, 0, 0, pg.W, pg.H)
	if pg.backs == nil {
		pg.backs = map[*dom.Node]topBack{}
	}
	pg.backs[n] = topBack{b, s, pg.W, pg.H}
	return b
}
