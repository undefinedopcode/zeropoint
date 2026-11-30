package gopu

import (
	"math"
	"time"

	"github.com/go-text/typesetting/font"

	"github.com/undefinedopcode/gopu/internal/layout"
	"github.com/undefinedopcode/gopu/internal/render"
	"github.com/undefinedopcode/gopu/internal/text"
)

// node is the retained counterpart of an El: it survives across trees
// (matched by position and Key) and carries interaction, animation and
// widget state, the layout node and the last painted rectangle.
type node struct {
	el    *El
	kids  []*node
	fresh bool // created by the last reconcile; Enter styles not yet applied

	hovered, active, focused bool

	style Style       // effective: base + hover/active/focus, inherited text props
	block *text.Block // shaped text, for text and input nodes
	ln    *layout.Node
	abs   render.Rect // physical pixels, from the last paint

	bg, border, fg colorAnim
	opacity        floatAnim
	tx, ty         floatAnim

	// Split.
	ratio, elRatio float32
	// Scroll: offsets and extents in physical pixels.
	sx, sy       floatAnim
	contentW     float32
	contentH     float32
	viewW, viewH float32
	thumb        render.Rect // vertical scrollbar thumb, when shown
	barAlpha     floatAnim
	barHeld      bool
	// Input.
	edit  *textEdit
	textX float32 // physical x of the text origin (before scrolling)
}

// ----------------------------------------------------------- reconcile --

func sameSlot(n *node, e *El) bool {
	return n != nil && n.el.kind == e.kind && n.el.key == e.key && n.el.role == e.role
}

// reconcile returns the node for e, reusing old when it matches.
func reconcile(old *node, e *El) *node {
	n := old
	if !sameSlot(old, e) {
		n = &node{fresh: true}
	}
	n.el = e
	var keyed map[string]*node
	for _, k := range n.kids {
		if k.el.key != "" {
			if keyed == nil {
				keyed = map[string]*node{}
			}
			keyed[k.el.key] = k
		}
	}
	kids := make([]*node, len(e.kids))
	for i, ke := range e.kids {
		var prev *node
		if ke.key != "" {
			prev = keyed[ke.key]
		} else if i < len(n.kids) && n.kids[i].el.key == "" {
			prev = n.kids[i]
		}
		kids[i] = reconcile(prev, ke)
	}
	n.kids = kids
	return n
}

// walk calls f on n and its descendants in tree order until f returns
// false for a node (whose children are then skipped).
func (n *node) walk(f func(*node) bool) {
	if !f(n) {
		return
	}
	for _, k := range n.kids {
		k.walk(f)
	}
}

// ----------------------------------------------------------- animation --

func easeOut(t float32) float32 { t = 1 - t; return 1 - t*t*t }

type colorAnim struct {
	from, to, cur Color
	start         time.Time
	dur           time.Duration
	init          bool
}

// target moves the animation toward c over d.
func (a *colorAnim) target(c Color, d time.Duration, now time.Time) {
	if !a.init || d <= 0 {
		a.from, a.to, a.cur, a.init, a.dur = c, c, c, true, 0
		return
	}
	if c != a.to {
		a.from, a.to, a.start, a.dur = a.cur, c, now, d
	}
}

func (a *colorAnim) step(now time.Time) bool {
	if a.cur == a.to {
		return false
	}
	t := float32(now.Sub(a.start)) / float32(a.dur)
	if t >= 1 {
		a.cur = a.to
		return false
	}
	a.cur = a.from.Mix(a.to, easeOut(t))
	return true
}

type floatAnim struct {
	from, to, cur float32
	start         time.Time
	dur           time.Duration
	init          bool
}

func (a *floatAnim) target(v float32, d time.Duration, now time.Time) {
	if !a.init || d <= 0 {
		a.from, a.to, a.cur, a.init, a.dur = v, v, v, true, 0
		return
	}
	if v != a.to {
		a.from, a.to, a.start, a.dur = a.cur, v, now, d
	}
}

// jump sets the value with no animation.
func (a *floatAnim) jump(v float32) { a.from, a.to, a.cur, a.init, a.dur = v, v, v, true, 0 }

