package layout

import (
	"fmt"
	"math"

	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/canvas2d"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Filters (zeropoint): an element's filter functions are applied in turn
// to what it draws, as layers one in another, as few as do the same.

// filterPass is what one layer does: blur, then colors, then opacity;
// then the shadow of that goes under it.
type filterPass struct {
	blur   float32
	colors render.ColorMatrix
	op     float32
	shadow render.LayerShadow // (its lengths in CSS pixels)
	// url is an SVG filter's, which is all the pass is (svg: found).
	url string
	svg *urlPass
}

// spreads says whether what's drawn reaches past what's in the pass.
func (p *filterPass) spreads() bool { return p.blur > 0 || p.shadow.Color.A > 0 || p.url != "" }

// filterPasses are the layers for a filter list, the innermost first.
func filterPasses(fs []style.FilterFn) []filterPass {
	var out []filterPass
	last := func() *filterPass {
		if n := len(out); n > 0 && out[n-1].shadow.Color.A == 0 && out[n-1].url == "" {
			return &out[n-1]
		}
		out = append(out, filterPass{op: 1})
		return &out[len(out)-1]
	}
	for _, f := range fs {
		switch f.Name {
		case "url":
			out = append(out, filterPass{op: 1, url: f.URL})
		case "blur":
			if f.Amount <= 0 {
				continue
			}
			p := last()
			if p.blur > 0 || p.colors != (render.ColorMatrix{}) || p.op < 1 {
				out = append(out, filterPass{op: 1})
				p = &out[len(out)-1]
			}
			p.blur = float32(f.Amount)
		case "opacity":
			if a := float32(max(0, min(1, f.Amount))); a < 1 {
				last().op *= a
			}
		case "drop-shadow":
			w := f.Shadow
			if w.Color.A <= 0 {
				continue
			}
			p := last()
			if p.blur > 0 {
				out = append(out, filterPass{op: 1})
				p = &out[len(out)-1]
			}
			p.shadow = render.LayerShadow{X: w.X, Y: w.Y, Sigma: w.Blur, Color: rc(w.Color)}
		default:
			m, ok := canvas2d.ColorMatrix(f.Name, f.Amount)
			if !ok {
				continue
			}
			c := render.ColorMatrix{18: 1}
			for i := range 3 {
				copy(c[i*5:], m[i*4:i*4+3])
				c[i*5+4] = m[i*4+3]
			}
			p := last()
			if p.colors != (render.ColorMatrix{}) {
				if !within1(&p.colors) { // (what it makes is cut to 0 and 1 first)
					out = append(out, filterPass{op: 1})
					p = &out[len(out)-1]
				} else {
					c = matrixMul(&c, &p.colors)
				}
			}
			p.colors = c
		}
	}
	return out
}

// within1 says whether m makes no colour outside 0 and 1.
func within1(m *render.ColorMatrix) bool {
	for i := 0; i < 20; i += 5 {
		lo, hi := m[i+4], m[i+4]
		for _, v := range m[i : i+4] {
			lo, hi = lo+min(0, v), hi+max(0, v)
		}
		if lo < -0.001 || hi > 1.001 {
			return false
		}
	}
	return true
}

// matrixMul is b, then a.
func matrixMul(a, b *render.ColorMatrix) (m render.ColorMatrix) {
	for i := range 4 {
		for j := range 5 {
			for k := range 4 {
				m[i*5+j] += a[i*5+k] * b[k*5+j]
			}
		}
		m[i*5+4] += a[i*5+4]
	}
	return m
}

// simple says whether one layer that's also clipped, masked or faded does
// all of passes.
func simple(ps []filterPass) bool { return len(ps) == 0 || len(ps) == 1 && !ps[0].spreads() }

// filtered starts drawing b through passes, till what it returns is
// called: what comes of them is clipped to clip, what b's in's.
func (pt *painter) filtered(b *Box, ps []filterPass, clip render.Clip) func() {
	l, k := pt.t.List, pt.t.Scale
	room := float32(0)
	for i := range ps {
		p := &ps[i]
		if p.svg != nil {
			room += p.svg.by*k + 1
		}
		room += 3*(p.blur+p.shadow.Sigma)*k + max(p.shadow.X, -p.shadow.X, p.shadow.Y, -p.shadow.Y)*k
	}
	// What a blur or a shadow brings into view is drawn, and the result
	// clipped, not what goes into it.
	apart, cull := pt.apart, pt.cull
	if room > 0 {
		pt.apart = b
		c := [4]float32{0, 0, pt.vw, pt.vh}
		if cull != nil {
			c = *cull
		}
		by := room / k
		pt.cull = &[4]float32{c[0] - by, c[1] - by, c[2] + by, c[3] + by}
		r := clip.Rect
		l.ResetClip(render.Clip{Rect: render.Rect{X: r.X - room, Y: r.Y - room, W: r.W + 2*room, H: r.H + 2*room}})
	}
	marks, lys := make([]render.Mark, len(ps)), make([]int, len(ps))
	for i := len(ps) - 1; i >= 0; i-- {
		marks[i], lys[i] = l.Mark(), l.BeginLayer(render.Rect{})
	}
	return func() {
		if room > 0 {
			pt.apart, pt.cull = apart, cull
			l.PopClip()
		}
		for i := range ps {
			p, y := &ps[i], &l.Layers[lys[i]]
			if p.svg != nil {
				p.svg.layer(y, k, pt.t.X, pt.t.Y, clip.Rect.Intersect(render.Rect{X: pt.t.X - pt.vw*k, Y: pt.t.Y - pt.vh*k, W: 3 * pt.vw * k, H: 3 * pt.vh * k}))
				if y.Filter == nil {
					p.op = 0 // (its region's empty, or out of view)
				}
				if i == len(ps)-1 && clip != render.NoClip {
					y.Transform, y.Clip = [6]float32{0: 1, 3: 1}, clip
				}
			} else if rect := l.Bounds(marks[i]); !rect.Empty() {
				y.Blur, y.Colors, y.Shadow = p.blur*k, p.colors, p.shadow
				y.Shadow.X, y.Shadow.Y, y.Shadow.Sigma = p.shadow.X*k, p.shadow.Y*k, p.shadow.Sigma*k
				pad := func(by float32) float32 {
					return float32(math.Ceil(float64(3*(y.Blur+y.Shadow.Sigma) + max(0, by))))
				}
				x, t, r, b := pad(-y.Shadow.X), pad(-y.Shadow.Y), pad(y.Shadow.X), pad(y.Shadow.Y)
				y.Rect = render.Rect{X: rect.X - x, Y: rect.Y - t, W: rect.W + x + r, H: rect.H + t + b}
				if room > 0 && i == len(ps)-1 && clip != render.NoClip {
					y.Transform, y.Clip = [6]float32{0: 1, 3: 1}, clip
				}
			}
			l.EndLayer(lys[i], p.op)
		}
	}
}

// placing is where an element's effects put it: turned (xf and persp, a
// layer's Transform and Persp, or none), in clip (of what it's in), what
// clips it of its own (clips), and its masks.
type placing struct {
	xf    [6]float32
	persp [3]float32
	clip  render.Clip
	clips []render.Clip
	masks []render.Image
	up    int // how many layers of its own it's in already
}

// backdropLayers is backdrop for a box that's turned or masked, or whose
// backdrop goes through an SVG filter: what's behind it is copied, goes
// through the filters, and is kept where the box, turned, is.
func (pt *painter) backdropLayers(b *Box, op float32, at placing) {
	l, t := pt.t.List, pt.t
	k := t.Scale
	if l.Vector || op <= 0 {
		return // (a printed page has nothing to copy)
	}
	passes := pt.resolveBehind(b, filterPasses(b.Style.Backdrops))
	if len(passes) == 0 {
		return
	}
	var r render.Rect
	bx, by, bw, bh := refBox(b)
	pt.frame(b, func() { r = render.Rect{X: t.X + (bx+pt.dx)*k, Y: t.Y + (by+pt.dy)*k, W: bw * k, H: bh * k} })
	shape := render.Layer{Rect: r, Transform: at.xf, Persp: at.persp}
	area := shape.Transformed()
	seen := [4]float32{0, 0, pt.vw, pt.vh}
	if pt.cull != nil {
		seen = *pt.cull
	}
	view := render.Rect{X: t.X + seen[0]*k, Y: t.Y + seen[1]*k, W: (seen[2] - seen[0]) * k, H: (seen[3] - seen[1]) * k}
	if area = area.Intersect(at.clip.Rect).Intersect(view); area.Empty() {
		return
	}
	x0, y0 := float32(math.Floor(float64(area.X))), float32(math.Floor(float64(area.Y)))
	area = render.Rect{X: x0, Y: y0, W: float32(math.Ceil(float64(area.X+area.W))) - x0, H: float32(math.Ceil(float64(area.Y+area.H))) - y0}
	out := l.BeginLayer(area)
	in := make([]int, len(passes))
	for i := len(passes) - 1; i >= 0; i-- {
		in[i] = l.BeginLayer(area)
	}
	l.Layers[in[0]].Behind = len(passes) + 1 + at.up
	size := float32(1) // (its lengths are turned with it)
	if at.xf != [6]float32{} {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		x, y, _ := shape.Apply(cx, cy)
		x1, y1, _ := shape.Apply(cx+1, cy)
		x2, y2, _ := shape.Apply(cx, cy+1)
		size = float32(math.Sqrt(math.Abs(float64((x1-x)*(y2-y) - (y1-y)*(x2-x)))))
	}
	for i, p := range passes {
		y := &l.Layers[in[i]]
		y.Blur, y.Colors, y.Mirror = p.blur*k*size, p.colors, true
		if f := p.svg; f != nil {
			g := f.placed(k, t.X, t.Y)
			gx, gy, _ := shape.Apply(float32(g.X), float32(g.Y))
			if at.xf == [6]float32{} {
				gx, gy = float32(g.X), float32(g.Y)
			}
			g.K, g.X, g.Y = g.K*float64(size), float64(gx-area.X), float64(gy-area.Y)
			g.ID = fmt.Sprintf("%s %g %.3f %.3f", f.key, g.K, g.X, g.Y)
			y.Filter = g
		}
		l.EndLayer(in[i], p.op)
	}
	// The box, as it's turned, keeps what's in it.
	keep := l.BeginLayer(area)
	x0, y0 = float32(math.Floor(float64(r.X))), float32(math.Floor(float64(r.Y)))
	box := l.BeginLayer(render.Rect{X: x0, Y: y0, W: float32(math.Ceil(float64(r.X+r.W))) - x0, H: float32(math.Ceil(float64(r.Y+r.H))) - y0})
	l.ResetClip(render.NoClip)
	for _, c := range at.clips {
		l.PushClip(c)
	}
	q := render.Quad{Rect: r, Fill: render.Color{R: 1, G: 1, B: 1, A: 1}, Opacity: 1}
	for i, c := range cornersOf(b, bw, bh).radii() {
		q.Radii[i] = c * k
	}
	l.AddQuad(q)
	for range at.clips {
		l.PopClip()
	}
	l.PopClip()
	l.Layers[box].Transform, l.Layers[box].Persp, l.Layers[box].Mask = at.xf, at.persp, at.masks
	l.EndLayer(box, 1)
	l.Layers[keep].In = true
	l.EndLayer(keep, 1)
	if at.clip != render.NoClip {
		l.Layers[out].Transform, l.Layers[out].Clip = [6]float32{0: 1, 3: 1}, at.clip
	}
	l.EndLayer(out, op)
}

// resolveBehind is resolve for what's behind b: a filter's box is b's
// own.
func (pt *painter) resolveBehind(b *Box, ps []filterPass) []filterPass {
	out := ps[:0:0]
	for _, p := range ps {
		p.shadow = render.LayerShadow{} // (not of what fills the box)
		if p.url != "" {
			if p.svg = pt.urlFilter(b, p.url, true); p.svg == nil {
				continue
			}
		}
		out = append(out, p)
	}
	return out
}

// rootsBackdrop says whether what's behind something in b, for its
// backdrop-filter, stops at b: b fades, filters, masks or mixes, or is
// said to be about to.
func rootsBackdrop(s *style.Style) bool {
	return s.Opacity < 1 || len(s.Filters) > 0 || len(s.Backdrops) > 0 || len(s.Mask) > 0 || s.ClipShape != nil || len(s.ClipPath) > 0 ||
		s.MixBlendMode != "" && s.MixBlendMode != "normal" ||
		willChange(s, "opacity", "filter", "backdrop-filter", "mask", "mask-image", "mask-border", "clip-path", "mix-blend-mode")
}

// hasBackdropIn says whether something in b has a backdrop-filter.
func hasBackdropIn(b *Box) bool {
	if !style.BackdropFilters.Load() {
		return false
	}
	for _, c := range b.Children {
		if c.Style != nil && len(c.Style.Backdrops) > 0 || hasBackdropIn(c) {
			return true
		}
	}
	return false
}

// backdrop draws what's behind b through its backdrop-filter (op: b's
// opacity).
func (pt *painter) backdrop(b *Box, op float32) {
	fs := b.Style.Backdrops
	if len(fs) == 0 || op <= 0 {
		return
	}
	var bd render.Backdrop
	one := false
	for i, p := range filterPasses(fs) {
		if p.shadow.Color.A > 0 {
			p.shadow = render.LayerShadow{} // (not of what fills the box)
		}
		if i == 0 {
			bd.Sigma = p.blur
			bd.Colors, one = p.colors, p.colors != (render.ColorMatrix{})
		} else {
			bd.Sigma = max(bd.Sigma, p.blur)
			if p.colors != (render.ColorMatrix{}) {
				if one {
					p.colors = matrixMul(&p.colors, &bd.Colors)
				}
				bd.Colors, one = p.colors, true
			}
		}
		op *= p.op
	}
	if bd.Sigma <= 0 && !one {
		return
	}
	pt.frame(b, func() {
		t := pt.t
		k := t.Scale
		x, y, w, h := refBox(b)
		bd.Rect = render.Rect{X: t.X + (x+pt.dx)*k, Y: t.Y + (y+pt.dy)*k, W: w * k, H: h * k}
		for i, r := range cornersOf(b, w, h).radii() {
			bd.Radii[i] = r * k
		}
		bd.Sigma *= k
		bd.Opacity, bd.Within = op, true
		t.List.AddBackdrop(bd)
	})
}
