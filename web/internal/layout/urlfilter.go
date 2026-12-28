package layout

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"github.com/undefinedopcode/zeropoint/web/internal/svg"
)

// filter: url(#f) on a box: what it draws goes through an SVG <filter>, on
// the CPU, as the layer it's in ends (render.Layer.Filter).

// PaintDocs are PaintImages that also have SVG documents: at a URL, or nil
// (it's not here yet, or never will be).
type PaintDocs interface {
	Doc(url string) *svg.Doc
	// Apart says whether n is a frame (or an object) with a document of
	// another origin in it, or in a frame in it.
	Apart(n *dom.Node) bool
}

// placedFilter is a filter where its layer is.
type placedFilter struct {
	F    *svg.Filter
	K    float64 // the layer's pixels in a user unit
	X, Y float64 // the user space's origin, in the layer's pixels
	ID   string
}

func (p *placedFilter) Key() string { return p.ID }

func (p *placedFilter) Filter(pix []byte, w, h int) { p.F.Apply(pix, w, h, p.K, p.X, p.Y) }

// urlPass is a filter pass that's an SVG filter's: its region, and how far
// past that it looks, in CSS pixels from the box's frame.
type urlPass struct {
	f          *svg.Filter
	key        string
	k          float32 // CSS pixels (zoomed) in a user unit
	x, y       float32 // its user space's origin, with the frame's offset
	rx, ry     float32 // its region
	rw, rh, by float32
}

// urlFilters says whether s has an SVG filter among its filters.
func urlFilters(s *style.Style) bool {
	for _, f := range s.Filters {
		if f.Name == "url" {
			return true
		}
	}
	return false
}

// resolve finds the passes' SVG filters for box b: those there aren't do
// nothing, as in Chrome.
func (pt *painter) resolve(b *Box, ps []filterPass) []filterPass {
	some := false
	for i := range ps {
		some = some || ps[i].url != ""
	}
	if !some {
		return ps
	}
	out, tainted := ps[:0:0], false
	for _, p := range ps {
		if p.url != "" {
			if p.svg = pt.urlFilter(b, p.url, false); p.svg == nil {
				continue
			}
			p.svg.f.Tainted = tainted
			if tainted {
				p.svg.key += " tainted"
			}
		}
		if c := p.shadow.Color; c.A > 0 && c == rc(b.Style.Color) {
			tainted = true // (a currentcolor, or as good as)
		}
		out = append(out, p)
	}
	return out
}

// apartIn says whether a frame of another origin is in b.
func apartIn(b *Box, docs PaintDocs) bool {
	if b.Replaced != nil && b.Node != nil && docs.Apart(b.Node) {
		return true
	}
	return slices.ContainsFunc(b.Children, func(c *Box) bool { return apartIn(c, docs) })
}

// urlFilter is the SVG filter ref, a url(), says for b, or for what's
// behind it; nil if there's none.
func (pt *painter) urlFilter(b *Box, ref string, behind bool) *urlPass {
	docs, ok := pt.images.(PaintDocs)
	if !ok || b.Node == nil {
		return nil
	}
	n := b.Node
	if n.Type != dom.ElementNode {
		n = n.ParentElement()
	}
	// (as CSS text, url("…"): what's in it can't have quotes unescaped)
	ref = strings.TrimSuffix(strings.TrimPrefix(ref, "url("), ")")
	ref = strings.ReplaceAll(strings.Trim(ref, `"'`), `\`, "")
	src, id, ok := strings.Cut(ref, "#")
	in := b
	if behind {
		in = pt.pg.Root // (whatever may be behind it)
	}
	if ok && apartIn(in, docs) {
		return nil // (a page could tell what's in the frame by how long a filter takes)
	}
	if !ok || n == nil {
		return nil
	}
	if src == "" {
		m := svgWhole(n, "url(#"+id+")")
		if m == "" {
			return nil
		}
		src = dataSVG(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink">` + m + `</svg>`)
	}
	d := docs.Doc(src)
	if d == nil {
		return nil
	}
	z := b.Style.EffectiveZoom()
	x, y, w, h := refBox(b)
	var e inkBox
	if !behind {
		pt.pg.inked(b, &e)
	}
	if !e.any {
		e = inkBox{x0: x, y0: y, x1: x + w, y1: y + h}
	}
	f := d.FilterOf(id, float64(w/z), float64(h/z), [4]float64{float64((e.x0 - x) / z), float64((e.y0 - y) / z), float64((e.x1 - x) / z), float64((e.y1 - y) / z)})
	if f == nil {
		return nil
	}
	p := &urlPass{f: f, k: z, by: float32(f.Reach()) * z}
	pt.frame(b, func() { p.x, p.y = x+pt.dx, y+pt.dy })
	r := f.Region()
	p.rx, p.ry, p.rw, p.rh = p.x+float32(r[0])*z, p.y+float32(r[1])*z, float32(r[2])*z, float32(r[3])*z
	p.key = fmt.Sprint(src, "#", id, f.Pictures(), " ", w/z, "x", h/z, r)
	return p
}

