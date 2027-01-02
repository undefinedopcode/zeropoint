package layout

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"github.com/undefinedopcode/zeropoint/web/internal/svg"
)

// Masks the renderer can't make of images by itself (their alpha, one over
// another) are worked out here, as one picture: layers taken by their
// luminance (mask-mode), put together other than by adding
// (mask-composite), spaced apart, unclipped, or a <mask> of the page's.

// maskWays are a mask's layers' mask-mode and mask-composite.
func maskWays(s *style.Style) (modes, comps []string) {
	list := func(p string) []string {
		if v := s.SaidValue(p); v != "" {
			return strings.Split(v, ", ")
		}
		return []string{""}
	}
	return list("mask-mode"), list("mask-composite")
}

// mixedMask says whether s's mask is one of those.
func mixedMask(s *style.Style) bool {
	if len(s.Mask) != 1 {
		return true
	}
	modes, _ := maskWays(s)
	l := &s.Mask[0]
	return l.Image.Ref != "" || modes[0] == "luminance" || l.RepeatX == "space" || l.RepeatY == "space" || l.Clip == "no-clip"
}

// maskPiece is a border box a mask is for, in the document: an inline box
// has one a line, each as if it were whole (sliced) and cut to what's on
// the line.
type maskPiece struct {
	x, y, w, h float32
	cut        *[4]float32
}

// maskLayer is one of a mask's layers for a piece, in device pixels.
type maskLayer struct {
	src    *render.ImageSource // (nil, and mask nil: nothing)
	im     render.Image
	at     []render.Rect // where its tiles are, if not from im
	mask   *svg.Mask
	kind   string // how mask's taken: luminance or alpha ("": as it says)
	clip   render.Rect
	lum    bool
	how    string  // how it's put with those below
	ox, oy float32 // the piece's corner
}

// maskLayers are b's mask's layers for a piece, and them as text; view is
// what of the window it's for.
func (pt *painter) maskLayers(b *Box, p maskPiece, view render.Rect, key *strings.Builder) []maskLayer {
	s := b.Style
	modes, comps := maskWays(s)
	corner := pt.dev(p.x, p.y, 0, 0)
	var out []maskLayer
	for i := range s.Mask {
		l := &s.Mask[i]
		mode := modes[i%len(modes)]
		la := maskLayer{how: comps[i%len(comps)], lum: mode == "luminance", ox: corner.X, oy: corner.Y}
		switch {
		case l.Image.Ref != "":
			var doc string
			la.mask, doc = svgMask(b, l.Image.Ref, p.w, p.h)
			la.clip = view
			if mode != "match-source" {
				la.kind = mode
			}
			fmt.Fprintf(key, " <%s %s %s>", doc, la.kind, la.how)
		case l.Image.Grad != nil || l.Image.URL != "" && pt.images != nil:
			ox, oy, ow, oh := edgeBox(b, p.x, p.y, p.w, p.h, l.Origin)
			cx, cy, cw, ch := edgeBox(b, p.x, p.y, p.w, p.h, l.Clip)
			if l.Clip == "no-clip" {
				cx, cy, cw, ch = -pt.dx-pt.vw, -pt.dy-pt.vh, 3*pt.vw, 3*pt.vh
			}
			im, px, py, tw, th, ok := pt.bgImage(b, l, ox, oy, ow, oh, cx, cy, cw, ch)
			if ok {
				la.im, la.src, la.clip = im, im.Src, im.Rect
				xs, xok := spaced(l.RepeatX, px, tw, ox, ow, cx, cw)
				ys, yok := spaced(l.RepeatY, py, th, oy, oh, cy, ch)
				if (xok || yok) && len(xs)*len(ys) <= 1024 {
					la.clip = pt.dev(cx, cy, cw, ch)
					for _, ty := range ys {
						for _, tx := range xs {
							la.at = append(la.at, pt.dev(tx, ty, tw, th))
						}
					}
				}
				fmt.Fprintf(key, " <%d.%d", im.Src.ID, im.Src.Version)
			}
			fmt.Fprintf(key, " %v %s>", la.lum, la.how)
		default: // (none: transparent black, which still counts)
			fmt.Fprintf(key, " <%s>", la.how)
		}
		out = append(out, la)
	}
	return out
}

