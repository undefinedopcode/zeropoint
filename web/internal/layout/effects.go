package layout

import (
	"math"

	"github.com/undefinedopcode/zeropoint/internal/icon"
	"github.com/undefinedopcode/zeropoint/internal/render"
)

// Effects: a stacking context's opacity, filters, transform and
// clip-path. Opacity, filters and transforms other than translations
// draw the context into a layer, composited with them; translations just
// move it (frame adds them in), and clip-path inset() clips it.

// transformOf is b's transform as a map of the document (about its
// transform origin), and whether it moves without turning or scaling
// (then tx, ty are how far). ok is false if it has none.
func transformOf(b *Box) (m icon.Affine, translate bool, ok bool) {
	s := b.Style
	if s == nil || len(s.Transforms) == 0 || b.Kind == Inline || b.Kind == Text {
		return icon.Identity, false, false
	}
	ox := float64(b.X + s.TransformOriginX.Resolve(b.W))
	oy := float64(b.Y + s.TransformOriginY.Resolve(b.H))
	m = icon.Affine{1, 0, 0, 1, ox, oy}
	for _, f := range s.Transforms {
		var t icon.Affine
		switch f.Name {
		case "translate":
			t = icon.Affine{1, 0, 0, 1, float64(f.L[0].Resolve(b.W)), float64(f.L[1].Resolve(b.H))}
		case "scale":
			t = icon.Affine{f.N[0], 0, 0, f.N[1], 0, 0}
		case "rotate":
			c, sn := math.Cos(f.N[0]), math.Sin(f.N[0])
			t = icon.Affine{c, sn, -sn, c, 0, 0}
		case "skew":
			t = icon.Affine{1, math.Tan(f.N[1]), math.Tan(f.N[0]), 1, 0, 0}
		case "matrix":
			t = icon.Affine{f.N[0], f.N[1], f.N[2], f.N[3], f.N[4], f.N[5]}
		default:
			continue
		}
		m = m.Mul(t)
	}
	m = m.Mul(icon.Affine{1, 0, 0, 1, -ox, -oy})
	translate = math.Abs(m[0]-1) < 1e-9 && math.Abs(m[1]) < 1e-9 && math.Abs(m[2]) < 1e-9 && math.Abs(m[3]-1) < 1e-9
	return m, translate, true
}

// shift is how far a translating transform moves b.
func shift(b *Box) (dx, dy float32) {
	if m, tr, ok := transformOf(b); ok && tr {
		return float32(m[4]), float32(m[5])
	}
	return 0, 0
}

