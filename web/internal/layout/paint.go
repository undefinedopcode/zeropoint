package layout

import (
	"math"
	"sort"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Painted gives an image's pixels, nil until they've arrived.
type Painted func(url string) *zp.ImageData

// painter walks a page in CSS's painting order (Appendix E): each
// stacking context's background, its negative z-index children, the
// backgrounds of its blocks, its floats, its lines, then its positioned
// descendants and positive z-index children. It draws in a zp.Painter, or
// (hit set) finds what's topmost at a point.
type painter struct {
	p      *zp.Painter
	t      canvasx.Target
	pg     *Page
	sy     float32 // the page's scroll
	dx, dy float32 // from the document to the view, here
	vw, vh float32
	images Painted
	canvas style.Color

	hit    *hitState
	hclips []vrect // hit testing: the clips in force, in the view
}

type vrect struct{ x, y, w, h float32 }

func (r vrect) has(x, y float32) bool { return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h }

func (r vrect) and(o vrect) vrect {
	x0, y0 := max(r.x, o.x), max(r.y, o.y)
	x1, y1 := min(r.x+r.w, o.x+o.w), min(r.y+r.h, o.y+o.h)
	return vrect{x0, y0, max(0, x1-x0), max(0, y1-y0)}
}

// hitState is a hit test's point and what's topmost there so far.
type hitState struct {
	x, y float32
	node *dom.Node
	box  *Box
}

// Canvas is the colour behind everything: the root's background, or the
// body's when the root has none (white if neither has one, or dark when
// the page asks for a dark scheme).
func (pg *Page) Canvas() style.Color {
	r := pg.Root
	if r == nil {
		return style.Color{R: 1, G: 1, B: 1, A: 1}
	}
	if r.Style.Background.Color.A > 0 {
		return r.Style.Background.Color
	}
	if b := pg.body(); b != nil && b.Style.Background.Color.A > 0 {
		return b.Style.Background.Color
	}
	if r.Style.ColorScheme == "dark" {
		return style.Color{R: 0x12 / 255.0, G: 0x12 / 255.0, B: 0x12 / 255.0, A: 1}
	}
	return style.Color{R: 1, G: 1, B: 1, A: 1}
}

func (pg *Page) body() *Box {
	for _, c := range pg.Root.Children {
		if c.Node != nil && c.Node.Tag == "body" {
			return c
		}
	}
	return nil
}

// Paint draws the page with the document's y = sy at the top of p.
func (pg *Page) Paint(p *zp.Painter, sy float32, images Painted) {
	w, h := p.Size()
	pt := &painter{p: p, t: canvasx.Of(p), pg: pg, sy: sy, dy: -sy, vw: w, vh: h, images: images}
	c := pg.Canvas()
	pt.canvas = c
	p.Rect(0, 0, w, h, zp.Color(c))
	if pg.Root == nil {
		return
	}
	pt.stacking(pg.Root)
}

// HitTest is the topmost node at (x, y) in the document, unscrolled:
// text, an atomic inline or a block.
func (pg *Page) HitTest(x, y float32) *dom.Node {
	n, _ := pg.Hit(x, y, 0)
	return n
}

// Hit is the topmost node, and its box, at (x, y) in the view with the
// page scrolled down by sy (scrolled boxes, fixed and sticky ones where
// they're shown).
func (pg *Page) Hit(x, y, sy float32) (*dom.Node, *Box) {
	if pg.Root == nil {
		return nil, nil
	}
	pt := &painter{pg: pg, sy: sy, dy: -sy, vw: pg.W, vh: pg.H, hit: &hitState{x: x, y: y}}
	pt.stacking(pg.Root)
	return pt.hit.node, pt.hit.box
}

func zc(c style.Color) zp.Color { return zp.Color(c) }

// visible says whether a rectangle in the document is in the view.
func (pt *painter) visible(x, y, w, h float32) bool {
	x, y = x+pt.dx, y+pt.dy
	if pt.hit != nil {
		return pt.hit.x >= x-1 && pt.hit.x <= x+w+1 && pt.hit.y >= y-1 && pt.hit.y <= y+h+1
	}
	return y+h >= -1 && y <= pt.vh+1 && x+w >= -1 && x <= pt.vw+1
}

// record notes a rectangle (in the document) a hit test may land on.
func (pt *painter) record(x, y, w, h float32, n *dom.Node, b *Box) {
	if pt.hit == nil || n == nil {
		return
	}
	hx, hy := pt.hit.x-pt.dx, pt.hit.y-pt.dy
	if !(vrect{x, y, w, h}).has(hx, hy) {
		return
	}
	if len(pt.hclips) > 0 && !pt.hclips[len(pt.hclips)-1].has(pt.hit.x, pt.hit.y) {
		return
	}
	pt.hit.node, pt.hit.box = n, b
}

// pushClip clips what follows to a rectangle in the document.
func (pt *painter) pushClip(x, y, w, h float32) {
	r := vrect{x + pt.dx, y + pt.dy, max(0, w), max(0, h)}
	if pt.hit != nil {
		if n := len(pt.hclips); n > 0 {
			r = r.and(pt.hclips[n-1])
		}
		pt.hclips = append(pt.hclips, r)
		return
	}
	t := pt.t
	pt.t.List.PushClip(render.Clip{Rect: render.Rect{X: t.X + r.x*t.Scale, Y: t.Y + r.y*t.Scale, W: r.w * t.Scale, H: r.h * t.Scale}})
}

func (pt *painter) popClip() {
	if pt.hit != nil {
		pt.hclips = pt.hclips[:len(pt.hclips)-1]
		return
	}
	pt.t.List.PopClip()
}

// ------------------------------------------------------ stacking order --

// layer says whether a box is painted on its own, out of the order of
// its blocks and lines: a positioned box, or one that makes a stacking
// context.
func layer(b *Box) bool {
	return (b.Kind == Block || b.Kind == Atomic) && b.Style.Positioned() || makesContext(b)
}

// makesContext says whether a box starts a stacking context.
func makesContext(b *Box) bool {
	if b.Kind == Inline || b.Kind == Text || b.Style == nil {
		return false
	}
	s := b.Style
	return s.Positioned() && !s.ZAuto || s.Opacity < 1 || s.Position == "fixed" || s.Position == "sticky"
}

func zOf(b *Box) int {
	if b.Style.Positioned() && !b.Style.ZAuto {
		return b.Style.ZIndex
	}
	return 0
}

// clips says whether a box clips what's in it to its padding box.
func (pt *painter) clips(b *Box) bool {
	s := b.Style
	if b.Kind == Inline || b.Replaced != nil || s.OverflowX == "visible" && s.OverflowY == "visible" {
		return false
	}
	if b == pt.pg.Root {
		return false // the viewport's
	}
	if b.Node != nil && b.Node.Tag == "body" && b.Parent == pt.pg.Root {
		r := pt.pg.Root.Style
		return r.OverflowX != "visible" || r.OverflowY != "visible" // else body's is the viewport's
	}
	return true
}

// stacking paints a stacking context.
func (pt *painter) stacking(b *Box) {
	var neg, mid, pos []*Box
	pt.collect(b, &neg, &mid, &pos)
	sort.SliceStable(neg, func(i, j int) bool { return zOf(neg[i]) < zOf(neg[j]) })
	sort.SliceStable(pos, func(i, j int) bool { return zOf(pos[i]) < zOf(pos[j]) })
	pt.frame(b, func() {
		pt.own(b)
	})
	for _, c := range neg {
		pt.stacking(c)
	}
	pt.frame(b, func() {
		pt.inside(b, func() { pt.flow(b) })
		pt.scrollbar(b)
	})
	for _, c := range mid {
		if makesContext(c) {
			pt.stacking(c)
			continue
		}
		// Positioned with z-index auto: painted whole, as if it were a
		// stacking context, but what's positioned in it is this one's.
		pt.frame(c, func() { pt.atomic(c) })
	}
	for _, c := range pos {
		pt.stacking(c)
	}
}

// collect sorts the layers in a stacking context by z-index: those below
// its content, those at 0 (in the document's order), those above.
func (pt *painter) collect(b *Box, neg, mid, pos *[]*Box) {
	visit := func(c *Box) {
		if !layer(c) {
			pt.collect(c, neg, mid, pos)
			return
		}
		if !makesContext(c) {
			*mid = append(*mid, c)
			pt.collect(c, neg, mid, pos)
			return
		}
		switch z := zOf(c); {
		case z < 0:
			*neg = append(*neg, c)
		case z == 0:
			*mid = append(*mid, c)
		default:
			*pos = append(*pos, c)
		}
	}
	eachBlock(b, visit)
	for _, ln := range b.Lines {
		for i := range ln.Frags {
			if f := &ln.Frags[i]; f.Kind == FragAtomic {
				visit(f.Box)
			}
		}
	}
}

// frame runs f with the clips, scrolling and sticking of the boxes a
// layer is in: its ancestors, or for a positioned box those its
// containing block is in (a fixed box: none, and not the page's
// scrolling either).
func (pt *painter) frame(b *Box, f func()) {
	var chain []*Box
	fixed := false
	for cur := b; ; {
		if cur.Style.Position == "fixed" && cur.Kind != Inline {
			fixed = true
			break
		}
		var a *Box
		if isAbs(cur) {
			a = containingBlock(cur)
		} else {
			a = cur.Parent
		}
		if a == nil {
			break
		}
		chain = append(chain, a)
		cur = a
	}
	dx, dy := pt.dx, pt.dy
	pt.dx, pt.dy = 0, -pt.sy
	if fixed {
		pt.dy = 0
	}
	n := 0
	for i := len(chain) - 1; i >= 0; i-- {
		a := chain[i]
		if a.Kind == Inline {
			continue
		}
		sx, sy := pt.sticky(a)
		pt.dx, pt.dy = pt.dx+sx, pt.dy+sy
		if pt.clips(a) {
			x, y, w, h := paddingBox(a)
			pt.pushClip(x, y, w, h)
			n++
			ox, oy := pt.pg.scrollOf(a)
			pt.dx, pt.dy = pt.dx-ox, pt.dy-oy
		}
	}
	sx, sy := pt.sticky(b)
	pt.dx, pt.dy = pt.dx+sx, pt.dy+sy
	f()
	for range n {
		pt.popClip()
	}
	pt.dx, pt.dy = dx, dy
}

// inside runs f clipped to b's padding box, and scrolled, if b clips.
func (pt *painter) inside(b *Box, f func()) {
	if !pt.clips(b) {
		f()
		return
	}
	x, y, w, h := paddingBox(b)
	pt.pushClip(x, y, w, h)
	dx, dy := pt.dx, pt.dy
	ox, oy := pt.pg.scrollOf(b)
	pt.dx, pt.dy = dx-ox, dy-oy
	f()
	pt.dx, pt.dy = dx, dy
	pt.popClip()
}

// atomic paints a box whole: its background, then what's in it (a float,
// an inline-block, a positioned box with z-index auto).
func (pt *painter) atomic(b *Box) {
	pt.own(b)
	pt.inside(b, func() { pt.flow(b) })
	pt.scrollbar(b)
}

// flow paints what's in b in its order: block backgrounds, floats, then
// lines (each part skipping layers, which are painted on their own).
func (pt *painter) flow(b *Box) {
	pt.blockBackgrounds(b)
	pt.floats(b)
	pt.content(b)
}

func (pt *painter) blockBackgrounds(b *Box) {
	eachBlock(b, func(c *Box) {
		if layer(c) || isFloat(c) || !pt.near(c) {
			return
		}
		pt.own(c)
		pt.inside(c, func() { pt.blockBackgrounds(c) })
	})
}

func (pt *painter) floats(b *Box) {
	eachBlock(b, func(c *Box) {
		switch {
		case layer(c):
		case isFloat(c):
			if pt.near(c) {
				pt.atomic(c)
			}
		case pt.near(c):
			pt.inside(c, func() { pt.floats(c) })
		}
	})
}

func (pt *painter) content(b *Box) {
	if b.Marker != nil {
		pt.lines(b.Marker)
	}
	pt.lines(b)
	eachBlock(b, func(c *Box) {
		if layer(c) || isFloat(c) || !pt.near(c) {
			return
		}
		pt.inside(c, func() { pt.content(c) })
		pt.scrollbar(c)
	})
}

// near says whether a box, or what overflows it, may be in view.
func (pt *painter) near(c *Box) bool {
	return pt.visible(c.X, c.Y, c.W, c.H) || overflows(c)
}

// own paints a box's own background, borders and replaced content.
func (pt *painter) own(b *Box) {
	if b.Style.Hidden() {
		return
	}
	if b.Node != nil && !b.Anonymous {
		pt.record(b.X, b.Y, b.W, b.H, b.Node, b)
	}
	if pt.hit != nil {
		return
	}
	propagated := b == pt.pg.Root || b.Node != nil && b.Node.Tag == "body" && b.Parent == pt.pg.Root &&
		pt.pg.Root.Style.Background.Color.A == 0
	x, y, w, h := b.X, b.Y, b.W, b.H
	if b.tg != nil {
		// A table's captions are outside its background and borders.
		y, h = y+b.tg.top, b.tg.h
	}
	if !propagated {
		pt.background(x, y, w, h, b)
	}
	switch k := dk(b); {
	case b.coll != nil:
		pt.collapsed(b)
	case b.tg != nil && b.Style.BorderCollapse:
		// drawn by its cells
	case isRowGroup(k) || k == style.DisplayTableRow || isColumn(k):
		// borders of these are drawn only collapsed, by the cells
	default:
		pt.borders(x, y, w, h, b, true, true)
	}
	if b.Replaced != nil {
		pt.replaced(b)
	}
}

// scrollbar shows where a scrolled box's view is in what's in it.
func (pt *painter) scrollbar(b *Box) {
	if pt.hit != nil || !pt.clips(b) || b.Style.Hidden() {
		return
	}
	s := b.Style
	if s.OverflowY != "auto" && s.OverflowY != "scroll" {
		return
	}
	_, my := pt.pg.ScrollRange(b)
	if my <= 0 {
		return
	}
	x, y, w, h := paddingBox(b)
	_, oy := pt.pg.scrollOf(b)
	th := max(16, h*h/(h+my))
	ty := (h - th) * oy / my
	pt.p.Box(x+w-6+pt.dx, y+ty+2+pt.dy, 4, th-4, zp.BoxStyle{Fill: zp.RGBA(0, 0, 0, 0.35), Radius: [4]float32{2, 2, 2, 2}})
}

// sticky is how far a stuck box is moved now: kept inside its
// scroller's view by its insets, as far as its containing block lets it.
func (pt *painter) sticky(b *Box) (dx, dy float32) {
	if b.Kind == Inline || b.Style.Position != "sticky" {
		return 0, 0
	}
	var top, bottom float32
	sc := b.Parent
	for sc != nil && !pt.clips(sc) {
		sc = sc.Parent
	}
	if sc == nil {
		top, bottom = pt.sy, pt.sy+pt.vh
	} else {
		_, y, _, h := paddingBox(sc)
		_, oy := pt.pg.scrollOf(sc)
		top, bottom = y+oy, y+oy+h
	}
	cb := b.Parent
	for cb != nil && cb.Kind == Inline {
		cb = cb.Parent
	}
	if cb == nil {
		return 0, 0
	}
	_, cy, _, ch := cb.ContentBox()
	in := b.Style.Inset
	if !in[0].IsAuto() {
		if want := top + in[0].Resolve(bottom-top) - b.Y; want > 0 {
			dy = min(want, max(0, cy+ch-b.Y-b.H-b.M[2]))
		}
	}
	if dy == 0 && !in[2].IsAuto() {
		if want := bottom - in[2].Resolve(bottom-top) - b.Y - b.H; want < 0 {
			dy = max(want, min(0, cy-b.Y+b.M[0]))
		}
	}
	return 0, dy
}

// eachBlock calls f for the block-level boxes among b's children (and
// those split out of its inline boxes).
func eachBlock(b *Box, f func(*Box)) {
	for _, c := range b.Children {
		switch c.Kind {
		case Block:
			f(c)
		case Inline:
			eachBlock(c, f)
		}
	}
}

// overflows says whether b's content may reach outside it (so it's
// painted even when its own box is out of view).
func overflows(b *Box) bool {
	return b.Style.OverflowY == "visible" && (len(b.Children) > 0 || len(b.Lines) > 0)
}

// lines paints a block's line boxes.
func (pt *painter) lines(b *Box) {
	for _, ln := range b.Lines {
		if ln.Empty || !pt.visible(ln.X-1e4, ln.Y-ln.H, 2e4, ln.H*3) {
			// Fragments can stick out of short lines; give them room.
			if !ln.Empty && !pt.visible(-1e4, ln.Y-200, 2e4, ln.H+400) {
				continue
			}
		}
		for i := range ln.Frags {
			f := &ln.Frags[i]
			if f.Kind == FragBox && !f.Box.Style.Hidden() {
				if f.Box.Node != nil && !f.Box.Anonymous && f.Box.Pseudo == "" {
					pt.record(f.X, f.Y, f.W, f.H, f.Box.Node, f.Box)
				}
				if pt.hit == nil {
					pt.background(f.X, f.Y, f.W, f.H, f.Box)
					pt.borders(f.X, f.Y, f.W, f.H, f.Box, f.Start, f.End)
				}
			}
		}
		for i := range ln.Frags {
			f := &ln.Frags[i]
			switch f.Kind {
			case FragText:
				if pt.hit != nil {
					if !f.Box.Style.Hidden() {
						n := f.Box.Node
						if n == nil {
							n = f.Box.Element()
						}
						y0, y1 := min(f.Y, ln.Y), max(f.Y+f.H, ln.Y+ln.H)
						pt.record(f.X, y0, f.W, y1-y0, n, f.Box)
					}
					continue
				}
				pt.text(f)
			case FragAtomic:
				if !layer(f.Box) {
					pt.atomic(f.Box)
				}
			}
		}
	}
}

// background paints a box's background colour (and, later, images).
func (pt *painter) background(x, y, w, h float32, b *Box) {
	bg := b.Style.Background
	if bg.Color.A == 0 || w <= 0 || h <= 0 {
		return
	}
	switch bg.Clip {
	case "padding-box":
		x, y, w, h = x+b.B[3], y+b.B[0], w-b.B[1]-b.B[3], h-b.B[0]-b.B[2]
	case "content-box":
		x, y, w, h = x+b.B[3]+b.P[3], y+b.B[0]+b.P[0], w-b.B[1]-b.B[3]-b.P[1]-b.P[3], h-b.B[0]-b.B[2]-b.P[0]-b.P[2]
	}
	r := radii(b, w, h)
	if r != [4]float32{} {
		pt.p.Box(x+pt.dx, y+pt.dy, w, h, zp.BoxStyle{Fill: zc(bg.Color), Radius: r})
		return
	}
	pt.p.Rect(x+pt.dx, y+pt.dy, w, h, zc(bg.Color))
}

func radii(b *Box, w, h float32) [4]float32 {
	var r [4]float32
	for i := range 4 {
		r[i] = min(b.Style.Radius[i][0].Resolve(w), b.Style.Radius[i][1].Resolve(h))
	}
	return r
}

// borders paints a box's borders (start and end: whether its left and
// right edges are here, for inline boxes split across lines).
func (pt *painter) borders(x, y, w, h float32, b *Box, start, end bool) {
	s := b.Style
	var side [4]style.BorderSide
	for i := range 4 {
		if s.Border[i].Visible() {
			side[i] = s.Border[i]
		}
	}
	if b.Kind == Inline {
		if !start {
			side[3] = style.BorderSide{}
		}
		if !end {
			side[1] = style.BorderSide{}
		}
	}
	if side == [4]style.BorderSide{} {
		return
	}
	x, y = x+pt.dx, y+pt.dy
	if side[0] == side[1] && side[1] == side[2] && side[2] == side[3] && plain(side[0].Style) {
		pt.p.Box(x, y, w, h, zp.BoxStyle{Border: zc(side[0].Color), BorderWidth: side[0].Width, Radius: radii(b, w, h)})
		return
	}
	col := func(i int) zp.Color {
		c := side[i].Color
		switch side[i].Style {
		case "inset", "groove":
			if i == 0 || i == 3 {
				c = darken(c)
			}
		case "outset", "ridge":
			if i == 1 || i == 2 {
				c = darken(c)
			}
		}
		return zc(c)
	}
	if t := side[0].Width; t > 0 && side[0].Style != "" {
		pt.p.Rect(x, y, w, t, col(0))
	}
	if t := side[2].Width; t > 0 && side[2].Style != "" {
		pt.p.Rect(x, y+h-t, w, t, col(2))
	}
	if t := side[3].Width; t > 0 && side[3].Style != "" {
		pt.p.Rect(x, y+side[0].Width, t, h-side[0].Width-side[2].Width, col(3))
	}
	if t := side[1].Width; t > 0 && side[1].Style != "" {
		pt.p.Rect(x+w-t, y+side[0].Width, t, h-side[0].Width-side[2].Width, col(1))
	}
}

// collapsed paints a cell's collapsed borders, each centred on the grid
// line it's on (so half of it is the neighbour's side).
func (pt *painter) collapsed(b *Box) {
	e := b.coll
	x, y, w, h := b.X+pt.dx, b.Y+pt.dy, b.W, b.H
	t, r, bt, l := e[0].Width, e[1].Width, e[2].Width, e[3].Width
	// Its content box is inside the lines' inner halves.
	x0, x1 := x+b.B[3]-l, x+w-b.B[1]+r
	y0, y1 := y+b.B[0]-t, y+h-b.B[2]+bt
	col := func(i int) zp.Color { return zc(e[i].Color) }
	if t > 0 {
		pt.p.Rect(x0, y0, x1-x0, t, col(0))
	}
	if bt > 0 {
		pt.p.Rect(x0, y1-bt, x1-x0, bt, col(2))
	}
	if l > 0 {
		pt.p.Rect(x0, y0+t, l, y1-y0-t-bt, col(3))
	}
	if r > 0 {
		pt.p.Rect(x1-r, y0+t, r, y1-y0-t-bt, col(1))
	}
}

func plain(st string) bool {
	switch st {
	case "solid", "dashed", "dotted", "double":
		return true
	}
	return false
}

func darken(c style.Color) style.Color {
	return style.Color{R: c.R * 0.5, G: c.G * 0.5, B: c.B * 0.5, A: c.A}
}

// text paints a text fragment and its decorations.
func (pt *painter) text(f *Frag) {
	s := f.Box.Style
	if s.Hidden() || !pt.visible(f.X, f.Y, f.W, f.H) {
		return
	}
	c := s.Color
	if s.FillColor != nil {
		c = *s.FillColor
	}
	t := pt.t
	if len(f.Glyphs) > 0 && c.A > 0 {
		x := t.X + (f.X+pt.dx)*t.Scale
		y := t.Y + (f.Baseline+pt.dy)*t.Scale
		t.Text.DrawGlyphs(t.List, f.Glyphs, x, y, t.Scale, render.Color(c), t.Opacity)
	}
	m := f.Metrics
	for _, d := range f.Box.Deco {
		th := max(1, round(m.UnderlineThickness))
		dc := d.Color
		if d.Underline {
			y := f.Baseline + float32(math.Floor(float64(m.UnderlinePos+0.5)))
			pt.p.Rect(f.X+pt.dx, y+pt.dy, f.W, th, zc(dc))
		}
		if d.Overline {
			pt.p.Rect(f.X+pt.dx, f.Baseline-f.Ascent+pt.dy, f.W, th, zc(dc))
		}
		if d.LineThrough {
			y := f.Baseline - round(m.StrikePos) - th/2
			pt.p.Rect(f.X+pt.dx, y+pt.dy, f.W, max(1, round(m.StrikeThickness)), zc(dc))
		}
	}
}

// replaced paints an image or a control.
func (pt *painter) replaced(b *Box) {
	x, y, w, h := b.ContentBox()
	if !pt.visible(x, y, w, h) || w <= 0 || h <= 0 {
		return
	}
	r := b.Replaced
	x, y = x+pt.dx, y+pt.dy
	if r.URL != "" && pt.images != nil {
		if img := pt.images(r.URL); img != nil {
			pt.p.Image(img, x, y, w, h)
		}
		return
	}
	s := b.Style
	switch r.Control {
	case "checkbox", "radio":
		rad := float32(2)
		if r.Control == "radio" {
			rad = w / 2
		}
		pt.p.Box(x, y, w, h, zp.BoxStyle{Fill: zp.RGB(255, 255, 255), Border: zp.RGB(118, 118, 118),
			BorderWidth: 1, Radius: [4]float32{rad, rad, rad, rad}})
	case "input", "textarea", "button", "select":
		label := r.Label
		if r.Control == "select" {
			label, _, _ = cut(label, "\x00")
		}
		if label == "" {
			return
		}
		c := s.Color
		if r.Placeholder {
			c.A *= 0.55
		}
		fam := "sans-serif"
		if len(s.Font.Families) > 0 {
			fam = fontStyle(s.Font).Family
		}
		st := zp.TextStyle{Color: zc(c), Font: fam, Size: s.Font.Size, Bold: s.Font.Weight >= 600}
		tw, th := pt.p.MeasureText(label, st)
		tx := x
		if r.Control == "button" {
			tx = x + (w-tw)/2
		}
		pt.p.Clip(x, y, w, h, 0, func() {
			pt.p.Text(tx, y+(h-th)/2, label, st)
		})
	}
}

// Top is the top of an element's first box in the document.
func (pg *Page) Top(n *dom.Node) (float32, bool) {
	var y float32
	found := false
	var walk func(b *Box) bool
	walk = func(b *Box) bool {
		if b.Node == n && b.Pseudo == "" {
			if b.Kind == Block || b.Kind == Atomic {
				y, found = b.Y, true
				return true
			}
		}
		for _, ln := range b.Lines {
			for i := range ln.Frags {
				f := &ln.Frags[i]
				if f.Box.Node == n && f.Box.Pseudo == "" {
					y, found = f.Y, true
					return true
				}
				if f.Kind == FragAtomic && walk(f.Box) {
					return true
				}
			}
		}
		for _, c := range b.Children {
			if c.Kind == Block && walk(c) {
				return true
			}
			if c.Kind == Inline && walkInline(c, walk) {
				return true
			}
		}
		return false
	}
	if pg.Root != nil {
		walk(pg.Root)
	}
	if !found {
		// An empty element: the box of what follows it.
		return 0, false
	}
	return y, true
}

func walkInline(b *Box, f func(*Box) bool) bool {
	for _, c := range b.Children {
		if c.Kind == Block && f(c) || c.Kind == Inline && walkInline(c, f) {
			return true
		}
	}
	return false
}

// Rects are each element's border box in the document, as
// getBoundingClientRect gives them: an inline element's is the union of
// its fragments. Elements without boxes are left out.
func (pg *Page) Rects() map[*dom.Node][4]float32 {
	out := map[*dom.Node][4]float32{}
	add := func(n *dom.Node, x, y, w, h float32) {
		if n == nil {
			return
		}
		r, ok := out[n]
		if !ok {
			out[n] = [4]float32{x, y, w, h}
			return
		}
		x0, y0 := min(r[0], x), min(r[1], y)
		x1, y1 := max(r[0]+r[2], x+w), max(r[1]+r[3], y+h)
		out[n] = [4]float32{x0, y0, x1 - x0, y1 - y0}
	}
	var walk func(b *Box)
	walk = func(b *Box) {
		if (b.Kind == Block || b.Kind == Atomic) && b.Pseudo == "" && b.Node != nil && !b.Anonymous {
			add(b.Node, b.X, b.Y, b.W, b.H)
		}
		for _, n := range b.inInline {
			add(n, b.X-b.M[3], b.Y, b.W+b.M[1]+b.M[3], b.H)
		}
		for _, ln := range b.Lines {
			for i := range ln.Frags {
				f := &ln.Frags[i]
				switch f.Kind {
				case FragBox:
					if f.Box.Pseudo == "" && f.Box.Node != nil && !f.Box.Anonymous {
						add(f.Box.Node, f.X, f.Y, f.W, f.H)
					}
				case FragAtomic:
					walk(f.Box)
				}
			}
		}
		var kids func(p *Box)
		kids = func(p *Box) {
			for _, c := range p.Children {
				switch c.Kind {
				case Block:
					walk(c)
				case Inline:
					kids(c)
				}
			}
		}
		kids(b)
	}
	if pg.Root != nil {
		walk(pg.Root)
	}
	return out
}
