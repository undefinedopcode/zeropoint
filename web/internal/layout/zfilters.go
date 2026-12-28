package layout

import (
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

// backdrop draws what's behind b through its backdrop-filter (op: b's
// opacity, k: the scale, at: b's place on the target).
func (pt *painter) backdrop(b *Box, op float32) {
	fs := b.Style.Backdrops
	if len(fs) == 0 || op <= 0 {
		return
	}
	var bd render.Backdrop
	one := false
	for i, p := range filterPasses(fs) {
		if p.url != "" {
			continue // (not of what's behind, yet)
		}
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
		bd.Rect = render.Rect{X: t.X + (b.X+pt.dx)*k, Y: t.Y + (b.Y+pt.dy)*k, W: b.W * k, H: b.H * k}
		for i, r := range cornersOf(b, b.W, b.H).radii() {
			bd.Radii[i] = r * k
		}
		bd.Sigma *= k
		bd.Opacity, bd.Within = op, true
		t.List.AddBackdrop(bd)
	})
}