// layer sets up layer y to go through the filter: k is the target's
// pixels in a CSS pixel, (tx, ty) its origin, and view what's seen.
func (p *urlPass) layer(y *render.Layer, k, tx, ty float32, view render.Rect) {
	area := render.Rect{X: tx + (p.rx-p.by)*k, Y: ty + (p.ry-p.by)*k, W: (p.rw + 2*p.by) * k, H: (p.rh + 2*p.by) * k}
	if by := p.by*k + 1; p.rw > 0 && p.rh > 0 {
		area = area.Intersect(render.Rect{X: view.X - by, Y: view.Y - by, W: view.W + 2*by, H: view.H + 2*by})
	} else {
		area = render.Rect{}
	}
	if area.Empty() {
		y.Rect = render.Rect{}
		return
	}
	x0, y0 := math.Floor(float64(area.X)), math.Floor(float64(area.Y))
	x1, y1 := math.Ceil(float64(area.X+area.W)), math.Ceil(float64(area.Y+area.H))
	y.Rect = render.Rect{X: float32(x0), Y: float32(y0), W: float32(x1 - x0), H: float32(y1 - y0)}
	y.Filter = p.placed(k, tx-float32(x0), ty-float32(y0))
}

// placed is the filter for a layer of k pixels to a CSS pixel, whose
// origin's at (tx, ty) in it.
func (p *urlPass) placed(k, tx, ty float32) *placedFilter {
	f := &placedFilter{F: p.f, K: float64(k * p.k), X: float64(tx + p.x*k), Y: float64(ty + p.y*k)}
	f.ID = fmt.Sprintf("%s %g %.3f %.3f", p.key, f.K, f.X, f.Y)
	return f
}

// refBox is b's border box, or if it's an inline one what's round its
// pieces on the lines.
func refBox(b *Box) (x, y, w, h float32) {
	if b.Kind != Inline {
		return b.X, b.Y, b.W, b.H
	}
	var e inkBox
	for _, ln := range b.on {
		for i := range ln.Frags {
			if f := &ln.Frags[i]; f.Kind == FragBox && f.Box == b {
				e.add(f.X, f.Y, f.W, f.H, 0)
			}
		}
	}
	return e.x0, e.y0, e.x1 - e.x0, e.y1 - e.y0
}

// inked adds to e where b, and what's in it, paints, as closely as a
// filter's region goes by (extentOf leaves room round it).
func (pg *Page) inked(b *Box, e *inkBox) {
	box := func(s *style.Style, x, y, w, h float32) {
		if s.Hidden() {
			return
		}
		e.add(x, y, w, h, 0)
		for _, sh := range s.BoxShadow {
			if !sh.Inset {
				e.add(x+sh.X, y+sh.Y, w, h, sh.Spread+1.5*sh.Blur)
			}
		}
		if s.Outline.Visible() {
			e.add(x, y, w, h, max(0, s.Outline.Width+s.OutlineOffset))
		}
	}
	if b.Kind != Inline {
		box(b.Style, b.X, b.Y, b.W, b.H)
	}
	if skips(b) {
		return
	}
	var in inkBox
	lines, only := b.Lines, (*Box)(nil)
	if b.Kind == Inline {
		lines, only = b.on, b
	}
	for _, ln := range lines {
		for i := range ln.Frags {
			f := &ln.Frags[i]
			if f.hidden || only != nil && !fragIn(f, only) {
				continue
			}
			s := f.drawn().Style
			if s == nil {
				continue
			}
			switch f.Kind {
			case FragAtomic:
				pg.inkedKid(f.Box, &in)
			case FragText:
				if !s.Hidden() {
					in.add(f.X, f.Y, f.W, f.H, s.TextStroke/2)
					for _, w := range s.TextShadow {
						in.add(f.X+w.X, f.Y+w.Y, f.W, f.H, 1.5*w.Blur)
					}
				}
			case FragBox:
				was := *e
				*e = inkBox{}
				box(s, f.X, f.Y, f.W, f.H)
				in.join(*e)
				*e = was
			}
		}
	}
	var kids func(b *Box)
	kids = func(b *Box) {
		for _, c := range b.Children {
			if c.Kind == Block {
				pg.inkedKid(c, &in)
			} else if c.Kind == Inline {
				kids(c)
			}
		}
	}
	kids(b)
	if in.any && b.Kind != Inline && pg.clips(b) {
		x0, y0, x1, y1 := max(in.x0, b.X), max(in.y0, b.Y), min(in.x1, b.X+b.W), min(in.y1, b.Y+b.H)
		if x1 <= x0 || y1 <= y0 {
			return
		}
		in = inkBox{x0: x0, y0: y0, x1: x1, y1: y1, any: true}
	}
	e.join(in)
}

func (pg *Page) inkedKid(c *Box, e *inkBox) {
	if c.Style == nil {
		return
	}
	var k inkBox
	pg.inked(c, &k)
	if by := filterRoom(c.Style); by > 0 && k.any {
		k = k.grown(float32(math.Ceil(float64(by) * 2.8 / 3)))
	}
	if k = k.turned(c); !k.all {
		e.join(k)
	}
}
