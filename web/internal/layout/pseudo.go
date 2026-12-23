package layout

import (
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// A view transition's pseudo-elements, as boxes: a page of their own,
// over the document's, its images (::view-transition-old() and -new())
// replaced elements showing captured pictures.

// Picture is a captured image: List draws it (nil: nothing yet) as if its
// W by H box (CSS px) were at X, Y (device pixels), K device pixels to a
// CSS px.
type Picture struct {
	List    *render.List
	X, Y, K float32
	W, H    float32
}

// BuildPseudo is the box tree of pseudo-element node n (styled, as those
// in it are) in an empty root styled initial: pics are the images' nodes'
// pictures.
func BuildPseudo(n *dom.Node, initial *style.Style, pics map[*dom.Node]*Picture) *Box {
	b := &builder{counters: map[string][]counter{}, resolve: func(s string) string { return s }, pics: pics}
	root := &Box{Kind: Block, Node: &dom.Node{Type: dom.ElementNode, Tag: "::root"}, Style: initial}
	root.Children = b.element(n, nil)
	for _, c := range root.Children {
		c.Parent = root
	}
	normalize(root)
	return root
}

// picture paints r's picture into b's content box, as object-fit says.
func (pt *painter) picture(b *Box, pic *Picture, x, y, w, h float32) {
	if pic.List == nil || pic.W <= 0 || pic.H <= 0 || pt.t.List == nil {
		return
	}
	s := b.Style
	if o := s.OverflowX; o == "clip" || o == "hidden" {
		pt.pushClip(x, y, w, h)
		defer pt.popClip()
	}
	fw, fh := w, h
	switch contain := min(w/pic.W, h/pic.H); s.ObjectFit {
	case "contain":
		fw, fh = pic.W*contain, pic.H*contain
	case "cover":
		c := max(w/pic.W, h/pic.H)
		fw, fh = pic.W*c, pic.H*c
	case "none":
		fw, fh = pic.W, pic.H
	case "scale-down":
		c := min(1, contain)
		fw, fh = pic.W*c, pic.H*c
	}
	x += s.ObjectPosition[0].Resolve(w - fw)
	y += s.ObjectPosition[1].Resolve(h - fh)
	t, l := pt.t, pt.t.List
	k := t.Scale
	x, y = t.X+(x+pt.dx)*k, t.Y+(y+pt.dy)*k
	sx, sy := fw*k/(pic.W*pic.K), fh*k/(pic.H*pic.K)
	if nearly(sx, 1) && nearly(sy, 1) {
		l.Append(pic.List, x-pic.X, y-pic.Y)
		return
	}
	// Scaled: in a layer, drawn as captured, only as much of it as shows.
	clip := l.Clip()
	ly := l.BeginLayer(render.Rect{})
	l.ResetClip(render.NoClip)
	m := l.Mark()
	l.Append(pic.List, 0, 0)
	rect := l.Bounds(m)
	l.PopClip()
	ox, oy := x-pic.X*sx, y-pic.Y*sy
	if sx > 0 && sy > 0 {
		c := clip.Rect
		rect = render.Rect{X: rect.X - 1, Y: rect.Y - 1, W: rect.W + 2, H: rect.H + 2}
		rect = rect.Intersect(render.Rect{X: (c.X-ox)/sx - 1, Y: (c.Y-oy)/sy - 1, W: c.W/sx + 2, H: c.H/sy + 2})
	}
	if rect.Empty() || sx <= 0 || sy <= 0 {
		l.EndLayer(ly, 0)
		return
	}
	y2 := &l.Layers[ly]
	y2.Rect, y2.Transform, y2.Clip = rect, [6]float32{sx, 0, 0, sy, ox, oy}, clip
	l.EndLayer(ly, 1)
}

func nearly(a, b float32) bool { return a-b < 1e-4 && b-a < 1e-4 }

// blendsIn says whether something in stacking context b mixes with what's
// under it in b (mix-blend-mode), so that b is a group of its own.
func blendsIn(b *Box) bool {
	if !style.Blends.Load() {
		return false
	}
	for _, c := range b.Children {
		if !makesContext(c) {
			if blendsIn(c) {
				return true
			}
		} else if m := c.Style.MixBlendMode; m == "plus-lighter" || blendOf(m) != render.BlendNormal {
			return true
		}
	}
	return false
}

// blendOf is a mix-blend-mode or background-blend-mode, as the renderer
// has it (plus-lighter is Layer.Plus).
func blendOf(k string) render.Blend {
	switch k {
	case "multiply":
		return render.BlendMultiply
	case "screen":
		return render.BlendScreen
	case "overlay":
		return render.BlendOverlay
	case "darken":
		return render.BlendDarken
	case "lighten":
		return render.BlendLighten
	case "color-dodge":
		return render.BlendColorDodge
	case "color-burn":
		return render.BlendColorBurn
	case "hard-light":
		return render.BlendHardLight
	case "soft-light":
		return render.BlendSoftLight
	case "difference":
		return render.BlendDifference
	case "exclusion":
		return render.BlendExclusion
	case "hue":
		return render.BlendHue
	case "saturation":
		return render.BlendSaturation
	case "color":
		return render.BlendColor
	case "luminosity":
		return render.BlendLuminosity
	}
	return render.BlendNormal
}

// Named is a named element in a view transition: where its border box is
// in the view.
type Named struct {
	Name string
	Node *dom.Node
	W, H float32
	// M maps its border box (its corner at 0, 0) to the view.
	M [6]float64
}

// Named are the elements with a name in a view transition (of the
// document, or within an element, itself called root), in the document's
// order, with the page scrolled down by sy; the root's box is the view.
func (pg *Page) Named(within *dom.Node, sy float32) []Named {
	var out []Named
	var walk func(b *Box)
	walk = func(b *Box) {
		name := TransitionName(b)
		if within != nil {
			if b.Node == within && !b.Anonymous && b.Pseudo == "" {
				name = "root"
			} else if b.Node == nil || !within.Contains(b.Node) {
				name = ""
			}
		}
		switch {
		case name == "":
		case b == pg.Root:
			out = append(out, Named{Name: name, Node: b.Node, W: pg.W, H: pg.H, M: [6]float64{1, 0, 0, 1, 0, 0}})
		case makesContext(b) || b.Node == within:
			out = append(out, Named{Name: name, Node: b.Node, W: b.W, H: b.H, M: pg.shownAt(b, sy)})
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	if pg.Root != nil {
		walk(pg.Root)
	}
	return out
}

// shownAt maps b's border box to where it's shown in the view.
func (pg *Page) shownAt(b *Box, sy float32) [6]float64 {
	pt := &painter{pg: pg, sy: sy, dy: -sy, sx: pg.SX, dx: -pg.SX, vw: pg.W, vh: pg.H, hit: &hitState{all: true}}
	at := func(b *Box) (dx, dy float64) {
		pt.frame(b, func() { dx, dy = float64(pt.dx), float64(pt.dy) })
		return dx, dy
	}
	xf := identityH
	var up []*Box
	for a := b; a != nil && a != pg.Root; a = a.Parent {
		up = append(up, a)
	}
	for i := len(up) - 1; i >= 0; i-- {
		if m, translate, ok := transformOf(up[i]); ok && !translate {
			dx, dy := at(up[i])
			xf = xf.mul(homog{1, 0, dx, 0, 1, dy, 0, 0, 1}).mul(m).mul(homog{1, 0, -dx, 0, 1, -dy, 0, 0, 1}).norm()
		}
	}
	dx, dy := at(b)
	xf = xf.mul(homog{1, 0, dx + float64(b.X), 0, 1, dy + float64(b.Y), 0, 0, 1}).norm()
	if !xf.affine() {
		return [6]float64{1, 0, 0, 1, dx + float64(b.X), dy + float64(b.Y)}
	}
	s := xf[8]
	return [6]float64{xf[0] / s, xf[3] / s, xf[1] / s, xf[4] / s, xf[2] / s, xf[5] / s}
}