func (a *floatAnim) step(now time.Time) bool {
	if a.cur == a.to {
		return false
	}
	t := float32(now.Sub(a.start)) / float32(a.dur)
	if t >= 1 {
		a.cur = a.to
		return false
	}
	a.cur = a.from + (a.to-a.from)*easeOut(t)
	return true
}

// ------------------------------------------------------------- restyle --

type inherited struct {
	fg   Color
	font string
	size float32
	bold bool
}

type frameCtx struct {
	text  *text.System
	theme *Theme
	scale float32
	now   time.Time
	// Caret blink: whether the caret is drawn this frame.
	caretOn bool
}

func (n *node) textStyle(c *frameCtx) text.Style {
	w := font.WeightNormal
	if n.style.Bold {
		w = font.WeightBold
	}
	return text.Style{Family: n.style.Font, Weight: w, Size: n.style.FontSize * c.scale}
}

// restyle computes effective styles top-down, sets animation targets,
// adopts widget values from the tree and shapes text.
func (n *node) restyle(c *frameCtx, in inherited) {
	s := n.el.style
	if n.hovered {
		for _, f := range n.el.hover {
			f(&s)
		}
	}
	if n.active {
		for _, f := range n.el.active {
			f(&s)
		}
	}
	if n.focused {
		for _, f := range n.el.focus {
			f(&s)
		}
	}
	if s.Foreground.A == 0 {
		s.Foreground = in.fg
	}
	if s.Font == "" {
		s.Font = in.font
	}
	if s.FontSize == 0 {
		s.FontSize = in.size
	}
	s.Bold = s.Bold || in.bold
	n.style = s

	if n.fresh && len(n.el.enter) > 0 {
		// Start from the Enter style, then transition to the real one.
		e := s
		for _, f := range n.el.enter {
			f(&e)
		}
		n.bg.target(e.Background, 0, c.now)
		n.border.target(e.BorderColor, 0, c.now)
		n.fg.target(e.Foreground, 0, c.now)
		n.opacity.target(e.Opacity, 0, c.now)
		n.tx.target(e.TranslateX, 0, c.now)
		n.ty.target(e.TranslateY, 0, c.now)
	}
	n.fresh = false
	n.bg.target(s.Background, s.Transition, c.now)
	n.border.target(s.BorderColor, s.Transition, c.now)
	n.fg.target(s.Foreground, s.Transition, c.now)
	n.opacity.target(s.Opacity, s.Transition, c.now)
	n.tx.target(s.TranslateX, s.Transition, c.now)
	n.ty.target(s.TranslateY, s.Transition, c.now)

	switch n.el.role {
	case roleSplit:
		if n.el.ratio != n.elRatio {
			n.ratio, n.elRatio = n.el.ratio, n.el.ratio
		}
	case roleScroll:
		show := float32(0)
		if n.hovered || n.barHeld {
			show = 1
		}
		n.barAlpha.target(show, 200*time.Millisecond, c.now)
	case roleInput:
		if n.edit == nil {
			n.edit = &textEdit{}
			n.edit.set(n.el.value)
			n.edit.elValue = n.el.value
		}
		n.edit.adopt(n.el.value)
		n.block = c.text.Shape(string(n.edit.text), n.textStyle(c))
	}
	if n.el.kind == kindText {
		n.block = c.text.Shape(n.el.text, n.textStyle(c))
	}
	kin := inherited{fg: s.Foreground, font: s.Font, size: s.FontSize, bold: s.Bold}
	for _, k := range n.kids {
		k.restyle(c, kin)
	}
}

// animate advances transitions; it reports whether any are running.
func (n *node) animate(now time.Time) bool {
	running := n.bg.step(now)
	running = n.border.step(now) || running
	running = n.fg.step(now) || running
	running = n.opacity.step(now) || running
	running = n.tx.step(now) || running
	running = n.ty.step(now) || running
	if n.el.role == roleScroll {
		running = n.sx.step(now) || running
		running = n.sy.step(now) || running
		running = n.barAlpha.step(now) || running
	}
	for _, k := range n.kids {
		running = k.animate(now) || running
	}
	return running
}

