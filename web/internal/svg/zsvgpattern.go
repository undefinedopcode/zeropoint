package svg

import (
	"fmt"
	"math"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// Patterns (zeropoint): fill="url(#p)" (or stroke) paints a <pattern>'s
// tile over and over: x, y, width and height (patternUnits: fractions of
// the shape's bounding box by default, or user space), its content in
// user space, the box's units (patternContentUnits) or its view box's,
// all through patternTransform; its attributes and content those of the
// pattern its href names if it hasn't its own. The tile is drawn once at
// the size it's shown in device pixels (its content cut to it), then
// sampled, wrapping.

// patTile is a pattern's tile drawn: its pixels, and the transform from
// them to the user space of the shape it paints.
type patTile struct {
	pix  []float32
	w, h int
	m    icon.Affine
}

// patContent is the pattern of a pattern's href chain with content.
func (r *renderer) patContent(p *node) *node {
	for seen := 0; p != nil && seen < 8; seen++ {
		for _, k := range p.kids {
			if k.name != "#text" {
				return p
			}
		}
		p = r.d.ids[strings.TrimPrefix(p.attr["href"], "#")]
	}
	return nil
}

// patternTile is a pattern's tile for a shape with outline segs drawn
// through m, or nil if it paints nothing.
func (r *renderer) patternTile(p *node, segs []icon.Seg, m icon.Affine) *patTile {
	attr := func(k, def string) string {
		if v, ok := r.gattr(p, k); ok && strings.TrimSpace(v) != "" {
			return v
		}
		return def
	}
	var box [4]float64
	obb := attr("patternUnits", "") != "userSpaceOnUse"
	cobb := attr("patternContentUnits", "") == "objectBoundingBox"
	if obb || cobb {
		x0, y0, x1, y1 := bbox(segs)
		if x1-x0 <= 0 || y1-y0 <= 0 {
			return nil
		}
		box = [4]float64{x0, y0, x1, y1}
	}
	reg := r.unitRect(map[string]string{"x": attr("x", "0"), "y": attr("y", "0"), "width": attr("width", "0"), "height": attr("height", "0")},
		box, obb, [4]string{"0", "0", "0", "0"})
	if reg[2] <= 0 || reg[3] <= 0 {
		return nil
	}
	pt := icon.Identity
	if t, ok := r.gattr(p, "patternTransform"); ok {
		pt = parseTransform(t)
	}
	// The tile's space: its origin at x, y.
	tm := m.Mul(pt).Mul(icon.Affine{1, 0, 0, 1, reg[0], reg[1]})
	kx, ky := math.Hypot(tm[0], tm[1]), math.Hypot(tm[2], tm[3])
	tw, th := int(math.Ceil(reg[2]*kx-1e-6)), int(math.Ceil(reg[3]*ky-1e-6))
	if tw <= 0 || th <= 0 || tm.Scale() <= 0 {
		return nil
	}
	if tw*th > 2048*2048 {
		f := math.Sqrt(float64(2048*2048) / float64(tw*th))
		tw, th = max(1, int(float64(tw)*f)), max(1, int(float64(th)*f))
	}
	// From the tile's space to its pixels.
	sx, sy := float64(tw)/reg[2], float64(th)/reg[3]
	key := fmt.Sprintf("%p %d %d %g %g %v %v", p, tw, th, sx, sy, box, reg)
	t := &patTile{w: tw, h: th, m: pt.Mul(icon.Affine{1 / sx, 0, 0, 1 / sy, reg[0], reg[1]})}
	if cached, ok := r.tiles[key]; ok {
		t.pix = cached
		return t
	}
	cm := icon.Affine{sx, 0, 0, sy, 0, 0}
	if vb := numbers(attr("viewBox", "")); len(vb) == 4 && vb[2] > 0 && vb[3] > 0 {
		cm = cm.Mul(aspectXform(attr("preserveAspectRatio", ""), [4]float64(vb), 0, 0, reg[2], reg[3]))
	} else if cobb {
		cm = cm.Mul(icon.Affine{box[2] - box[0], 0, 0, box[3] - box[1], 0, 0})
	}
	content := r.patContent(p)
	c := icon.NewCanvas(tw, th)
	if content != nil && !r.used[content] {
		r.used[content] = true
		tr := &renderer{d: r.d, c: c, vp: r.vp, used: r.used, ctx: r.ctx, tiles: r.tiles}
		if vb := numbers(attr("viewBox", "")); len(vb) == 4 && vb[2] > 0 && vb[3] > 0 {
			tr.vp = [2]float64{vb[2], vb[3]}
		}
		tr.children(content, cm, r.stateAt(content))
		delete(r.used, content)
	}
	if r.tiles == nil {
		r.tiles = map[string][]float32{}
	}
	r.tiles[key] = c.Pix
	t.pix = c.Pix
	return t
}

// at is the tile's colour at a device pixel (m: the shape's user space
// to the device), its opacity op: sampled smoothly, wrapping.
func (t *patTile) at(m icon.Affine, op float64) func(x, y float64) icon.RGBA {
	inv := m.Mul(t.m).Invert()
	o := float32(op)
	wrap := func(i, n int) int {
		if i %= n; i < 0 {
			i += n
		}
		return i
	}
	return func(x, y float64) icon.RGBA {
		q := inv.Apply(icon.Point{X: x, Y: y})
		fx, fy := q.X-0.5, q.Y-0.5
		i0, j0 := int(math.Floor(fx)), int(math.Floor(fy))
		tx, ty := float32(fx-math.Floor(fx)), float32(fy-math.Floor(fy))
		i1, j1 := wrap(i0+1, t.w), wrap(j0+1, t.h)
		i0, j0 = wrap(i0, t.w), wrap(j0, t.h)
		p00, p10 := t.pix[4*(j0*t.w+i0):], t.pix[4*(j0*t.w+i1):]
		p01, p11 := t.pix[4*(j1*t.w+i0):], t.pix[4*(j1*t.w+i1):]
		var c [4]float32
		for k := range 4 {
			top := p00[k] + (p10[k]-p00[k])*tx
			bot := p01[k] + (p11[k]-p01[k])*tx
			c[k] = (top + (bot-top)*ty) * o
		}
		return icon.RGBA{R: c[0], G: c[1], B: c[2], A: c[3]}
	}
}
