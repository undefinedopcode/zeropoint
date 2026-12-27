package svg

import (
	"math"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

type gstop struct {
	off float64
	c   icon.RGBA
}

// gattr is a gradient attribute, from it or the gradient it inherits
// from (href).
func (r *renderer) gattr(g *node, name string) (string, bool) {
	for seen := 0; g != nil && seen < 8; seen++ {
		if v, ok := g.attr[name]; ok {
			return v, true
		}
		g = r.d.ids[strings.TrimPrefix(g.attr["href"], "#")]
	}
	return "", false
}

// stops are a gradient's stops (its own, or those of the gradient it
// inherits from).
func (r *renderer) stops(g *node, op float64) []gstop {
	for seen := 0; g != nil && seen < 8; seen++ {
		var out []gstop
		var last style.Color
		for _, k := range g.kids {
			if k.name != "stop" {
				continue
			}
			p := r.props(k)
			off := opacity(p["offset"])
			if len(out) > 0 {
				off = math.Max(off, out[len(out)-1].off)
			}
			c := style.Color{A: 1}
			if v, ok := p["stop-color"]; ok {
				if cc, ok := style.ParseColor(v); ok {
					c = cc
				}
			}
			a := 1.0
			if v, ok := p["stop-opacity"]; ok {
				a = opacity(v)
			}
			// Colours are blended as they are, not premultiplied: between
			// two of different opacity, by steps.
			c = style.Color{R: c.R, G: c.G, B: c.B, A: c.A * float32(a)}
			if n := len(out); n > 0 && last.A != c.A && (last.R != c.R || last.G != c.G || last.B != c.B) && off > out[n-1].off {
				const steps = 16
				p := out[n-1].off
				for i := 1; i < steps; i++ {
					t := float32(i) / steps
					mix := func(a, b float32) float32 { return a + (b-a)*t }
					out = append(out, gstop{p + float64(t)*(off-p), premul(style.Color{R: mix(last.R, c.R), G: mix(last.G, c.G), B: mix(last.B, c.B), A: mix(last.A, c.A)}, op)})
				}
			}
			last = c
			out = append(out, gstop{off, premul(c, op)})
		}
		if len(out) > 0 {
			return out
		}
		g = r.d.ids[strings.TrimPrefix(g.attr["href"], "#")]
	}
	return nil
}

// gradient is a gradient's colour at each canvas pixel, for a shape with
// outline segs drawn through m (nil if it draws nothing).
func (r *renderer) gradient(g *node, segs []icon.Seg, m icon.Affine, op float64) func(x, y float64) icon.RGBA {
	stops := r.stops(g, op)
	if len(stops) == 0 {
		return nil
	}
	if len(stops) == 1 {
		c := stops[0].c
		return func(float64, float64) icon.RGBA { return c }
	}
	units, _ := r.gattr(g, "gradientUnits")
	user := units == "userSpaceOnUse"
	full := m
	if !user {
		x0, y0, x1, y1 := bbox(segs)
		if x1-x0 <= 0 || y1-y0 <= 0 {
			return nil
		}
		full = full.Mul(icon.Affine{x1 - x0, 0, 0, y1 - y0, x0, y0})
	}
	if t, ok := r.gattr(g, "gradientTransform"); ok {
		full = full.Mul(parseTransform(t))
	}
	inv := full.Invert()
	get := func(name, def string, base float64) float64 {
		v, ok := r.gattr(g, name)
		if !ok {
			v = def
		}
		if !user {
			// Fractions of the box (percentages too).
			if strings.HasSuffix(strings.TrimSpace(v), "%") {
				return num(strings.TrimSuffix(strings.TrimSpace(v), "%")) / 100
			}
			return num(v)
		}
		return r.length(v, base)
	}
	spread, _ := r.gattr(g, "spreadMethod")
	w, h := r.vp[0], r.vp[1]
	var param func(p icon.Point) float64
	if g.name == "linearGradient" || r.baseKind(g) == "linearGradient" {
		x1, y1 := get("x1", "0%", w), get("y1", "0%", h)
		x2, y2 := get("x2", "100%", w), get("y2", "0%", h)
		dx, dy := x2-x1, y2-y1
		l2 := dx*dx + dy*dy
		if l2 == 0 {
			c := stops[len(stops)-1].c
			return func(float64, float64) icon.RGBA { return c }
		}
		param = func(p icon.Point) float64 { return ((p.X-x1)*dx + (p.Y-y1)*dy) / l2 }
	} else {
		diag := math.Hypot(w, h) / math.Sqrt2
		cx, cy := get("cx", "50%", w), get("cy", "50%", h)
		rad := get("r", "50%", diag)
		fx, fy := cx, cy
		if _, ok := r.gattr(g, "fx"); ok {
			fx = get("fx", "50%", w)
		}
		if _, ok := r.gattr(g, "fy"); ok {
			fy = get("fy", "50%", h)
		}
		if rad <= 0 {
			c := stops[len(stops)-1].c
			return func(float64, float64) icon.RGBA { return c }
		}
		param = func(p icon.Point) float64 {
			if fx == cx && fy == cy {
				return math.Hypot(p.X-cx, p.Y-cy) / rad
			}
			// The circle through p of the family from the focus (radius
			// 0) to the end circle: |p - f - t(c - f)| = t r.
			ex, ey := cx-fx, cy-fy
			px, py := p.X-fx, p.Y-fy
			a := ex*ex + ey*ey - rad*rad
			b := px*ex + py*ey
			c := px*px + py*py
			if math.Abs(a) < 1e-9 {
				if b == 0 {
					return 0
				}
				return c / (2 * b)
			}
			disc := b*b - a*c
			if disc < 0 {
				return 1
			}
			return (b - math.Sqrt(disc)) / a
		}
	}
	return func(x, y float64) icon.RGBA {
		t := param(inv.Apply(icon.Point{X: x, Y: y}))
		switch spread {
		case "repeat":
			t -= math.Floor(t)
		case "reflect":
			t = math.Mod(math.Abs(t), 2)
			if t > 1 {
				t = 2 - t
			}
		}
		return at(stops, t)
	}
}

func (r *renderer) baseKind(g *node) string {
	for seen := 0; g != nil && seen < 8; seen++ {
		if g.name == "linearGradient" || g.name == "radialGradient" {
			return g.name
		}
		g = r.d.ids[strings.TrimPrefix(g.attr["href"], "#")]
	}
	return ""
}

// at is the colour at t along the stops (padded past the ends).
func at(stops []gstop, t float64) icon.RGBA {
	if t <= stops[0].off {
		return stops[0].c
	}
	for i := 1; i < len(stops); i++ {
		a, b := stops[i-1], stops[i]
		if t <= b.off {
			if b.off <= a.off {
				return b.c
			}
			u := float32((t - a.off) / (b.off - a.off))
			return icon.RGBA{R: a.c.R + (b.c.R-a.c.R)*u, G: a.c.G + (b.c.G-a.c.G)*u,
				B: a.c.B + (b.c.B-a.c.B)*u, A: a.c.A + (b.c.A-a.c.A)*u}
		}
	}
	return stops[len(stops)-1].c
}

// bbox is the box round a path's points (control points included: near
// enough for gradients' boxes).
func bbox(segs []icon.Seg) (x0, y0, x1, y1 float64) {
	x0, y0 = math.Inf(1), math.Inf(1)
	x1, y1 = math.Inf(-1), math.Inf(-1)
	for _, s := range segs {
		n := 1
		if s.Op == icon.CubeTo {
			n = 3
		} else if s.Op == icon.Close {
			n = 0
		}
		for _, p := range s.P[:n] {
			x0, y0, x1, y1 = math.Min(x0, p.X), math.Min(y0, p.Y), math.Max(x1, p.X), math.Max(y1, p.Y)
		}
	}
	return
}