// -------------------------------------------------------------- layout --

func (n *node) buildLayout(scale float32, inStack bool) *layout.Node {
	ln := &layout.Node{Style: n.style.layout(scale)}
	if inStack {
		ln.Style.Column, ln.Style.Row = layout.Placement{Start: 1}, layout.Placement{Start: 1}
		// As CSS's min-width/min-height: 0, so the stack's single 1fr
		// cell is the stack's size rather than growing to fit content.
		for i := range 2 {
			if ln.Style.MinSize[i].Kind == layout.DimAuto {
				ln.Style.MinSize[i] = layout.Length(0)
			}
		}
	}
	switch n.el.role {
	case roleStack:
		ln.Style.Display = layout.Grid
		ln.Style.Columns = []layout.Track{{Kind: layout.TrackFr, Value: 1}}
		ln.Style.Rows = []layout.Track{{Kind: layout.TrackFr, Value: 1}}
		if n.style.Hidden {
			ln.Style.Display = layout.None
		}
	case roleScroll:
		ln.Style.Overflow = [2]layout.Overflow{layout.Scroll, layout.Scroll}
		ln.Style.ScrolledMinContent = true
	}
	if b := n.block; b != nil {
		input := n.el.role == roleInput
		ln.Measure = func(known [2]float32, avail [2]layout.AvailableSpace) [2]float32 {
			if input { // inputs are sized by their style; text scrolls inside
				return [2]float32{0, b.LineHeight}
			}
			return [2]float32{float32(math.Ceil(float64(b.Width))), b.Height}
		}
	}
	ln.Children = make([]*layout.Node, len(n.kids))
	for i, k := range n.kids {
		ln.Children[i] = k.buildLayout(scale, n.el.role == roleStack)
	}
	if n.el.role == roleSplit && len(ln.Children) == 3 {
		ln.Children[0].Style.Grow = n.ratio
		ln.Children[2].Style.Grow = 1 - n.ratio
	}
	n.ln = ln
	return ln
}

// --------------------------------------------------------------- paint --

func scaled(r [4]float32, s float32) render.Radii {
	return render.Radii{r[0] * s, r[1] * s, r[2] * s, r[3] * s}
}

