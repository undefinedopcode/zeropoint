package layout

import (
	"slices"

	"golang.org/x/net/html/atom"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// An image that couldn't be had isn't a replaced element: it's a box with
// an icon floated in it and its alt text, as Chrome has it, which wraps as
// any text does.

// brokenIcon is the icon's Replaced.Symbol.
const brokenIcon = "broken image"

// altOf is what image n (an <img>, or an <input>) says in place of its
// picture, and whether it says anything of it: alt="" is that it says
// nothing.
func altOf(n *dom.Node) (alt string, says bool) {
	names := []string{"alt", "title"}
	if n.Is(atom.Input) {
		names = append(names, "value")
	}
	for _, a := range names {
		if n.HasAttr(a) {
			return n.Attr(a), true
		}
	}
	if n.Is(atom.Input) {
		return "Submit", true
	}
	return "", false
}

// failed says whether the image at url couldn't be loaded, noting it for
// the element being made, which is made again when that changes.
func (b *builder) failed(url string) bool {
	im := shownImage{url: url, had: true, ok: b.failedNow(url)}
	if !slices.Contains(b.pictures, im) {
		b.pictures = append(b.pictures, im)
	}
	return im.ok
}

func (b *builder) failedNow(url string) bool {
	switch {
	case b.l == nil:
	case b.l.Broken != nil:
		return b.l.Broken(url)
	case b.l.Images != nil:
		w, _, ok := b.l.Images(url)
		return !ok && w < 0
	}
	return false
}

// broken is image n's box if it has no picture to show, styled s: rep is
// what it'd show. Nil if it has one, or may yet.
func (b *builder) broken(n *dom.Node, s *style.Style, rep *Replaced, deco []Deco) *Box {
	if rep.Held || rep.Grad != nil || n.Doc() == nil {
		return nil
	}
	if rep.URL != "" && !b.failed(rep.URL) {
		return nil
	}
	alt, says := altOf(n)
	quirks, inline := n.Doc().Quirks, s.Display.Kind == style.DisplayInline
	w, h := s.Width, s.Height
	if quirks && rep.URL != "" { // (one of its sizes does for both)
		if w.IsAuto() {
			w = h
		} else if h.IsAuto() {
			h = w
		}
	}
	sized := !w.IsAuto() && !h.IsAuto()
	ratio := attrRatio(n)
	if sized || w.IsAuto() == h.IsAuto() {
		ratio = 0
	} else if ratio > 0 {
		sized = true // (its other size is by its attributes' shape)
	}
	framed := sized && (quirks || alt == "")
	if rep.URL == "" && alt == "" {
		return nil
	}
	if undecorated(n, s) || s.OutOfFlow() || s.Float != "none" {
		deco = nil
	}
	c := *s
	box := &Box{Node: n, Style: &c, Kind: Block}
	switch {
	case inline && n.Is(atom.Input):
		box.Kind = Inline
	case s.Display.InlineLevel():
		box.Kind = Atomic
	}
	if inline && box.Kind == Atomic {
		c.Display = style.Display{Kind: style.DisplayInlineBlock}
		if !framed {
			w, h = style.Length{Kind: style.Auto}, style.Length{Kind: style.Auto}
		}
	}
	if c.Display.Kind == style.DisplayBlock {
		c.Display.Kind = style.DisplayFlowRoot
	}
	if c.Width, c.Height = w, h; ratio > 0 && framed && c.AspectRatio == 0 {
		c.AspectRatio, c.AspectAuto = ratio, false
	}
	// (not clip, as the browser's style sheet has images)
	if c.OverflowX, c.OverflowY = "visible", "visible"; framed {
		c.OverflowX, c.OverflowY = "hidden", "hidden"
	}
	in := box
	if framed {
		f := style.Anonymous(&c, style.DisplayBlock)
		f.Width, f.Height, f.BoxSizing = style.Pct(100), style.Pct(100), "border-box"
		f.OverflowX, f.OverflowY = "hidden", "hidden"
		for i := range f.Border {
			f.Border[i] = style.BorderSide{Style: "solid", Width: 1, Color: style.Color{R: 192. / 255, G: 192. / 255, B: 192. / 255, A: 1}, Own: true}
			f.Padding[i] = style.Px(1)
		}
		in = &Box{Kind: Block, Style: f, Anonymous: true, Parent: box}
		box.Children = []*Box{in}
	}
	var kids []*Box
	if framed || alt != "" || !says {
		is := style.Anonymous(&c, style.DisplayBlock)
		if is.Float = "left"; c.Direction == "rtl" {
			is.Float = "right"
		}
		is.Width, is.Height = style.Px(altIcon), style.Px(altIcon)
		kids = append(kids, &Box{Kind: Block, Style: is, Anonymous: true, Replaced: &Replaced{Symbol: brokenIcon, DefaultW: altIcon, DefaultH: altIcon}})
	}
	if alt != "" {
		if !s.TextDecoration.None() {
			deco = append(deco[:len(deco):len(deco)], decoOf(s, s.Font.Size))
		}
		kids = append(kids, b.text(n, &Box{Kind: Text, Anonymous: true, Style: in.Style, Text: alt, Deco: deco})...)
	}
	in.Children = kids
	for _, k := range kids {
		k.Parent = in
	}
	return box
}

// noPicture draws the thin frame of an <img> with no source, if it's given a
// width and a height.
func (pt *painter) noPicture(b *Box, x, y, w, h float32) {
	if s := b.Style; !s.Width.IsAuto() && !s.Height.IsAuto() {
		pt.p.Box(x+pt.dx, y+pt.dy, w, h, zp.BoxStyle{Border: zp.RGB(192, 192, 192), BorderWidth: 1})
	}
}

// brokenImage draws a broken image's icon at x, y: a page with a picture
// on it, a corner folded.
func (pt *painter) brokenImage(x, y, w, h float32) {
	k := w / altIcon
	at := func(rx, ry, rw, rh float32, c zp.Color) { pt.p.Rect(x+rx*k, y+ry*k, rw*k, rh*k, c) }
	line, sky, hill := zp.RGB(150, 150, 150), zp.RGB(198, 216, 246), zp.RGB(96, 175, 62)
	at(0, 0, 11, 1, line)
	at(0, 0, 1, 16, line)
	at(15, 4, 1, 5, line)
	at(11, 0, 1, 5, line)
	at(11, 4, 5, 1, line)
	at(12, 1, 1, 1, line)
	at(13, 2, 1, 1, line)
	at(14, 3, 1, 1, line)
	at(1, 1, 10, 13, sky)
	at(11, 5, 4, 4, sky)
	at(3, 4, 4, 2, zp.RGB(255, 255, 255))
	at(4, 3, 2, 1, zp.RGB(255, 255, 255))
	at(1, 13, 9, 2, hill)
	at(3, 11, 6, 2, hill)
	at(5, 10, 3, 1, hill)
	at(0, 15, 9, 1, line)
}

// isImg says whether b is an <img>'s own box.
func isImg(b *Box) bool { return b.Node != nil && b.Node.Is(atom.Img) && b.Pseudo == "" }
