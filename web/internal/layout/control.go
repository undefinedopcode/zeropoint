package layout

import "github.com/undefinedopcode/zeropoint/web/internal/dom"

// ControlMode is how much of an element's box an engine's own control
// stands in for.
type ControlMode uint8

const (
	// ControlContent: the page paints the box (its background and
	// border), the control its content.
	ControlContent ControlMode = iota + 1
	// ControlBox: the control is the whole box.
	ControlBox
)

// Placed is where a control's element was painted: its border box and
// its content box, in the page (the view's coordinates plus the page's
// scroll), and Clip, the part of the view it was clipped to (in the page
// too).
type Placed struct {
	X, Y, W, H     float32
	CX, CY, CW, CH float32
	Clip           [4]float32
}

// place notes where a control's box is painted.
func (pt *painter) place(b *Box) {
	if pt.pg.Placed == nil {
		pt.pg.Placed = map[*dom.Node]Placed{}
	}
	cx, cy, cw, ch := b.ContentBox()
	dx, dy := pt.dx, pt.dy+pt.sy
	p := Placed{X: b.X + dx, Y: b.Y + dy, W: b.W, H: b.H, CX: cx + dx, CY: cy + dy, CW: cw, CH: ch,
		Clip: [4]float32{0, pt.sy, pt.vw, pt.vh}}
	if n := len(pt.hclips); n > 0 {
		c := pt.hclips[n-1]
		p.Clip = [4]float32{c.x, c.y + pt.sy, c.w, c.h}
	}
	pt.pg.Placed[b.Node] = p
}

// slot keeps b's control its place in the picture.
func (pt *painter) slot(b *Box, x, y, w, h float32) {
	if f := pt.pg.ControlKey; f != nil {
		if key := f(b.Node); key != "" {
			pt.t.List.AddSlot(key, pt.dev(x, y, w, h))
		}
	}
}

// ListRows is how many rows a <select> shows: 1 for a drop-down, more
// for a list box (size, or 4 for a multiple one without).
func ListRows(n *dom.Node) int {
	if n == nil {
		return 1
	}
	rows := attrInt(n, "size", 0)
	if rows == 0 && n.HasAttr("multiple") {
		rows = 4
	}
	return max(rows, 1)
}

// Unseen says whether the page has made n's box invisible though it's
// there to click: it, or a box it's in, has opacity 0, or is clipped to
// nothing (clip: rect(0 0 0 0), clip-path: inset(50%)). A checkbox so
// hidden under a label the page draws as a switch is the page's: the
// engine's own control mustn't show in its place.
func (pg *Page) Unseen(n *dom.Node) bool {
	for b := pg.BoxOf(n); b != nil; b = b.Parent {
		s := b.Style
		if s == nil {
			continue
		}
		if s.Opacity <= 0 {
			return true
		}
		if c := s.ClipInset; c != nil {
			w := b.W - c.Inset[1].Resolve(b.W) - c.Inset[3].Resolve(b.W)
			h := b.H - c.Inset[0].Resolve(b.H) - c.Inset[2].Resolve(b.H)
			if w <= 0 || h <= 0 {
				return true
			}
		}
	}
	return false
}
