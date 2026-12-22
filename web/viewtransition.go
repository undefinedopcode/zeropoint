package web

// View transitions' share of the page (what the prelude's
// startViewTransition asks for): the root's :active-view-transition state
// and the transition's types; the old state captured (at the next
// frame), shown in place of the page while the update runs; then each
// named element (view-transition-name) moved and resized from where it
// was to where it is now, its old picture fading into its new one: the
// default animations, the root's just its cross-fade. The new state is
// live, the old as it was captured (layout/capture.go).

import (
	"math"
	"strings"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"golang.org/x/net/html/atom"
)

// vtState is a view transition's frames.
type vtState struct {
	want    bool         // capture the next frame painted
	held    bool         // the old state is shown (the update runs)
	fading  bool         // it's animating
	within  *dom.Node    // the element it's of (nil: the document)
	whole   *render.List // the old state as it was shown
	root    *render.List // it without its named elements
	rooted  bool         // the root had a name (it cross-fades)
	old     []*layout.Grabbed
	x, y    float32   // the origin they were painted from
	atlas   int       // the glyph atlas's generation their glyphs are in
	start   time.Time // when it began to animate (zero: at the next frame)
	dur     time.Duration
	started bool // anything captured
}

// vtSet puts root in (or takes it out of) an active view transition, with
// types (newline-separated).
func (e *scriptEnv) vtSet(root *dom.Node, on bool, types string) {
	if root != nil {
		root.SetStateReach(dom.ActiveViewTransition, on, false, false, false, false, true)
	}
	var ts []string
	if on && types != "" {
		ts = strings.Split(types, "\n")
	}
	e.d.dom.ViewTransitionTypes = ts
	e.z.restyled()
}

// vtCapture asks for the old state (of the element within, or the
// document): the next frame.
func (e *scriptEnv) vtCapture(within *dom.Node) {
	if within != nil && within.Is(atom.Html) {
		within = nil
	}
	e.z.vt = vtState{want: true, within: within}
	e.z.redraw()
}

// vtDuplicate is a view-transition-name more than one element painted
// now has ("": none).
func (e *scriptEnv) vtDuplicate(within *dom.Node) string {
	e.z.scriptLayout()
	if e.z.page == nil {
		return ""
	}
	if within != nil && within.Is(atom.Html) {
		within = nil
	}
	for name, n := range e.z.page.TransitionNames(within) {
		if n > 1 {
			return name
		}
	}
	return ""
}

// vtAnimate animates from the old state to the new over ms milliseconds.
func (e *scriptEnv) vtAnimate(ms float64) {
	v := &e.z.vt
	if !v.started {
		*v = vtState{}
		return
	}
	v.held, v.fading, v.start, v.dur = false, true, time.Time{}, time.Duration(ms*float64(time.Millisecond))
	e.z.redraw()
}

// vtEnd ends the transition's frames.
func (e *scriptEnv) vtEnd() {
	e.z.vt = vtState{}
	e.z.redraw()
}