// mixedMask is b's mask as one picture, in device pixels, for the pieces
// b has; ok false if nothing shows through it.
func (pt *painter) mixedMask(b *Box, pieces []maskPiece) (out render.Image, ok bool) {
	k := pt.t.Scale
	// What of the window it's worked out for: the view and one round it.
	view := pt.dev(-pt.dx-pt.vw, -pt.dy-pt.vh, 3*pt.vw, 3*pt.vh)
	type part struct {
		ls  []maskLayer
		cut *render.Rect
	}
	var parts []part
	var key strings.Builder
	x0, y0, x1, y1 := float32(math.Inf(1)), float32(math.Inf(1)), float32(math.Inf(-1)), float32(math.Inf(-1))
	for _, p := range pieces {
		t := part{ls: pt.maskLayers(b, p, view, &key)}
		if p.cut != nil {
			c := pt.dev(p.cut[0], p.cut[1], p.cut[2], p.cut[3])
			t.cut = &c
		}
		for _, l := range t.ls {
			if l.src == nil && l.mask == nil {
				continue
			}
			c := l.clip
			if t.cut != nil {
				c = c.Intersect(*t.cut)
			}
			if !c.Empty() {
				x0, y0, x1, y1 = min(x0, c.X), min(y0, c.Y), max(x1, c.X+c.W), max(y1, c.Y+c.H)
			}
		}
		parts = append(parts, t)
	}
	floor := func(v float32) float32 { return float32(math.Floor(float64(v))) }
	x0, y0 = floor(max(x0, view.X)), floor(max(y0, view.Y))
	x1, y1 = -floor(-min(x1, view.X+view.W)), -floor(-min(y1, view.Y+view.H))
	if !(x1 > x0 && y1 > y0) {
		return out, false
	}
	W, H := min(int(x1-x0), maxShapeMask), min(int(y1-y0), maxShapeMask)
	at := func(r render.Rect) render.Rect { return render.Rect{X: r.X - x0, Y: r.Y - y0, W: r.W, H: r.H} }
	fmt.Fprintf(&key, " %dx%d %.4f", W, H, k)
	for _, p := range parts {
		if p.cut != nil {
			fmt.Fprintf(&key, " |%.2f", at(*p.cut))
		}
		for _, l := range p.ls {
			fmt.Fprintf(&key, " %.2f %.2f %.2f,%.2f", at(l.clip), at(l.im.Tile), l.ox-x0, l.oy-y0)
			for _, r := range l.at {
				fmt.Fprintf(&key, " %.2f", at(r))
			}
		}
	}
	z := float64(k * b.Style.EffectiveZoom())
	cover := func(l *maskLayer) []float32 {
		one := make([]float32, W*H)
		switch {
		case l.mask != nil:
			return l.mask.Cover(icon.NewCanvas(W, H), icon.Affine{z, 0, 0, z, float64(l.ox - x0), float64(l.oy - y0)}, l.kind)
		case l.src != nil && l.at == nil:
			tiled(one, W, H, l.src, at(l.clip), at(l.im.Tile), l.im.RepeatX, l.im.RepeatY, l.lum)
		}
		for _, r := range l.at {
			tiled(one, W, H, l.src, at(l.clip), at(r), false, false, l.lum)
		}
		return one
	}
	src := pt.raster("mask"+key.String(), W, H, func() []byte {
		all := make([]float32, W*H)
		for _, p := range parts {
			var cov []float32
			for i := len(p.ls) - 1; i >= 0; i-- {
				one := cover(&p.ls[i])
				if cov == nil {
					cov = one // (the last is over nothing, whatever it says)
					continue
				}
				for j, a := range one {
					switch d := cov[j]; p.ls[i].how {
					case "subtract":
						cov[j] = a * (1 - d)
					case "intersect":
						cov[j] = d * a
					case "exclude":
						cov[j] = a*(1-d) + d*(1-a)
					default:
						cov[j] = a + d*(1-a)
					}
				}
			}
			for y := range H {
				for x := range W {
					on := float32(1)
					if p.cut != nil {
						c := at(*p.cut)
						on = max(0, min(float32(x+1), c.X+c.W)-max(float32(x), c.X)) * max(0, min(float32(y+1), c.Y+c.H)-max(float32(y), c.Y))
					}
					if on > 0 {
						all[y*W+x] += cov[y*W+x] * on
					}
				}
			}
		}
		pix := make([]byte, 4*W*H)
		for i, v := range all {
			a := byte(min(1, max(0, v))*255 + 0.5)
			pix[4*i], pix[4*i+1], pix[4*i+2], pix[4*i+3] = a, a, a, a
		}
		return pix
	})
	if src == nil {
		return out, false
	}
	return render.Image{Rect: render.Rect{X: x0, Y: y0, W: float32(W), H: float32(H)}, Src: src, Opacity: 1, Clip: render.NoClip}, true
}

