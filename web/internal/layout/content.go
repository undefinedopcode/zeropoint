package layout

import (
	"strings"

	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Content is something a page shows that's more than its dressing: a
// block's text, or a picture (paint timing's "contentful").
type Content struct {
	Node *dom.Node // the element it's of (a pseudo-element's is the one it's in)
	Text bool
	// Faint: the text's clear: it counts as content, but isn't to be seen.
	Faint bool
	// URL is a picture's; "" for what Node draws itself (a canvas, a field,
	// an <svg>).
	URL string
	// Own: it's the element's own picture, not one its style gives it.
	Own bool
	// Size is how big all of it is shown, and Seen how much is in view.
	Size [2]float32
	Seen float32
}

// Contents tells f of the content of pg that's in view, scrolled to
// (sx, sy), till it says false; and says whether anything at all is painted
// there. whole: of what the page can be scrolled to as well (Seen is 0).
// natural is a picture's size (0: it isn't here).
func (pg *Page) Contents(sx, sy float32, whole bool, natural func(url string) (w, h int), f func(Content) bool) (painted bool) {
	if pg.Root == nil {
		return false
	}
	w := contents{shiftWalk: shiftWalk{pt: painter{pg: pg, sx: sx, sy: sy, vh: pg.H, vw: pg.W}, visible: [4]float32{0, 0, pg.W, pg.H}}, natural: natural, tell: f, whole: whole}
	if whole {
		w.visible = [4]float32{-pg.Left - sx, -sy, pg.Left + max(pg.Width, pg.W), max(pg.Height, pg.H)}
	}
	w.box(pg.Root)
	return w.painted
}

type contents struct {
	shiftWalk
	natural func(string) (int, int)
	tell    func(Content) bool
	painted bool
	done    bool
	whole   bool
}

// say tells of c, that's at r in the document: in b, or (inside) in what it holds.
func (w *contents) say(b *Box, inside bool, r [4]float32, c Content) {
	at := w.pt.where(b, inside, r[1]).rect(r[0], r[1], r[2], r[3])
	c.Size = [2]float32{at[2], at[3]}
	if in := overlap(at, w.clip(b, inside)); in[2] > 0 {
		w.painted = true
		in = overlap(in, [4]float32{0, 0, w.pt.pg.W, w.pt.pg.H})
		c.Seen = in[2] * in[3]
		w.done = w.done || !w.tell(c)
	}
}

// elementOf is the element b is of, or in.
func elementOf(b *Box) *dom.Node {
	for ; b != nil; b = b.Parent {
		if b.Node != nil && !b.Anonymous && b.Pseudo == "" && b.Node.Type == dom.ElementNode {
			return b.Node
		}
	}
	return nil
}

func (w *contents) box(b *Box) {
	s := b.Style
	if w.done || s != nil && (s.Opacity <= 0 || !w.whole && !w.pt.inReach(b)) {
		return
	}
	w.pt.enter(b)
	if s != nil && s.Visibility == "visible" {
		w.own(b, s)
	}
	if s != nil && skips(b) {
		return
	}
	w.texts(b)
	var kids func(p *Box)
	kids = func(p *Box) {
		for _, c := range p.Children {
			if isAbs(c) || c.Kind == Block {
				w.box(c)
			} else if c.Kind == Inline && (c.Style == nil || c.Style.Opacity > 0) {
				kids(c)
			}
		}
	}
	kids(b)
}

// own tells of b's own pictures.
func (w *contents) own(b *Box, s *style.Style) {
	n, all := elementOf(b), [4]float32{b.X, b.Y, b.W, b.H}
	if n == nil {
		return
	}
	if r := b.Replaced; r != nil {
		x, y, cw, ch := edgeBox(b, b.X, b.Y, b.W, b.H, "content-box")
		if in := [4]float32{x, y, cw, ch}; n.Is(atom.Iframe) {
			w.painted = w.painted || cw > 0 && ch > 0
		} else if nw, nh := w.natural(r.URL); r.URL != "" && nw > 0 && nh > 0 && !r.Failed {
			dx, dy, dw, dh := fitted(s, float32(nw), float32(nh), x, y, cw, ch)
			w.say(b, false, overlap([4]float32{dx, dy, dw, dh}, in), Content{Node: n, URL: r.URL, Own: b.Pseudo == ""})
		} else if r.URL == "" || n.Is(atom.Video) || IsCanvasURL(r.URL) {
			w.say(b, false, in, Content{Node: n, Own: true})
		}
	}
	if !w.painted {
		if look, ok := decorated(b); ok && b.Replaced == nil {
			at := overlap(w.pt.where(b, false, b.Y).rect(look[0], look[1], look[2], look[3]), w.clip(b, false))
			w.painted = at[2] > 0
		}
	}
	picture := func(im *style.Image, r [4]float32) {
		if im == nil || im.URL == "" || w.done {
			return
		}
		if nw, nh := w.natural(im.URL); nw > 0 && nh > 0 {
			w.say(b, false, r, Content{Node: n, URL: im.URL})
		}
	}
	page := b == w.pt.pg.Root
	if p := b.Parent; n.Is(atom.Body) && p != nil && p == w.pt.pg.Root && p.Style != nil && p.Style.Background.Color.Invisible() && len(p.Style.Background.Layers) == 0 {
		page = true // (the body's is the page's)
	}
	if page {
		all = [4]float32{0, 0, max(w.pt.pg.Width, w.pt.pg.W), max(w.pt.pg.Height, w.pt.pg.H)}
	}
	layers := func(ls []style.BgLayer) {
		for i := range ls {
			l := &ls[i]
			nw, nh := w.natural(l.Image.URL)
			if l.Image.URL == "" || nw <= 0 || nh <= 0 {
				continue
			}
			ox, oy, ow, oh := edgeBox(b, b.X, b.Y, b.W, b.H, l.Origin)
			if page {
				ox, oy, ow, oh = all[0], all[1], all[2], all[3]
			}
			tw, th := bgSize(l, ow, oh, float32(nw), float32(nh), float32(nw)/float32(nh))
			if tw <= 0 || th <= 0 {
				continue
			}
			r := all
			if l.RepeatX == "no-repeat" {
				r[0], r[2] = ox+l.PosX.Resolve(ow-tw), tw
			}
			if l.RepeatY == "no-repeat" {
				r[1], r[3] = oy+l.PosY.Resolve(oh-th), th
			}
			picture(&l.Image, overlap(r, all))
		}
	}
	layers(s.Background.Layers)
	layers(s.Mask)
	if s.BorderImage != nil {
		wide := false
		for _, v := range s.BorderImageParts().Width {
			wide = wide || v.IsAuto || v.IsLen && v.Len.Resolve(1) > 0 || !v.IsLen && v.N > 0
		}
		if wide {
			picture(s.BorderImage, all)
		}
	}
}

// texts tells of b's own text, all of it as one.
func (w *contents) texts(b *Box) {
	var at [4]float32
	var of, faint *Box
	for _, ln := range b.Lines {
		for i := range ln.Frags {
			f := &ln.Frags[i]
			if f.Kind == FragAtomic {
				w.box(f.Box)
				continue
			}
			if f.Kind != FragText || f.Box == nil || f.W <= 0 || strings.TrimSpace(f.Box.Text) == "" || !shows(f.Box, b) {
				continue
			}
			r := [4]float32{f.X, f.Y, f.W, f.H}
			if !inked(f.Box.Style) {
				faint = f.Box
				continue
			}
			if of == nil {
				of, at = f.Box, r
			} else {
				at = round4(at, r)
			}
		}
	}
	if w.done || of == nil && faint == nil {
		return
	}
	if of == nil {
		of, at = faint, [4]float32{b.X, b.Y, b.W, b.H}
	} else {
		faint = nil
	}
	n := elementOf(b)
	if n == nil || n.Is(atom.Body) || n.Is(atom.Html) { // (nothing but the page: what it's in there)
		n = elementOf(of)
	}
	w.say(b, true, at, Content{Node: n, Text: true, Faint: faint != nil})
}

// shows says whether text box t, in block b, isn't hidden.
func shows(t, b *Box) bool {
	s := t.Style
	if s == nil || s.Visibility != "visible" {
		return false
	}
	for p := t; p != nil && p != b; p = p.Parent {
		if p.Style != nil && p.Style.Opacity <= 0 {
			return false
		}
	}
	return true
}

// inked says whether text of style s is drawn with anything to be seen.
func inked(s *style.Style) bool {
	fill := s.Color
	if s.FillColor != nil {
		fill = *s.FillColor
	}
	if !fill.Invisible() || s.TextStroke > 0 && (s.TextStrokeColor == nil && !s.Color.Invisible() || s.TextStrokeColor != nil && !s.TextStrokeColor.Invisible()) {
		return true
	}
	for _, sh := range s.TextShadow {
		if sh.Current && !s.Color.Invisible() || !sh.Current && !sh.Color.Invisible() {
			return true
		}
	}
	return false
}
