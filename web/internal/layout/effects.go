package layout

import (
	"math"

	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// Effects: a stacking context's opacity, filters, transform and
// clip-path. Opacity, filters and transforms other than translations
// draw the context into a layer, composited with them; translations just
// move it (frame adds them in), and clip-path inset() clips it.

// transformOf is b's transform as a map of the document (about its
// transform origin, and seen in its parent's perspective), and whether
// it moves without turning or scaling (then tx, ty are how far). ok is
// false if it has none.
//
// In a parent that preserves 3D, b turns in its parent's 3D space: the
// map is what's left of that once the parent's own (flattened) map,
// which its layer draws b's through, is undone.
func transformOf(b *Box) (m homog, translate bool, ok bool) {
	s := b.Style
	if s == nil || len(s.Transforms) == 0 || b.Kind == Inline || b.Kind == Text {
		return identityH, false, false
	}
	m4, _ := space3D(b)
	m = flatten(m4)
	if p := parentElement(b); p != nil && p.Style != nil && p.Style.Preserve3D {
		if pm, ok := space3D(p); ok {
			if pf := flatten(pm); pf != identityH {
				m = pf.inv().mul(m).norm()
			}
		}
	}
	translate = m.affine() && math.Abs(m[0]-1) < 1e-9 && math.Abs(m[3]) < 1e-9 && math.Abs(m[1]) < 1e-9 && math.Abs(m[4]-1) < 1e-9
	return m, translate, true
}

// space3D is b's transform in its 3D rendering context: its own (about
// its origin), in its parent's perspective, after its parent's if that
// preserves 3D (ok: any of them is there).
func space3D(b *Box) (style.Mat4, bool) {
	s := b.Style
	if s == nil || b.Kind == Inline || b.Kind == Text {
		return style.Identity4, false
	}
	m4, ok := style.Identity4, false
	if len(s.Transforms) > 0 {
		// The reference box: the border box (view-box, for HTML), or the
		// content box.
		x, y, w, h := b.X, b.Y, b.W, b.H
		if s.TransformBox == "content-box" {
			x, y = x+b.B[3]+b.P[3], y+b.B[0]+b.P[0]
			w, h = w-b.B[1]-b.B[3]-b.P[1]-b.P[3], h-b.B[0]-b.B[2]-b.P[0]-b.P[2]
		}
		ox := float64(x + s.TransformOriginX.Resolve(w))
		oy := float64(y + s.TransformOriginY.Resolve(h))
		oz := float64(s.TransformOriginZ)
		m4 = style.Translate4(ox, oy, oz).Mul(style.Matrix4(s.Transforms, w, h)).Mul(style.Translate4(-ox, -oy, -oz))
		ok = true
	}
	p := parentElement(b)
	if p == nil || p.Style == nil {
		return m4, ok
	}
	if p.Style.Perspective > 0 && ok {
		px, py := float64(p.X+p.W/2), float64(p.Y+p.H/2)
		if o := p.Style.PerspectiveOrigin; o != nil {
			px, py = float64(p.X+o[0].Resolve(p.W)), float64(p.Y+o[1].Resolve(p.H))
		}
		m4 = style.Translate4(px, py, 0).Mul(style.Perspective4(float64(p.Style.Perspective))).Mul(style.Translate4(-px, -py, 0)).Mul(m4)
	}
	if p.Style.Preserve3D {
		if pm, pok := space3D(p); pok {
			m4, ok = pm.Mul(m4), true
		}
	}
	return m4, ok
}

// parentElement is the box of b's parent element (past anonymous boxes).
func parentElement(b *Box) *Box {
	p := b.Parent
	for p != nil && p.Anonymous {
		p = p.Parent
	}
	return p
}

// facesAway says whether b, turned in its 3D rendering context, shows
// its back.
func facesAway(b *Box) bool {
	m4, ok := space3D(b)
	if !ok {
		return false
	}
	m := flatten(m4)
	// Which way round three points about its middle go once mapped.
	cx, cy := float64(b.X+b.W/2), float64(b.Y+b.H/2)
	x0, y0, ok0 := m.apply(cx, cy)
	x1, y1, ok1 := m.apply(cx+1, cy)
	x2, y2, ok2 := m.apply(cx, cy+1)
	if !ok0 || !ok1 || !ok2 {
		return true // (behind the eye)
	}
	return (x1-x0)*(y2-y0)-(y1-y0)*(x2-x0) < 0
}

// shift is how far a translating transform moves b.
func shift(b *Box) (dx, dy float32) {
	if m, tr, ok := transformOf(b); ok && tr {
		return float32(m[2]), float32(m[5])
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
	if s.BackfaceHidden && facesAway(b) {
		op = 0 // (its back: nothing shows)
	}
	clip := s.ClipInset
	var masks []render.Image
	var maskArea render.Rect
	if len(s.Mask) > 0 {
		pt.frame(b, func() { masks, maskArea = pt.masks(b) })
		if masks == nil {
			op = 0 // its mask isn't here yet (or never will be): nothing shows
		}
	}
	shape := s.ClipShape
	if op >= 1 && sat == 1 && bright == 1 && blur == 0 && !turn && clip == nil && len(s.Mask) == 0 && shape == nil {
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
	var shapeArea render.Rect
	if shape != nil {
		// Nothing shows outside the shape: its mask, and the box
		// round it.
		t := pt.t
		im, ok := pt.shapeMask(shape, b, t.X+(b.X+fdx)*k, t.Y+(b.Y+fdy)*k, k)
		if !ok {
			op = 0
		} else {
			masks = append(masks, im)
			shapeArea = im.Rect
		}
	}
	needLayer := op < 1 || sat != 1 || bright != 1 || blur > 0 || turn || len(s.Mask) > 0 || shape != nil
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
	var dpersp [3]float32
	if turn {
		t := pt.t
		dev := homog{float64(k), 0, float64(t.X + fdx*k), 0, float64(k), float64(t.Y + fdy*k), 0, 0, 1}
		dm := dev.mul(m).mul(dev.inv()).norm()
		if dm.affine() {
			for i := range dm {
				dm[i] /= dm[8]
			}
		} else {
			dpersp = [3]float32{float32(dm[6]), float32(dm[7]), float32(dm[8])}
		}
		dxf = [6]float32{float32(dm[0]), float32(dm[3]), float32(dm[1]), float32(dm[4]), float32(dm[2]), float32(dm[5])}
		// What's in it is clipped where it's composited, not before (as
		// far as the view and a screen round it).
		v := render.Rect{X: t.X - pt.vw*k, Y: t.Y - pt.vh*k, W: 3 * pt.vw * k, H: 3 * pt.vh * k}
		l.ResetClip(render.Clip{Rect: v})
		clips++
	}
	if len(s.Mask) > 0 && masks != nil {
		// Nothing shows outside the mask's images.
		l.PushClip(render.Clip{Rect: maskArea})
		clips++
	}
	if !shapeArea.Empty() {
		l.PushClip(render.Clip{Rect: shapeArea})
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
			ly2.Transform, ly2.Persp, ly2.Clip = dxf, dpersp, fclip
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