// masked says whether an inline box of style s has a mask or a clip-path:
// what's in it is drawn as a group, and cut.
func masked(s *style.Style) bool {
	return s != nil && (len(s.Mask) > 0 || s.ClipShape != nil || len(s.ClipPath) > 0)
}

// clipRefOf is inline box b with the box its clip-path goes by, its first
// line's: one without size where it starts if blocks split it and there's
// nothing before them. nil if it has none.
func clipRefOf(b *Box) *Box {
	c := *b
	for _, ln := range b.on {
		for i := range ln.Frags {
			if f := &ln.Frags[i]; f.Kind == FragBox && f.Box == b {
				if c.X, c.Y, c.W, c.H = f.X, f.Y, f.W, f.H; ln.Empty {
					c.Y, c.H = ln.Y, 0
				}
				return &c
			}
		}
	}
	if p := b.block(); p != nil && len(b.on) == 0 && b.NoEnd {
		c.X, c.Y, c.W, c.H = p.X, p.Y, 0, 0
		return &c
	}
	return nil
}

// cutAway says whether the point that's hit is outside inline box b's
// clip-path, whose reference box is its first line's.
func (pt *painter) cutAway(b *Box) bool {
	if len(b.Style.ClipPath) == 0 {
		return false
	}
	if c := clipRefOf(b); c != nil {
		var dx, dy float32
		pt.frame(b, func() { dx, dy = pt.dx, pt.dy })
		return clippedOff(c, pt.hit.x-dx-c.X, pt.hit.y-dy-c.Y)
	}
	return false
}

// cutInline starts what inline box b's clip-path and mask do to what's
// drawn till what it returns is called.
// (part: of its piece b, one of those blocks split it in: its mask alone.)
func (pt *painter) cutInline(b *Box, part bool) func() {
	if part && len(b.Style.Mask) == 0 {
		return func() {}
	}
	var pieces []maskPiece
	for _, ln := range b.on {
		for i := range ln.Frags {
			f := &ln.Frags[i]
			if f.Kind != FragBox || f.Box != b {
				continue
			}
			before, all := joined(f)
			if all < f.W {
				before, all = 0, f.W
			}
			if slices.ContainsFunc(b.Style.Mask, func(m style.BgLayer) bool { return m.Clip == "no-clip" }) {
				if len(pieces) == 0 { // (not cut: as if on one line)
					pieces = append(pieces, maskPiece{x: f.X - before, y: f.Y, w: all, h: f.H})
				}
				continue
			}
			pieces = append(pieces, maskPiece{x: f.X - before, y: f.Y, w: all, h: f.H, cut: &[4]float32{f.X, f.Y, f.W, f.H}})
		}
	}
	if len(pieces) == 0 && clipRefOf(b) == nil {
		return func() {}
	}
	l, s := pt.t.List, b.Style
	var masks []render.Image
	clips, op := 0, float32(1)
	push := func(im render.Image, ok bool) {
		if !ok {
			op = 0
			return
		}
		masks = append(masks, im)
		l.PushClip(render.Clip{Rect: im.Rect})
		clips++
	}
	ly := l.BeginLayer(render.Rect{})
	mark := l.Mark()
	pt.frame(b, func() {
		if c := clipRefOf(b); c != nil && !part && (s.ClipShape != nil || len(s.ClipPath) > 0) {
			// (its reference box is its first line's)
			k := pt.t.Scale
			at := pt.dev(c.X, c.Y, 0, 0)
			if x, y, w, h, r, ok := clipRect(c); ok {
				l.PushClip(render.Clip{Rect: render.Rect{X: at.X + x*k, Y: at.Y + y*k, W: w * k, H: h * k}, Radius: r * k})
				clips++
			} else if cl, _ := svgClip(c); cl != nil || s.ClipShape != nil {
				push(pt.shapeMask(c, at.X, at.Y, k))
			}
		}
		if len(s.Mask) > 0 && len(pieces) > 0 && (part || !isPiece(b)) {
			push(pt.mixedMask(b, pieces))
		}
	})
	return func() {
		for range clips {
			l.PopClip()
		}
		rect := l.Bounds(mark)
		if rect.Empty() {
			l.EndLayer(ly, op)
			return
		}
		l.Layers[ly].Rect, l.Layers[ly].Mask = rect, masks
		l.EndLayer(ly, op)
	}
}