// effects starts b's effects, returning what ends them.
func (pt *painter) effects(b *Box) func() {
	none := func() {}
	if pt.hit != nil || b == pt.pg.Root || b.Style == nil || b.Kind == Inline || b.Kind == Text {
		return none
	}
	s := b.Style
	op := s.Opacity
	sat, bright, blur := float32(1), float32(1), float32(0)
	for _, f := range s.Filters {
		a := float32(f.Amount)
		switch f.Name {
		case "grayscale":
			sat *= 1 - max(0, min(1, a))
		case "saturate":
			sat *= max(0, a)
		case "brightness":
			bright *= max(0, a)
		case "opacity":
			op *= max(0, min(1, a))
		case "blur":
			blur = max(blur, a)
		}
	}
	m, translate, hasXf := transformOf(b)
	turn := hasXf && !translate
	clip := s.ClipInset
	var masks []render.Image
	var maskArea render.Rect
	if len(s.Mask) > 0 {
		pt.frame(b, func() { masks, maskArea = pt.masks(b) })
		if masks == nil {
			op = 0 // its mask isn't here yet (or never will be): nothing shows
		}
	}
	if op >= 1 && sat == 1 && bright == 1 && blur == 0 && !turn && clip == nil && len(s.Mask) == 0 {
		return none
	}
	if op <= 0 {
		// Nothing shows; skip drawing it (a layer at opacity 0 is dropped).
	}
	l := pt.t.List
	k := pt.t.Scale
	// Where b is: the offsets and clips frame gives it.
	var fdx, fdy float32
	var fclip render.Clip
	pt.frame(b, func() {
		fdx, fdy, fclip = pt.dx, pt.dy, l.Clip()
	})
	clips := 0
	if clip != nil {
		x := b.X + clip.Inset[3].Resolve(b.W)
		y := b.Y + clip.Inset[0].Resolve(b.H)
		w := b.W - clip.Inset[1].Resolve(b.W) - clip.Inset[3].Resolve(b.W)
		h := b.H - clip.Inset[0].Resolve(b.H) - clip.Inset[2].Resolve(b.H)
		r := float32(0)
		for _, cr := range clip.Radius {
			r = max(r, cr[0].Resolve(w))
		}
		t := pt.t
		dr := render.Rect{X: t.X + (x+fdx)*k, Y: t.Y + (y+fdy)*k, W: max(0, w) * k, H: max(0, h) * k}
		l.PushClip(render.Clip{Rect: dr, Radius: r * k})
		clips++
	}
	needLayer := op < 1 || sat != 1 || bright != 1 || blur > 0 || turn || len(s.Mask) > 0
	if !needLayer {
		return func() {
			for range clips {
				l.PopClip()
			}
		}
	}
	mark := l.Mark()
	ly := l.BeginLayer(render.Rect{})
	var dxf [6]float32
	if turn {
		t := pt.t
		dev := icon.Affine{float64(k), 0, 0, float64(k), float64(t.X + fdx*k), float64(t.Y + fdy*k)}
		dm := dev.Mul(m).Mul(dev.Invert())
		for i := range 6 {
			dxf[i] = float32(dm[i])
		}
		// What's in it is clipped where it's composited, not before (as
		// far as the view and a screen round it).
		v := render.Rect{X: t.X - pt.vw*k, Y: t.Y - pt.vh*k, W: 3 * pt.vw * k, H: 3 * pt.vh * k}
		l.ResetClip(render.Clip{Rect: v})
		clips++
	}
	if masks != nil {
		// Nothing shows outside the mask's images.
		l.PushClip(render.Clip{Rect: maskArea})
		clips++
	}
	return func() {
		for range clips {
			l.PopClip()
		}
		rect := l.Bounds(mark)
		if rect.Empty() {
			l.EndLayer(ly, op)
			return
		}
		pad := float32(0)
		if blur > 0 {
			pad = float32(math.Ceil(float64(3 * blur * k)))
		}
		if turn {
			pad += 2 // transparent round it, so its edges are smoothed as it turns
		}
		rect = render.Rect{X: rect.X - pad, Y: rect.Y - pad, W: rect.W + 2*pad, H: rect.H + 2*pad}
		ly2 := &l.Layers[ly]
		ly2.Rect, ly2.Saturation, ly2.Brightness, ly2.Blur = rect, sat, bright, blur*k
		if turn {
			ly2.Transform, ly2.Clip = dxf, fclip
		}
		ly2.Mask = masks
		l.EndLayer(ly, op)
	}
}

// masks are b's mask images, in device pixels, and the box round them
// (nil if one isn't loaded, or can't be, or none falls in its box).
func (pt *painter) masks(b *Box) ([]render.Image, render.Rect) {
	var out []render.Image
	var area render.Rect
	for i := range b.Style.Mask {
		l := &b.Style.Mask[i]
		if l.Image.URL == "" && l.Image.Grad == nil {
			continue
		}
		if l.Image.URL != "" && pt.images == nil {
			return nil, area
		}
		ox, oy, ow, oh := edgeBox(b, b.X, b.Y, b.W, b.H, l.Origin)
		im, _, _, _, _, ok := pt.bgImage(l, ox, oy, ow, oh, b.X, b.Y, b.W, b.H)
		if !ok {
			if l.Image.URL != "" {
				if _, _, known := pt.images.Natural(l.Image.URL); !known {
					return nil, area
				}
			}
			continue // nothing of it in the box
		}
		im.Opacity, im.Clip = 1, render.NoClip
		out = append(out, im)
		if area.Empty() {
			area = im.Rect
		} else {
			x0, y0 := min(area.X, im.Rect.X), min(area.Y, im.Rect.Y)
			x1, y1 := max(area.X+area.W, im.Rect.X+im.Rect.W), max(area.Y+area.H, im.Rect.Y+im.Rect.H)
			area = render.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
		}
	}
	return out, area // none: masked by nothing, nothing shows
}