func (n *node) paint(l *render.List, c *frameCtx, ox, oy, opacity float32) {
	lay := n.ln.Layout
	sc := c.scale
	r := render.Rect{X: ox + lay.X + n.tx.cur*sc, Y: oy + lay.Y + n.ty.cur*sc, W: lay.W, H: lay.H}
	n.abs = r
	if n.style.Hidden {
		return
	}
	op := opacity * n.opacity.cur
	if op <= 0.001 || l.Clipped(render.Rect{X: r.X - 64, Y: r.Y - 64, W: r.W + 128, H: r.H + 128}) {
		return
	}
	s := &n.style
	radii := scaled(s.Radius, sc)
	for _, sh := range s.Shadows {
		sp := sh.Spread * sc
		l.AddShadow(render.Shadow{
			Rect:    render.Rect{X: r.X + sh.X*sc - sp, Y: r.Y + sh.Y*sc - sp, W: r.W + 2*sp, H: r.H + 2*sp},
			Radius:  max(radii[0], radii[1]) + sp,
			Color:   sh.Color.r(),
			Sigma:   sh.Blur * sc / 2,
			Opacity: op,
		})
	}
	bw := s.BorderWidth * sc
	if n.bg.cur.A > 0 || (bw > 0 && n.border.cur.A > 0) {
		l.AddQuad(render.Quad{
			Rect: r, Radii: radii, Fill: n.bg.cur.r(),
			Border: n.border.cur.r(), BorderWidth: bw, Opacity: op,
		})
	}
	p := s.Padding
	content := render.Rect{
		X: r.X + (p.Left+s.BorderWidth)*sc, Y: r.Y + (p.Top+s.BorderWidth)*sc,
		W: r.W - (p.Left+p.Right+2*s.BorderWidth)*sc, H: r.H - (p.Top+p.Bottom+2*s.BorderWidth)*sc,
	}
	switch {
	case n.el.kind == kindText:
		c.text.Draw(l, n.block, content.X, content.Y, n.fg.cur.r(), op)
	case n.el.role == roleDivider:
		// A hairline centered in the (wider) grab area, in the foreground
		// color so Hover and Active can light it up.
		line := render.Rect{X: r.X + float32(math.Floor(float64(r.W/2))), Y: r.Y, W: max(1, float32(math.Round(float64(sc)))), H: r.H}
		if r.H < r.W {
			line = render.Rect{X: r.X, Y: r.Y + float32(math.Floor(float64(r.H/2))), W: r.W, H: max(1, float32(math.Round(float64(sc))))}
		}
		l.AddQuad(render.Quad{Rect: line, Fill: n.fg.cur.r(), Opacity: op})
	case n.el.role == roleInput:
		n.paintInput(l, c, content, op)
	}

	clip := s.Clip || n.el.role == roleScroll
	if clip {
		l.PushClip(render.Clip{
			Rect:   render.Rect{X: r.X + bw, Y: r.Y + bw, W: r.W - 2*bw, H: r.H - 2*bw},
			Radius: max(0, max(radii[0], radii[1])-bw),
		})
	}
	kx, ky := r.X, r.Y
	if n.el.role == roleScroll {
		n.measureScroll(r, sc)
		kx, ky = r.X-float32(math.Round(float64(n.sx.cur))), r.Y-float32(math.Round(float64(n.sy.cur)))
	}
	for _, k := range n.kids {
		k.paint(l, c, kx, ky, op)
	}
	if n.el.role == roleScroll {
		n.paintScrollbar(l, c, r, op)
	}
	if clip {
		l.PopClip()
	}
}

// measureScroll finds the content's extent and clamps the offsets.
func (n *node) measureScroll(r render.Rect, sc float32) {
	s := &n.style
	var w, h float32
	for _, k := range n.kids {
		if k.style.Hidden {
			continue
		}
		kl := k.ln.Layout
		w = max(w, kl.X+kl.W+k.style.Margin.Right*sc)
		h = max(h, kl.Y+kl.H+k.style.Margin.Bottom*sc)
	}
	n.contentW = w + (s.Padding.Right+s.BorderWidth)*sc
	n.contentH = h + (s.Padding.Bottom+s.BorderWidth)*sc
	n.viewW, n.viewH = r.W, r.H
	clampAnim(&n.sx, max(0, n.contentW-n.viewW))
	clampAnim(&n.sy, max(0, n.contentH-n.viewH))
}

func clampAnim(a *floatAnim, hi float32) {
	if a.to > hi || a.to < 0 || a.cur > hi || a.cur < 0 {
		a.jump(max(0, min(a.to, hi)))
	}
}

const (
	scrollbarWidth = 6
	scrollbarInset = 2
	thumbMin       = 24
)

func (n *node) paintScrollbar(l *render.List, c *frameCtx, r render.Rect, op float32) {
	n.thumb = render.Rect{}
	if n.contentH <= n.viewH+0.5 {
		return
	}
	sc := c.scale
	track := r.H - 2*scrollbarInset*sc
	length := max(thumbMin*sc, track*n.viewH/n.contentH)
	pos := (n.sy.cur / (n.contentH - n.viewH)) * (track - length)
	n.thumb = render.Rect{
		X: r.X + r.W - (scrollbarWidth+scrollbarInset)*sc, Y: r.Y + scrollbarInset*sc + pos,
		W: scrollbarWidth * sc, H: length,
	}
	a := n.barAlpha.cur
	if a <= 0.001 {
		return
	}
	col := c.theme.TextDim.WithAlpha(0.45)
	if n.barHeld {
		col = c.theme.TextDim.WithAlpha(0.75)
	}
	l.AddQuad(render.Quad{
		Rect: n.thumb, Radii: render.Radii{3 * sc, 3 * sc, 3 * sc, 3 * sc},
		Fill: col.r(), Opacity: op * a,
	})
}