// tiled adds to cov (w×h) the alpha, or luminance, of a picture whose one
// tile is at tile, repeated as said, inside clip.
func tiled(cov []float32, w, h int, src *render.ImageSource, clip, tile render.Rect, rx, ry, lum bool) {
	if src.W <= 0 || src.H <= 0 || len(src.Pix) < 4*src.W*src.H || tile.W <= 0 || tile.H <= 0 {
		return
	}
	// along is, for each pixel of an axis: how much of it is covered, and
	// the two of the picture's it's between and how far it is to the
	// second.
	type spot struct {
		on   float32
		a, b int
		f    float32
	}
	along := func(n int, c0, cl, t0, tl float32, repeat bool, of int) []spot {
		if !repeat {
			e := min(c0+cl, t0+tl)
			c0 = max(c0, t0)
			cl = e - c0
		}
		out := make([]spot, n)
		for i := range out {
			lo, hi := max(float32(i), c0), min(float32(i+1), c0+cl)
			if hi <= lo {
				continue
			}
			u := (float64((lo+hi)/2) - float64(t0)) / float64(tl)
			if repeat {
				u -= math.Floor(u)
			}
			p := u*float64(of) - 0.5
			a := math.Floor(p)
			s := spot{on: hi - lo, a: int(a), b: int(a) + 1, f: float32(p - a)}
			if repeat {
				s.a, s.b = (s.a+of)%of, s.b%of
			} else {
				s.a, s.b = min(max(s.a, 0), of-1), min(max(s.b, 0), of-1)
			}
			out[i] = s
		}
		return out
	}
	val := func(x, y int) float32 {
		p := src.Pix[4*(y*src.W+x):]
		if lum { // (premultiplied: luminance times alpha)
			return (0.2125*float32(p[0]) + 0.7154*float32(p[1]) + 0.0721*float32(p[2])) / 255
		}
		return float32(p[3]) / 255
	}
	xs, ys := along(w, clip.X, clip.W, tile.X, tile.W, rx, src.W), along(h, clip.Y, clip.H, tile.Y, tile.H, ry, src.H)
	for y, sy := range ys {
		if sy.on == 0 {
			continue
		}
		for x, sx := range xs {
			if sx.on == 0 {
				continue
			}
			v := (val(sx.a, sy.a)*(1-sx.f)+val(sx.b, sy.a)*sx.f)*(1-sy.f) + (val(sx.a, sy.b)*(1-sx.f)+val(sx.b, sy.b)*sx.f)*sy.f
			cov[y*w+x] = min(1, cov[y*w+x]+v*sx.on*sy.on)
		}
	}
}

// svgMask is the page's <mask> id as it masks a bw×bh box of b (in CSS
// pixels, before zoom), and it as text; nil if there's none.
func svgMask(b *Box, id string, bw, bh float32) (*svg.Mask, string) {
	if b.Node == nil || b.Node.Doc() == nil {
		return nil, ""
	}
	in := svgWhole(b.Node, `mask="url(#`+id+`)"`)
	if in == "" {
		return nil, ""
	}
	z := float64(b.Style.EffectiveZoom())
	w, h := float64(bw)/z, float64(bh)/z
	key := fmt.Sprintf("%s %g %g %s", id, w, h, in)
	maskDocs.Lock()
	defer maskDocs.Unlock()
	m, ok := maskDocs.of[key]
	if !ok {
		if d, err := svg.Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink">` + in + `</svg>`)); err == nil {
			m = d.MaskOf(id, w, h)
		}
		if maskDocs.of == nil || len(maskDocs.of) >= 64 {
			maskDocs.of = map[string]*svg.Mask{}
		}
		maskDocs.of[key] = m
	}
	return m, key
}

// maskDocs are the last <mask>s worked out.
var maskDocs struct {
	sync.Mutex
	of map[string]*svg.Mask
}