// paintPage paints the page, or what a view transition shows of it.
func (z *Zero) paintPage(p *zp.Painter) {
	paint := func() { z.page.Paint(p, z.scrollY, zeroPaint{z}) }
	v := &z.vt
	if !v.want && !v.held && !v.fading {
		paint()
		return
	}
	t := canvasx.Of(p)
	l, atlas := t.List, t.Text.AtlasGeneration()
	grab := func() (*render.List, []*layout.Grabbed) {
		m := l.Mark()
		g := &layout.Grab{Within: v.within}
		z.page.Grab = g
		paint()
		z.page.Grab = nil
		return l.Cut(m), g.Items
	}
	rooted := v.within == nil && z.page.Root != nil && layout.TransitionName(z.page.Root) != ""
	switch {
	case v.want:
		v.root, v.old = grab()
		v.rooted = rooted
		m := l.Mark()
		paint()
		v.whole = l.Cut(m)
		l.Append(v.whole, 0, 0)
		v.x, v.y, v.atlas = t.X, t.Y, t.Text.AtlasGeneration()
		v.want, v.held, v.started = false, true, true
		return
	case v.atlas != atlas:
		*v = vtState{} // (its glyphs are gone)
		paint()
		return
	case v.held:
		m := l.Mark()
		paint() // (what painting notes for the page)
		l.Cut(m)
		l.Append(v.whole, t.X-v.x, t.Y-v.y)
		return
	}
	if v.start.IsZero() {
		v.start = z.now
	}
	e := float32(z.now.Sub(v.start)) / float32(max(v.dur, time.Millisecond))
	if e >= 1 {
		*v = vtState{}
		paint()
		return
	}
	e = float32(vtEase.At(float64(e)))
	p.Animate()
	root, items := grab()
	w, h := p.Size()
	c := vtCompose{l: l, view: render.Rect{X: t.X, Y: t.Y, W: w * t.Scale, H: h * t.Scale}}
	switch id := [6]float32{1, 0, 0, 1, 0, 0}; {
	case v.within != nil:
		l.Append(root, 0, 0) // (the page round the element goes on)
	default:
		old, now := &vtImage{pic: v.root, dx: t.X - v.x, dy: t.Y - v.y, m: id}, &vtImage{pic: root, m: id}
		if !v.rooted {
			old = nil
		}
		if !rooted {
			l.Append(root, 0, 0) // (not in the transition: live, under it)
			now = nil
		}
		c.fade(old, now, e)
	}
	// The groups: the old state's in the order they were painted, then
	// what's only in the new.
	news := map[string]*layout.Grabbed{}
	for _, g := range items {
		news[g.Name] = g
	}
	seen := map[string]bool{}
	for _, g := range v.old {
		if !seen[g.Name] {
			seen[g.Name] = true
			c.group(g, news[g.Name], t.X-v.x, t.Y-v.y, e)
		}
	}
	for _, g := range items {
		if !seen[g.Name] {
			seen[g.Name] = true
			c.group(nil, g, 0, 0, e)
		}
	}
}

// vtEase is the default animations' timing function.
var vtEase, _ = style.ParseEasing("ease")

// vtCompose draws a view transition's groups.
type vtCompose struct {
	l    *render.List
	view render.Rect
}

// vtImage is a captured picture and where it goes: drawn moved by dx, dy,
// then mapped by m.
type vtImage struct {
	pic    *render.List
	dx, dy float32
	m      [6]float32
}

// vtGeom is where a group is: its size, its centre, and the rest of what
// it's transformed by.
type vtGeom struct {
	w, h, cx, cy         float32
	angle, sx, sy, shear float64
}

func geomOf(g *layout.Grabbed, dx, dy float32) vtGeom {
	x, y := g.X+g.W/2, g.Y+g.H/2
	m := g.M
	out := vtGeom{w: g.W, h: g.H, cx: m[0]*x + m[2]*y + m[4] + dx, cy: m[1]*x + m[3]*y + m[5] + dy}
	a, b, c, d := float64(m[0]), float64(m[1]), float64(m[2]), float64(m[3])
	out.sx = math.Hypot(a, b)
	if out.sx > 0 {
		out.angle = math.Atan2(b, a)
		out.shear = (a*c + b*d) / out.sx
		out.sy = (a*d - b*c) / out.sx
	}
	return out
}

func (a vtGeom) to(b vtGeom, t float32) vtGeom {
	f := func(x, y float32) float32 { return x + (y-x)*t }
	g := func(x, y float64) float64 { return x + (y-x)*float64(t) }
	turn := math.Remainder(b.angle-a.angle, 2*math.Pi) // (the short way)
	return vtGeom{f(a.w, b.w), f(a.h, b.h), f(a.cx, b.cx), f(a.cy, b.cy),
		a.angle + turn*float64(t), g(a.sx, b.sx), g(a.sy, b.sy), g(a.shear, b.shear)}
}