// scrollBy moves the offsets by (dx, dy) physical pixels, animating
// larger (wheel-sized) steps. It reports whether anything moved.
func (n *node) scrollBy(dx, dy float32, sc float32, now time.Time) bool {
	moved := false
	for _, ax := range []struct {
		a       *floatAnim
		d, span float32
	}{{&n.sx, dx, n.contentW - n.viewW}, {&n.sy, dy, n.contentH - n.viewH}} {
		if ax.d == 0 || ax.span <= 0 {
			continue
		}
		to := max(0, min(ax.a.to+ax.d, ax.span))
		if to == ax.a.to {
			continue
		}
		moved = true
		if math.Abs(float64(ax.d)) >= 10*float64(sc) {
			ax.a.target(to, 90*time.Millisecond, now)
		} else {
			ax.a.jump(to) // touchpads send many small steps: follow them directly
		}
	}
	return moved
}

func (n *node) canScroll(dx, dy float32) bool {
	return (dy < 0 && n.sy.to > 0) || (dy > 0 && n.sy.to < n.contentH-n.viewH) ||
		(dx < 0 && n.sx.to > 0) || (dx > 0 && n.sx.to < n.contentW-n.viewW)
}

func (n *node) paintInput(l *render.List, c *frameCtx, content render.Rect, op float32) {
	e := n.edit
	line := n.block.Lines[0]
	sc := c.scale
	caretX := line.CaretX(e.caret)
	// Keep the caret in view.
	if caretX-e.scrollX > content.W-2*sc {
		e.scrollX = caretX - content.W + 2*sc
	}
	if caretX-e.scrollX < 0 {
		e.scrollX = caretX
	}
	e.scrollX = max(0, min(e.scrollX, max(0, line.Width-content.W+2*sc)))
	n.textX = content.X - e.scrollX

	l.PushClip(render.Clip{Rect: render.Rect{X: content.X - 1, Y: r0(content.Y), W: content.W + 2, H: content.H}})
	ty := content.Y + (content.H-n.block.LineHeight)/2
	if n.focused && e.hasSelection() {
		a, b := e.selection()
		x0, x1 := line.CaretX(a), line.CaretX(b)
		l.AddQuad(render.Quad{
			Rect:    render.Rect{X: n.textX + x0, Y: ty, W: x1 - x0, H: n.block.LineHeight},
			Radii:   render.Radii{2 * sc, 2 * sc, 2 * sc, 2 * sc},
			Fill:    c.theme.Accent.WithAlpha(0.35).r(),
			Opacity: op,
		})
	}
	if len(e.text) == 0 && n.el.placeholder != "" {
		ph := c.text.Shape(n.el.placeholder, n.textStyle(c))
		c.text.Draw(l, ph, content.X, ty, c.theme.TextDim.r(), op)
	} else {
		c.text.Draw(l, n.block, n.textX, ty, n.fg.cur.r(), op)
	}
	if n.focused && c.caretOn {
		l.AddQuad(render.Quad{
			Rect:    render.Rect{X: float32(math.Round(float64(n.textX + caretX))), Y: ty, W: max(1, float32(math.Round(float64(1.5*sc)))), H: n.block.LineHeight},
			Fill:    c.theme.Accent.r(),
			Opacity: op,
		})
	}
	l.PopClip()
}

func r0(v float32) float32 { return float32(math.Floor(float64(v))) }

// ----------------------------------------------------------- hit test --

func (n *node) contains(x, y float32) bool {
	a := n.abs
	return x >= a.X && y >= a.Y && x < a.X+a.W && y < a.Y+a.H
}

// hitPath is the chain of nodes from n down to the topmost one under
// (x, y), in physical pixels.
func (n *node) hitPath(x, y float32, path []*node) []*node {
	if n.style.Hidden || n.style.Inert || !n.contains(x, y) {
		return path
	}
	path = append(path, n)
	for i := len(n.kids) - 1; i >= 0; i-- {
		if p := n.kids[i].hitPath(x, y, path); len(p) > len(path) {
			return p
		}
	}
	return path
}
