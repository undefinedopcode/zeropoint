package layout

import (
	"math"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Painted gives an image's pixels, nil until they've arrived.
type Painted func(url string) *zp.ImageData

// painter draws a page in a zp.Painter, scrolled down by sy.
type painter struct {
	p      *zp.Painter
	t      canvasx.Target
	sy     float32
	vw, vh float32
	images Painted
	canvas style.Color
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
	pt := &painter{p: p, t: canvasx.Of(p), sy: sy, vw: w, vh: h, images: images}
	c := pg.Canvas()
	pt.canvas = c
	p.Rect(0, 0, w, h, zp.Color(c))
	if pg.Root == nil {
		return
	}
	pt.box(pg.Root, pg)
}

func zc(c style.Color) zp.Color { return zp.Color(c) }

// visible says whether a rectangle in the document is in the view.
func (pt *painter) visible(x, y, w, h float32) bool {
	y -= pt.sy
	return y+h >= -1 && y <= pt.vh+1 && x+w >= -1 && x <= pt.vw+1
}

// box paints a block-level or atomic box and what's in it, in CSS's
// order: the backgrounds and borders of it and the blocks in it, then
// their content (lines, with atomic inlines painted whole).
func (pt *painter) box(b *Box, pg *Page) {
	pt.withClip(b, pg, true, func() { pt.backgrounds(b, pg) })
	pt.withClip(b, pg, false, func() { pt.contents(b, pg) })
}

// withClip runs f clipped to b's padding box if b clips its content (own
// tells whether f paints b's own background too, which isn't clipped).
func (pt *painter) withClip(b *Box, pg *Page, own bool, f func()) {
	s := b.Style
	if own || s.OverflowX == "visible" && s.OverflowY == "visible" || b == pg.Root || b.Replaced != nil {
		f()
		return
	}
	x, y := b.X+b.B[3], b.Y+b.B[0]-pt.sy
	w, h := b.W-b.B[1]-b.B[3], b.H-b.B[0]-b.B[2]
	pt.p.Clip(x, y, max(0, w), max(0, h), 0, f)
}

// backgrounds paints the backgrounds and borders of b and the block-level
// boxes in it.
func (pt *painter) backgrounds(b *Box, pg *Page) {
	if !b.Style.Hidden() {
		propagated := b == pg.Root || b.Node != nil && b.Node.Tag == "body" && b.Parent == pg.Root &&
			pg.Root.Style.Background.Color.A == 0
		if !propagated {
			pt.background(b.X, b.Y, b.W, b.H, b)
		}
		pt.borders(b.X, b.Y, b.W, b.H, b, true, true)
		if b.Replaced != nil {
			pt.replaced(b)
		}
	}
	kids := func() {
		pt.eachBlock(b, func(c *Box) {
			if pt.visible(c.X, c.Y, c.W, c.H) || overflows(c) {
				pt.backgrounds(c, pg)
			}
		})
	}
	s := b.Style
	if (s.OverflowX != "visible" || s.OverflowY != "visible") && b != pg.Root && b.Replaced == nil {
		pt.withClip(b, pg, false, kids)
		return
	}
	kids()
}

// contents paints the lines of b and the blocks in it.
func (pt *painter) contents(b *Box, pg *Page) {
	if b.Marker != nil {
		pt.lines(b.Marker, pg)
	}
	pt.lines(b, pg)
	pt.eachBlock(b, func(c *Box) {
		if pt.visible(c.X, c.Y, c.W, c.H) || overflows(c) {
			pt.withClip(c, pg, false, func() { pt.contents(c, pg) })
		}
	})
}

// eachBlock calls f for the block-level boxes among b's children (and
// those split out of its inline boxes).
func (pt *painter) eachBlock(b *Box, f func(*Box)) {
	for _, c := range b.Children {
		switch c.Kind {
		case Block:
			f(c)
		case Inline:
			pt.eachBlock(c, f)
		}
	}
}

// overflows says whether b's content may reach outside it (so it's
// painted even when its own box is out of view).
func overflows(b *Box) bool {
	return b.Style.OverflowY == "visible" && (len(b.Children) > 0 || len(b.Lines) > 0)
}

// lines paints a block's line boxes.
func (pt *painter) lines(b *Box, pg *Page) {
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
				pt.background(f.X, f.Y, f.W, f.H, f.Box)
				pt.borders(f.X, f.Y, f.W, f.H, f.Box, f.Start, f.End)
			}
		}
		for i := range ln.Frags {
			f := &ln.Frags[i]
			switch f.Kind {
			case FragText:
				pt.text(f)
			case FragAtomic:
				pt.box(f.Box, pg)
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
		pt.p.Box(x, y-pt.sy, w, h, zp.BoxStyle{Fill: zc(bg.Color), Radius: r})
		return
	}
	pt.p.Rect(x, y-pt.sy, w, h, zc(bg.Color))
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
	y -= pt.sy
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
		x := t.X + f.X*t.Scale
		y := t.Y + (f.Baseline-pt.sy)*t.Scale
		t.Text.DrawGlyphs(t.List, f.Glyphs, x, y, t.Scale, render.Color(c), t.Opacity)
	}
	m := f.Metrics
	for _, d := range f.Box.Deco {
		th := max(1, round(m.UnderlineThickness))
		dc := d.Color
		if d.Underline {
			y := f.Baseline + float32(math.Floor(float64(m.UnderlinePos+0.5)))
			pt.p.Rect(f.X, y-pt.sy, f.W, th, zc(dc))
		}
		if d.Overline {
			pt.p.Rect(f.X, f.Baseline-f.Ascent-pt.sy, f.W, th, zc(dc))
		}
		if d.LineThrough {
			y := f.Baseline - round(m.StrikePos) - th/2
			pt.p.Rect(f.X, y-pt.sy, f.W, max(1, round(m.StrikeThickness)), zc(dc))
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
	if r.URL != "" && pt.images != nil {
		if img := pt.images(r.URL); img != nil {
			pt.p.Image(img, x, y-pt.sy, w, h)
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
		pt.p.Box(x, y-pt.sy, w, h, zp.BoxStyle{Fill: zp.RGB(255, 255, 255), Border: zp.RGB(118, 118, 118),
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
		pt.p.Clip(x, y-pt.sy, w, h, 0, func() {
			pt.p.Text(tx, y+(h-th)/2-pt.sy, label, st)
		})
	}
}

// HitTest is the deepest node at (x, y) in the document: text, an atomic
// inline or a block.
func (pg *Page) HitTest(x, y float32) *dom.Node {
	if pg.Root == nil {
		return nil
	}
	return hit(pg.Root, x, y)
}

func hit(b *Box, x, y float32) *dom.Node {
	in := x >= b.X && x < b.X+b.W && y >= b.Y && y < b.Y+b.H
	// Children last to first: later ones are on top.
	for i := len(b.Children) - 1; i >= 0; i-- {
		c := b.Children[i]
		if n := hitChild(c, x, y); n != nil {
			return n
		}
	}
	for li := len(b.Lines) - 1; li >= 0; li-- {
		ln := b.Lines[li]
		if y < ln.Y || y >= ln.Y+max(ln.H, 1) {
			continue
		}
		for i := len(ln.Frags) - 1; i >= 0; i-- {
			f := &ln.Frags[i]
			if x < f.X || x >= f.X+f.W {
				continue
			}
			switch f.Kind {
			case FragAtomic:
				if n := hit(f.Box, x, y); n != nil {
					return n
				}
			case FragText:
				if y >= f.Y && y < f.Y+f.H || y >= ln.Y && y < ln.Y+ln.H {
					if f.Box.Node != nil {
						return f.Box.Node
					}
					return f.Box.Element()
				}
			}
		}
	}
	if in && b.Node != nil {
		return b.Node
	}
	return nil
}

func hitChild(c *Box, x, y float32) *dom.Node {
	switch c.Kind {
	case Block:
		return hit(c, x, y)
	case Inline:
		for i := len(c.Children) - 1; i >= 0; i-- {
			if n := hitChild(c.Children[i], x, y); n != nil {
				return n
			}
		}
	}
	return nil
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
