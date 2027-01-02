package layout

import (
	"iter"
	"math"
	"slices"

	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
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
func transformOf(b *Box) (m homog, translate bool, ok bool) { return turnedBy(b, true) }

// turnedBy is transformOf; or (not seen) as Chrome has it say how far
// what's in a box reaches: in its parent's perspective alone, not
// scrolled, whose origin goes by where b is, not its parent.
func turnedBy(b *Box, seen bool) (m homog, translate bool, ok bool) {
	s := b.Style
	if s == nil || len(s.Transforms) == 0 || b.Kind == Inline || b.Kind == Text {
		return identityH, false, false
	}
	m4, _ := space3DAs(b, seen)
	m = flatten(m4)
	if p := parentElement(b); seen && p != nil && p.Style != nil && preserves(p) {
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
func space3D(b *Box) (style.Mat4, bool) { return space3DAs(b, true) }

func space3DAs(b *Box, seen bool) (style.Mat4, bool) {
	s := b.Style
	if s == nil || b.Kind == Inline || b.Kind == Text {
		return style.Identity4, false
	}
	m4, ok := style.Identity4, false
	if len(s.Transforms) > 0 {
		// The reference box: the border box (view-box, for HTML), or the
		// content box.
		x, y, w, h := b.X, b.Y, b.W, b.H
		e := [4]float32{b.B[0] + b.P[0], b.B[1] + b.P[1], b.B[2] + b.P[2], b.B[3] + b.P[3]}
		way := 0
		if s.Offset == nil || s.Offset.Upright() {
			way = turnedStyle(b)
		}
		if way != 0 {
			// As it's on the page, from its own corner.
			x, y, w, h = 0, 0, h, w
			if way > 0 {
				e = [4]float32{e[3], e[0], e[1], e[2]}
			} else {
				e = [4]float32{e[1], e[2], e[3], e[0]}
			}
		}
		if s.TransformBox == "content-box" || s.TransformBox == "fill-box" {
			x, y = x+e[3], y+e[0]
			w, h = w-e[1]-e[3], h-e[0]-e[2]
		}
		ox := float64(x + s.TransformOriginX.Resolve(w))
		oy := float64(y + s.TransformOriginY.Resolve(h))
		oz := float64(s.TransformOriginZ)
		fs := s.Transforms
		if s.Offset != nil {
			bx, by := b.X, b.Y
			if way != 0 {
				bx, by = 0, 0
			}
			fs = offsetTransforms(b, float32(ox)-bx, float32(oy)-by, x-bx, y-by, w, h)
		}
		m4 = style.Translate4(ox, oy, oz).Mul(style.Matrix4(fs, w, h)).Mul(style.Translate4(-ox, -oy, -oz))
		if way != 0 {
			to, back := turnedFrame(b, way)
			m4 = back.Mul(m4).Mul(to)
		}
		ok = true
	}
	p := parentElement(b)
	if p == nil || p.Style == nil || p.Kind == Inline || len(b.inPieces) > 0 {
		return m4, ok // (an inline box has no perspective, and passes none on)
	}
	if p.Style.Perspective > 0 && (ok || preserves(b)) {
		ok = true // (or it's there for what's in b)
		px, py := float64(p.X+p.W/2), float64(p.Y+p.H/2)
		if o := p.Style.PerspectiveOrigin; o != nil {
			px, py = float64(p.X+o[0].Resolve(p.W)), float64(p.Y+o[1].Resolve(p.H))
			switch x, y := o[0].Resolve(p.H), o[1].Resolve(p.W); turnedStyle(p) {
			case 1:
				px, py = float64(p.X+y), float64(p.Y+p.H-x)
			case -1:
				px, py = float64(p.X+p.W-y), float64(p.Y+x)
			}
		}
		if seen {
			px, py = px+float64(p.eye[0]), py+float64(p.eye[1])
		} else {
			px, py = px+float64(b.X-p.X), py+float64(b.Y-p.Y)
		}
		m4 = style.Translate4(px, py, 0).Mul(style.Perspective4(float64(p.Style.Perspective))).Mul(style.Translate4(-px, -py, 0)).Mul(m4)
	}
	if seen && preserves(p) {
		if pm, pok := space3D(p); pok {
			m4, ok = pm.Mul(m4), true
		}
	}
	return m4, ok
}

// turnedStyle says how the flow b is in is turned (turn), if b's style has
// been for it: what it says of transforms is still as the page is.
func turnedStyle(b *Box) int {
	if b.vstyle == nil || b.Style != b.vstyle {
		return 0
	}
	way, _ := turnedIn(b)
	return way
}

// turnedFrame is the map from where things are in the turned flow b's in
// to where they are on the page from b's corner, and the way back.
func turnedFrame(b *Box, way int) (to, back style.Mat4) {
	x, y, w, h := float64(b.X), float64(b.Y), float64(b.W), float64(b.H)
	turn := func(a float64) style.Mat4 {
		return style.Matrix4([]style.TransformFn{{Name: "rotate", N: [16]float64{a}}}, 0, 0)
	}
	if way > 0 {
		return style.Translate4(h, 0, 0).Mul(turn(math.Pi / 2)).Mul(style.Translate4(-x, -y, 0)),
			style.Translate4(x, y, 0).Mul(turn(-math.Pi / 2)).Mul(style.Translate4(-h, 0, 0))
	}
	return style.Translate4(0, w, 0).Mul(turn(-math.Pi / 2)).Mul(style.Translate4(-x, -y, 0)),
		style.Translate4(x, y, 0).Mul(turn(math.Pi / 2)).Mul(style.Translate4(0, -w, 0))
}

// Eyes has the scrolled boxes with a perspective look at what's in them
// from where they're scrolled to: called once they have been, and for new
// boxes and styles.
func (pg *Page) Eyes() {
	for n := range pg.Scroll {
		pg.Eye(n)
	}
}

// Eye is Eyes for the one element.
func (pg *Page) Eye(n *dom.Node) {
	b := pg.BoxOf(n)
	if b == nil || b.Style == nil || b.Style.Perspective <= 0 && b.eye == [2]float32{} {
		return
	}
	var at [2]float32
	if b.Style.Perspective > 0 {
		at[0], at[1] = pg.movedBy(b)
	}
	if at == b.eye {
		return
	}
	b.eye = at
	// What's in it is seen elsewhere, in what preserves 3D further down too.
	var forget func(b *Box)
	forget = func(b *Box) {
		for _, c := range b.Children {
			if c.Anonymous || c.Style != nil && preserves(c) {
				forget(c)
			}
		}
		pg.restyled(b)
	}
	forget(b)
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
	if m4.Det() < 0 && m.affine() {
		return m.det() > 0 // (turned inside out: scaleZ(-1))
	}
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

// fades says whether an inline box of style s has an opacity or filters:
// what's in it is drawn as a group.
func fades(s *style.Style) bool { return s != nil && (s.Opacity < 1 || len(s.Filters) > 0) }

// fadesOver are the styles of the inline boxes b, a box of another kind,
// is in that fade what's in them.
func fadesOver(b *Box) iter.Seq[*style.Style] {
	return func(yield func(*style.Style) bool) {
		for p := b.Parent; p != nil && p.Kind == Inline; p = p.Parent {
			if fades(p.Style) && !yield(p.Style) {
				return
			}
		}
		for _, p := range b.inPieces { // (its group fades: splitPaint)
			if fades(p.Style) && !yield(p.Style) {
				return
			}
		}
	}
}

// faded says whether b's in an inline box that fades it (one that blocks
// split does so to all of it: splitPaint).
func faded(b *Box) bool {
	for p := b.Parent; p != nil && p.Kind == Inline; p = p.Parent {
		if fades(p.Style) {
			return true
		}
	}
	return false
}

// fade starts what a style's opacity and filters do to what's drawn till
// what it returns is called.
func (pt *painter) fade(b *Box, s *style.Style) func() {
	ps := pt.resolve(b, filterPasses(s.Filters))
	if s.Opacity < 1 {
		ps = append(ps, filterPass{op: s.Opacity})
	}
	clip := pt.t.List.Clip()
	pt.frame(b, func() { clip = pt.t.List.Clip() })
	return pt.filtered(b, ps, clip)
}

// effects starts b's effects, returning what ends them.
func (pt *painter) effects(b *Box) func() {
	none := func() {}
	if b.Style == nil || b.Kind == Inline || b.Kind == Text {
		return none
	}
	if pt.hit != nil {
		back := pt.hitTurned(b)
		if pt.cutOf == b && !pt.hit.all {
			var dx, dy float32
			pt.frame(b, func() { dx, dy = pt.dx, pt.dy })
			if x, y := pt.hit.x, pt.hit.y; !inPolygon(pt.cut, float64(x-dx), float64(y-dy)) {
				pt.hit.x, pt.hit.y = float32(math.Inf(1)), float32(math.Inf(1)) // (it's in the other half)
				return func() {
					pt.hit.x, pt.hit.y = x, y
					back()
				}
			}
		}
		if pt.hit.all || len(b.Style.ClipPath) == 0 && b.Style.ClipRect == nil {
			return back
		}
		var dx, dy float32
		pt.frame(b, func() { dx, dy = pt.dx, pt.dy })
		x, y := pt.hit.x, pt.hit.y
		if !clippedOff(b, x-dx-b.X, y-dy-b.Y) {
			return back
		}
		pt.hit.x, pt.hit.y = float32(math.Inf(1)), float32(math.Inf(1)) // (nothing in it is hit)
		return func() {
			pt.hit.x, pt.hit.y = x, y
			back()
		}
	}
	s := b.Style
	op, fs := s.Opacity, s.Filters
	for up := range fadesOver(b) {
		if slices.Contains(pt.grouped, up) {
			continue // (it's in what fades: inlineStack)
		}
		op *= up.Opacity
		fs = append(slices.Clip(fs), up.Filters...)
	}
	passes := pt.resolve(b, filterPasses(fs))
	m, translate, hasXf := pt.placedOf(b)
	turn := hasXf && !translate && b != pt.cap // (a captured one's is its group's)
	if hasXf && b != pt.cap && len(s.Transforms) > 0 && style.Matrix4(s.Transforms, b.W, b.H).Flat() {
		op = 0 // (scaled to nothing, be it only in depth)
	}
	if s.BackfaceHidden && facesAway(b) {
		op = 0 // (its back: nothing shows)
	}
	// Where b is: the offsets and clips frame gives it.
	l := pt.t.List
	var fdx, fdy float32
	var fclip render.Clip
	pt.frame(b, func() {
		fdx, fdy, fclip = pt.dx, pt.dy, l.Clip()
	})
	var dm homog
	unscale := none
	if turn && op > 0 {
		dm, unscale = pt.rescale(b, m, fdx, fdy)
	}
	cx, cy, cw, ch, cr, boxed := clipRect(b)
	var masks []render.Image
	var maskArea render.Rect
	if len(s.Mask) > 0 {
		pt.frame(b, func() { masks, maskArea = pt.masks(b) })
		if masks == nil {
			op = 0 // its mask isn't here yet (or never will be): nothing shows
		}
	}
	shape := s.ClipShape != nil && !boxed // (it's a mask)
	if s.ClipShape == nil && len(s.ClipPath) > 0 {
		cl, _ := svgClip(b)
		shape = cl != nil
	}
	cut := pt.cutOf == b
	plus := s.MixBlendMode == "plus-lighter"
	blend := blendOf(s.MixBlendMode)
	group := b != pt.pg.Root && (makesContext(b) && blendsIn(b) || hasBackdropIn(b) && rootsBackdrop(s))
	if op >= 1 && len(passes) == 0 && len(s.Backdrops) == 0 && !turn && !boxed && s.ClipRect == nil && len(s.Mask) == 0 && !shape && !cut && !plus && blend == 0 && !group {
		return none
	}
	if op <= 0 {
		// Nothing shows; skip drawing it (a layer at opacity 0 is dropped).
	}
	k := pt.t.Scale
	clips := 0
	var own []render.Clip // b's
	push := func(x, y, w, h, r float32) {
		t := pt.t
		c := render.Clip{Rect: render.Rect{X: t.X + (b.X+x+fdx)*k, Y: t.Y + (b.Y+y+fdy)*k, W: w * k, H: h * k}, Radius: r * k}
		l.PushClip(c)
		clips++
		own = append(own, c)
		// (and as a filter of its own is clipped: by this and what it's in)
		l.ResetClip(fclip)
		l.PushClip(c)
		c = l.Clip()
		l.PopClip()
		l.PopClip()
		if !turn {
			fclip = c
		}
	}
	if x, y, w, h, ok := cssClip(b); ok {
		push(x, y, w, h, 0)
	}
	if boxed {
		push(cx, cy, cw, ch, cr)
	}
	var shapeArea render.Rect
	if shape {
		// Nothing shows outside the shape: its mask, and the box
		// round it.
		t := pt.t
		im, ok := pt.shapeMask(b, t.X+(b.X+fdx)*k, t.Y+(b.Y+fdy)*k, k)
		if !ok {
			op = 0
		} else {
			masks = append(masks, im)
			shapeArea = im.Rect
		}
	}
	if cut {
		pt.cutOf = nil
		if im, ok := pt.cutMask(b, pt.cut, pt.t.X+(b.X+fdx)*k, pt.t.Y+(b.Y+fdy)*k, k); !ok {
			op = 0
		} else {
			masks = append(masks, im)
			if shape = true; shapeArea.Empty() {
				shapeArea = im.Rect
			} else {
				shapeArea = shapeArea.Intersect(im.Rect)
			}
		}
	}
	var dxf [6]float32
	var dpersp [3]float32
	if turn {
		if op <= 0 {
			dm = pt.placed(m, fdx, fdy, pt.t)
		}
		at := dm
		if at.affine() {
			for i := range at {
				at[i] /= dm[8]
			}
		} else {
			dpersp = [3]float32{float32(at[6]), float32(at[7]), float32(at[8])}
		}
		dxf = [6]float32{float32(at[0]), float32(at[3]), float32(at[1]), float32(at[4]), float32(at[2]), float32(at[5])}
	}
	roots := rootsBackdrop(s)
	behind := none // (its backdrop, which its own filters filter)
	if fs := s.Backdrops; len(fs) > 0 && b != pt.pg.Root {
		if !turn && len(passes) > 0 {
			up := len(passes)
			if op < 1 || len(s.Mask) > 0 || shape || plus || blend != 0 || group || simple(passes) {
				up++
			}
			if simple(passes) {
				up--
			}
			clips := own
			behind = func() { pt.backdropLayers(b, 1, placing{clip: fclip, clips: clips, up: up}) }
		} else if ct := contourOf(b, b.W, b.H); ct != nil && !turn {
			pt.backdropLayers(b, op, placing{clip: fclip, clips: own, masks: append(slices.Clone(masks), pt.contourMask(b.X+fdx-pt.dx, b.Y+fdy-pt.dy, ct, [4]float32{}))})
		} else if turn || pt.through || len(masks) > 0 || slices.ContainsFunc(fs, func(f style.FilterFn) bool { return f.Name == "url" }) {
			if !shapeArea.Empty() {
				own = append(own, render.Clip{Rect: shapeArea})
			}
			if len(s.Mask) > 0 {
				own = append(own, render.Clip{Rect: maskArea})
			}
			pt.backdropLayers(b, op, placing{xf: dxf, persp: dpersp, clip: fclip, clips: own, masks: masks})
		} else {
			pt.backdrop(b, op)
		}
	}
	needLayer := op < 1 || turn || len(s.Mask) > 0 || shape || plus || blend != 0 || group || len(passes) > 0 && simple(passes)
	if !needLayer {
		end := none
		if len(passes) > 0 {
			end = pt.filtered(b, passes, fclip)
			behind()
		}
		return func() {
			end()
			for range clips {
				l.PopClip()
			}
		}
	}
	var colors render.ColorMatrix
	if simple(passes) { // (this layer does it)
		if len(passes) > 0 {
			colors, op = passes[0].colors, op*passes[0].op
		}
		passes = nil
	}
	mark := l.Mark()
	ly := l.BeginLayer(render.Rect{})
	var oldCull *[4]float32
	culled, apart := false, pt.apart
	xf0 := pt.xf
	if turn {
		t := pt.t
		pt.xf = pt.xf.mul(dm).norm()
		// What's in it is clipped where it's composited, not before (as
		// far as the view and a screen round it, as what's in it is
		// before it's turned).
		mw, mh := pt.vw, pt.vh
		if pt.from.Scale > 0 {
			mw, mh = mw*pt.from.Scale/k, mh*pt.from.Scale/k
		}
		x0, y0, x1, y1 := -pt.vw, -pt.vh, 2*pt.vw, 2*pt.vh
		seen := [4]float32{0, 0, pt.vw, pt.vh}
		if pt.cull != nil {
			seen = *pt.cull // (in a turned one)
		}
		oldCull, culled = pt.cull, true
		pt.apart = b
		if c, ok := unturnedView(m, fdx, fdy, seen); ok {
			x0, y0, x1, y1 = c[0]-mw, c[1]-mh, c[2]+mw, c[3]+mh
			pt.cull = &[4]float32{c[0] - 1, c[1] - 1, c[2] + 1, c[3] + 1}
		} else {
			pt.cull = &[4]float32{-1e9, -1e9, 1e9, 1e9} // (it can't be told)
		}
		v := render.Rect{X: t.X + x0*k, Y: t.Y + y0*k, W: (x1 - x0) * k, H: (y1 - y0) * k}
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
	end := none
	if len(passes) > 0 {
		if turn {
			fclip = l.Clip() // (as far as what's in the turned one is seen)
		}
		end = pt.filtered(b, passes, fclip)
	}
	behind()
	through := pt.through
	pt.through = !roots
	return func() {
		pt.through = through
		end()
		unscale()
		pt.xf = xf0
		if culled {
			pt.cull, pt.apart = oldCull, apart
		}
		for range clips {
			l.PopClip()
		}
		rect := l.Bounds(mark)
		if rect.Empty() {
			l.EndLayer(ly, op)
			return
		}
		pad := float32(0)
		if turn {
			pad += 2 // transparent round it, so its edges are smoothed as it turns
		}
		rect = render.Rect{X: rect.X - pad, Y: rect.Y - pad, W: rect.W + 2*pad, H: rect.H + 2*pad}
		ly2 := &l.Layers[ly]
		ly2.Rect, ly2.Colors = rect, colors
		if turn {
			ly2.Transform, ly2.Persp, ly2.Clip = dxf, dpersp, fclip
		}
		ly2.Mask, ly2.Plus, ly2.Blend, ly2.Through = masks, plus, blend, !roots
		l.EndLayer(ly, op)
	}
}

// masks are b's mask images, in device pixels, and the box round them
// (nil if one isn't loaded, or can't be, or none falls in its box).
func (pt *painter) masks(b *Box) ([]render.Image, render.Rect) {
	if mixedMask(b.Style) {
		im, ok := pt.mixedMask(b, []maskPiece{{x: b.X, y: b.Y, w: b.W, h: b.H}})
		if !ok {
			return nil, render.Rect{}
		}
		return []render.Image{im}, im.Rect
	}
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
		cx, cy, cw, ch := edgeBox(b, b.X, b.Y, b.W, b.H, l.Clip)
		im, _, _, _, _, ok := pt.bgImage(b, l, ox, oy, ow, oh, cx, cy, cw, ch)
		if !ok {
			continue // nothing of it in the box, or there's no such image (or not yet)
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

// unturnedView is the view v (x0, y0, x1, y1) as what's in a layer turned
// by m (in the document, painted offset by dx, dy) is before it's turned:
// the box round where the view's corners come from.
func unturnedView(m homog, dx, dy float32, v [4]float32) ([4]float32, bool) {
	t := homog{1, 0, float64(dx), 0, 1, float64(dy), 0, 0, 1}
	ti := homog{1, 0, -float64(dx), 0, 1, -float64(dy), 0, 0, 1}
	mv := t.mul(m).mul(ti)
	if !mv.affine() {
		return [4]float32{}, false
	}
	inv := mv.inv()
	x0, y0 := math.Inf(1), math.Inf(1)
	x1, y1 := math.Inf(-1), math.Inf(-1)
	for _, p := range [4][2]float64{{float64(v[0]), float64(v[1])}, {float64(v[2]), float64(v[1])}, {float64(v[0]), float64(v[3])}, {float64(v[2]), float64(v[3])}} {
		x, y, ok := inv.apply(p[0], p[1])
		if !ok {
			return [4]float32{}, false
		}
		x0, y0, x1, y1 = math.Min(x0, x), math.Min(y0, y), math.Max(x1, x), math.Max(y1, y)
	}
	return [4]float32{float32(x0), float32(y0), float32(x1), float32(y1)}, true
}

// hitTurned, hit testing, maps the point into turned box b (as what's in
// it is before it's turned) for what's in it, returning what maps it
// back. Clips outside b are the view's: the point is checked against
// them first, and what's in b has only its own.
func (pt *painter) hitTurned(b *Box) func() {
	m, translate, ok := pt.placedOf(b)
	if !ok || translate || pt.hit.all {
		return func() {}
	}
	var fdx, fdy float32
	in := false // (in one of the columns b's in, if it's in any)
	pt.frame(b, func() {
		fdx, fdy = pt.dx, pt.dy
		n := len(pt.hclips)
		in = in || (n == 0 || pt.hit.on(pt.hclips[n-1], pt.hit.x, pt.hit.y)) && pt.inShaped()
	})
	t := homog{1, 0, float64(fdx), 0, 1, float64(fdy), 0, 0, 1}
	ti := homog{1, 0, -float64(fdx), 0, 1, -float64(fdy), 0, 0, 1}
	h := t.mul(m).mul(ti)
	back := h.inv()
	x, y, ok := back.apply(float64(pt.hit.x), float64(pt.hit.y))
	was, near := pt.hit.pixel, pt.hit.near
	fx, fy := float32(math.Floor(float64(pt.hit.x)))-pt.hit.x, float32(math.Floor(float64(pt.hit.y)))-pt.hit.y
	px, far := &[4][2]float32{}, float32(1)
	for i := range px {
		// (the view's pixel the point's in, or what that is in what b's in)
		c := [2]float32{float32(i/2) + fx, float32((i+1)/2%2) + fy}
		if was != nil {
			c = was[i]
		}
		cx, cy, cok := back.apply(float64(pt.hit.x+c[0]), float64(pt.hit.y+c[1]))
		if ok = ok && cok; ok {
			px[i] = [2]float32{float32(cx - x), float32(cy - y)}
			far = max(far, 1+abs32(px[i][0]), 1+abs32(px[i][1]))
		}
	}
	ox, oy, clips, shaped, apart := pt.hit.x, pt.hit.y, pt.hclips, pt.cclips, pt.apart
	if !ok || h.det() == 0 || math.IsNaN(x) || math.IsNaN(y) || !in {
		x, y = math.Inf(1), math.Inf(1) // (nothing in it is hit)
	}
	pt.hit.x, pt.hit.y, pt.hclips, pt.cclips, pt.apart = float32(x), float32(y), nil, nil, b
	pt.hit.pixel, pt.hit.near = px, far
	return func() {
		pt.hit.pixel, pt.hit.near = was, near
		pt.hit.x, pt.hit.y, pt.hclips, pt.cclips, pt.apart = ox, oy, clips, shaped, apart
	}
}