// image places g's picture in the group: as wide as it, from its top,
// keeping its shape.
func (o vtGeom) image(g *layout.Grabbed) *vtImage {
	s := float32(1)
	if g.W > 0 {
		s = o.w / g.W
	}
	sin, cos := math.Sincos(o.angle)
	a, b := float32(cos*o.sx), float32(sin*o.sx)
	c, d := float32(cos*o.shear-sin*o.sy), float32(sin*o.shear+cos*o.sy)
	// (x, y) in the picture is at ((x, y) - g's corner) s in the group,
	// whose middle is at cx, cy.
	ox, oy := -g.X*s-o.w/2, -g.Y*s-o.h/2
	return &vtImage{pic: g.Pic, m: [6]float32{a * s, b * s, c * s, d * s, a*ox + c*oy + o.cx, b*ox + d*oy + o.cy}}
}

// group draws a named element, t (0 to 1) of the way from old (moved by
// dx, dy: what the view has since) to now: either may be nil.
func (c *vtCompose) group(old, now *layout.Grabbed, dx, dy, t float32) {
	var g vtGeom
	switch {
	case now == nil:
		g = geomOf(old, dx, dy)
	case old == nil:
		g = geomOf(now, 0, 0)
	default:
		g = geomOf(old, dx, dy).to(geomOf(now, 0, 0), t)
	}
	var a, b *vtImage
	if old != nil {
		a = g.image(old)
	}
	if now != nil {
		b = g.image(now)
	}
	c.fade(a, b, t)
}

// fade draws old fading out and now fading in, what they share staying
// as it is (they're added, in a group of their own).
func (c *vtCompose) fade(old, now *vtImage, t float32) {
	if old == nil || now == nil {
		if old != nil {
			c.draw(old, 1-t, false)
		} else if now != nil {
			c.draw(now, t, false)
		}
		return
	}
	ly := c.l.BeginLayer(render.Rect{})
	r := union(c.draw(old, 1-t, false), c.draw(now, t, true))
	c.l.Layers[ly].Rect = r
	c.l.EndLayer(ly, 1)
}

// draw draws im at opacity op (added to what's there, if plus), returning
// the part of the view it covers, in whole pixels.
func (c *vtCompose) draw(im *vtImage, op float32, plus bool) render.Rect {
	l := c.l
	if op <= 0 {
		return render.Rect{}
	}
	ly := l.BeginLayer(render.Rect{})
	l.ResetClip(render.NoClip)
	m := l.Mark()
	l.Append(im.pic, im.dx, im.dy)
	rect := l.Bounds(m)
	l.PopClip()
	y := &l.Layers[ly]
	y.Plus = plus
	if im.m != [6]float32{1, 0, 0, 1, 0, 0} {
		if !rect.Empty() {
			rect = render.Rect{X: rect.X - 1, Y: rect.Y - 1, W: rect.W + 2, H: rect.H + 2} // (so its edges are smooth)
		}
		y.Transform = im.m
		y.Clip = l.Clip()
		if y.Clip.Rect.Intersect(c.view).Empty() {
			y.Clip.Rect = c.view
		} else {
			y.Clip.Rect = y.Clip.Rect.Intersect(c.view)
		}
	} else {
		rect = rect.Intersect(c.view)
	}
	y.Rect = rect
	shown := y.Transformed().Intersect(c.view)
	if rect.Empty() || shown.Empty() {
		// (nothing to see: no texture for it)
		y.Rect = render.Rect{}
		l.EndLayer(ly, 0)
		return render.Rect{}
	}
	l.EndLayer(ly, op)
	x0, y0 := float32(math.Floor(float64(shown.X))), float32(math.Floor(float64(shown.Y)))
	x1, y1 := float32(math.Ceil(float64(shown.X+shown.W))), float32(math.Ceil(float64(shown.Y+shown.H)))
	return render.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

func union(a, b render.Rect) render.Rect {
	if a.Empty() {
		return b
	}
	if b.Empty() {
		return a
	}
	x0, y0 := min(a.X, b.X), min(a.Y, b.Y)
	return render.Rect{X: x0, Y: y0, W: max(a.X+a.W, b.X+b.W) - x0, H: max(a.Y+a.H, b.Y+b.H) - y0}
}
