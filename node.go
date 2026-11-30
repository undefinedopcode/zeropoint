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
// (matched by position and Key) and carries interaction and animation
// state, the layout node and the last painted rectangle.
type node struct {
	el   *El
	kids []*node

	hovered, active bool

	style Style       // effective: base + hover/active, inherited text props
	block *text.Block // shaped text, for text nodes
	ln    *layout.Node
	abs   render.Rect // physical pixels, from the last paint

	bg, border, fg colorAnim
	opacity        floatAnim
}

// ----------------------------------------------------------- reconcile --

func sameSlot(n *node, e *El) bool { return n != nil && n.el.kind == e.kind && n.el.key == e.key }

// reconcile returns the node for e, reusing old when it matches.
func reconcile(old *node, e *El) *node {
	n := old
	if !sameSlot(old, e) {
		n = &node{}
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

// ----------------------------------------------------------- animation --

func easeOut(t float32) float32 { t = 1 - t; return 1 - t*t*t }

type colorAnim struct {
	from, to, cur Color
	start         time.Time
	dur           time.Duration
	init          bool
}

// target moves the animation toward c; it reports whether it is running.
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
	scale float32
	now   time.Time
}

// restyle computes effective styles top-down, sets animation targets and
// shapes text.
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
	n.bg.target(s.Background, s.Transition, c.now)
	n.border.target(s.BorderColor, s.Transition, c.now)
	n.fg.target(s.Foreground, s.Transition, c.now)
	n.opacity.target(s.Opacity, s.Transition, c.now)

	if n.el.kind == kindText {
		w := font.WeightNormal
		if s.Bold {
			w = font.WeightBold
		}
		n.block = c.text.Shape(n.el.text, text.Style{Family: s.Font, Weight: w, Size: s.FontSize * c.scale})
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
	for _, k := range n.kids {
		running = k.animate(now) || running
	}
	return running
}

// -------------------------------------------------------------- layout --

func (n *node) buildLayout(scale float32) *layout.Node {
	ln := &layout.Node{Style: n.style.layout(scale)}
	if n.el.kind == kindText {
		b := n.block
		ln.Measure = func(known [2]float32, avail [2]layout.AvailableSpace) [2]float32 {
			return [2]float32{float32(math.Ceil(float64(b.Width))), b.Height}
		}
	}
	ln.Children = make([]*layout.Node, len(n.kids))
	for i, k := range n.kids {
		ln.Children[i] = k.buildLayout(scale)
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
	r := render.Rect{X: ox + lay.X, Y: oy + lay.Y, W: lay.W, H: lay.H}
	n.abs = r
	if n.style.Hidden {
		return
	}
	op := opacity * n.opacity.cur
	if op <= 0.001 || l.Clipped(render.Rect{X: r.X - 64, Y: r.Y - 64, W: r.W + 128, H: r.H + 128}) {
		return
	}
	s := &n.style
	sc := c.scale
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
	if n.el.kind == kindText {
		p := s.Padding
		c.text.Draw(l, n.block, r.X+(p.Left+s.BorderWidth)*sc, r.Y+(p.Top+s.BorderWidth)*sc, n.fg.cur.r(), op)
	}
	if s.Clip {
		l.PushClip(render.Clip{
			Rect:   render.Rect{X: r.X + bw, Y: r.Y + bw, W: r.W - 2*bw, H: r.H - 2*bw},
			Radius: max(0, max(radii[0], radii[1])-bw),
		})
	}
	for _, k := range n.kids {
		k.paint(l, c, r.X, r.Y, op)
	}
	if s.Clip {
		l.PopClip()
	}
}

// ----------------------------------------------------------- hit test --

func (r *node) contains(x, y float32) bool {
	a := r.abs
	return x >= a.X && y >= a.Y && x < a.X+a.W && y < a.Y+a.H
}

// hitPath is the chain of nodes from n down to the topmost one under
// (x, y), in physical pixels.
func (n *node) hitPath(x, y float32, path []*node) []*node {
	if n.style.Hidden || !n.contains(x, y) {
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
