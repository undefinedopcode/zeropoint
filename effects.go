package zeropoint

import (
	"math"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// Effects: visual polish that's cheap to draw. They're made of what the
// renderer already has (an analytic shadow, no offscreen layers), take
// no part in layout or hit testing, and draw nothing once they've
// settled: the window goes idle again.

// EffectsLevel is how much of the effects a window plays.
type EffectsLevel uint8

const (
	EffectsFull   EffectsLevel = iota
	EffectsSubtle              // at half strength
	EffectsOff                 // none
)

// SetEffects sets how much of the one-shot effects (Effect) the window
// plays. With reduced motion on (SetReducedMotion) they're Subtle at
// most.
func (w *Window) SetEffects(l EffectsLevel) {
	if w.effects != l {
		w.effects, w.dirty = l, true
	}
}

// Effect is a one-shot effect played on an element (El.Effect): Glow,
// Pulse, Flash, Sweep, Pop.
type Effect interface {
	duration() time.Duration
	onAppear() bool
	layer() fxLayer
	// motion: it moves something, so reduced motion skips it.
	motion() bool
	// paint draws the effect at t into its run, k its strength (0-1].
	paint(l *render.List, n *node, r render.Rect, sc float32, t time.Duration, k, op float32)
	// scaleAt is how much it scales the element at t (1: not at all).
	scaleAt(t time.Duration, k float32) float32
}

// fxLayer is where an effect draws: under the element, over its
// background (under its content), or over all of it.
type fxLayer uint8

const (
	fxUnder fxLayer = iota
	fxOverBg
	fxOver
)

// noScale is for effects that draw rather than scale.
type noScale struct{}

func (noScale) scaleAt(time.Duration, float32) float32 { return 1 }
func (noScale) motion() bool                           { return false }

// Effect plays fx each time trigger changes (a focus count, a pane's ID:
// whatever says "again"); not when the element first appears, unless fx
// says to, nor while trigger is "": back to "", a running one stops (a
// pulse while something waits). The element needs an ID or Key, so
// it's the same element from one build to the next.
func (e *El) Effect(trigger string, fx Effect) *El {
	e.effects = append(e.effects, elEffect{trigger, fx})
	return e
}

type elEffect struct {
	trigger string
	fx      Effect
}

// fxRun is an element's effect: the trigger it last saw, and when it last
// started (zero: not running).
type fxRun struct {
	trigger string
	start   time.Time
}

// Glow is a soft light round the element's rounded rectangle that rises,
// holds, and fades away: a cue that focus has arrived, say. It's drawn
// under the element, so its content is untouched.
type Glow struct {
	noScale
	Color  Color
	Spread float32       // how far it reaches past the edge at its peak (default 3)
	Blur   float32       // its softness (default 14)
	Rise   time.Duration // default 60 ms
	Hold   time.Duration // default 40 ms
	Decay  time.Duration // default 220 ms
	// OnAppear plays it when the element first appears, too.
	OnAppear bool
}

func (g Glow) withDefaults() Glow {
	if g.Spread == 0 {
		g.Spread = 3
	}
	if g.Blur == 0 {
		g.Blur = 14
	}
	if g.Rise == 0 {
		g.Rise = 60 * time.Millisecond
	}
	if g.Hold == 0 {
		g.Hold = 40 * time.Millisecond
	}
	if g.Decay == 0 {
		g.Decay = 220 * time.Millisecond
	}
	return g
}

func (g Glow) duration() time.Duration {
	g = g.withDefaults()
	return g.Rise + g.Hold + g.Decay
}

func (g Glow) onAppear() bool { return g.OnAppear }
func (Glow) layer() fxLayer   { return fxUnder }

// level is the glow's strength t into it: up (ease out), held, then down
// (ease in) to nothing.
func (g Glow) level(t time.Duration) float32 {
	g = g.withDefaults()
	switch {
	case t < 0:
		return 0
	case t < g.Rise:
		return easeOut(float32(t) / float32(g.Rise))
	case t < g.Rise+g.Hold:
		return 1
	case t < g.Rise+g.Hold+g.Decay:
		u := 1 - float32(t-g.Rise-g.Hold)/float32(g.Decay)
		return u * u * u
	}
	return 0
}

func (g Glow) paint(l *render.List, n *node, r render.Rect, sc float32, t time.Duration, k, op float32) {
	if v := g.level(t) * k; v > 0 {
		g.withDefaults().ring(l, n, r, sc, v, op)
	}
}

// ring draws the glow at strength v.
func (g Glow) ring(l *render.List, n *node, r render.Rect, sc, v, op float32) {
	sp := g.Spread * v * sc
	radii := scaled(n.style.Radius, sc)
	l.AddShadow(render.Shadow{
		Rect:    render.Rect{X: r.X - sp, Y: r.Y - sp, W: r.W + 2*sp, H: r.H + 2*sp},
		Corners: render.Round(max(radii[0], radii[1]) + sp),
		Color:   g.Color.WithAlpha(g.Color.A * v).r(),
		Sigma:   g.Blur * sc / 2,
		Opacity: op,
	})
}

// ---------------------------------------------------------------- more --

// Pulse breathes a glow round the element Times times (default 2), each
// Period long (default 900 ms), then it's gone: always finite.
type Pulse struct {
	noScale
	Color    Color
	Period   time.Duration
	Times    int
	Spread   float32 // default 3
	Blur     float32 // default 14
	OnAppear bool
}

func (p Pulse) withDefaults() Pulse {
	if p.Period <= 0 {
		p.Period = 900 * time.Millisecond
	}
	if p.Times <= 0 {
		p.Times = 2
	}
	if p.Spread == 0 {
		p.Spread = 3
	}
	if p.Blur == 0 {
		p.Blur = 14
	}
	return p
}

func (p Pulse) duration() time.Duration {
	p = p.withDefaults()
	return p.Period * time.Duration(p.Times)
}
func (p Pulse) onAppear() bool { return p.OnAppear }
func (Pulse) layer() fxLayer   { return fxUnder }

// level is sin² over each period: up and down, Times times.
func (p Pulse) level(t time.Duration) float32 {
	p = p.withDefaults()
	if t < 0 || t >= p.duration() {
		return 0
	}
	v := math.Sin(math.Pi * float64(t%p.Period) / float64(p.Period))
	return float32(v * v)
}

func (p Pulse) paint(l *render.List, n *node, r render.Rect, sc float32, t time.Duration, k, op float32) {
	v := p.level(t) * k
	if v <= 0 {
		return
	}
	p = p.withDefaults()
	Glow{Color: p.Color, Spread: p.Spread, Blur: p.Blur}.ring(l, n, r, sc, v, op)
}

// FlashTarget is what a Flash lights: the border or the background.
type FlashTarget uint8

const (
	FlashBorder FlashTarget = iota
	FlashBackground
)

// Flash is a brief blink of color over the element's border (a ring over
// it, at least 2 wide) or its background (under its content).
type Flash struct {
	noScale
	Color    Color
	Target   FlashTarget
	Duration time.Duration // default 300 ms
	OnAppear bool
}

func (f Flash) duration() time.Duration {
	if f.Duration <= 0 {
		return 300 * time.Millisecond
	}
	return f.Duration
}
func (f Flash) onAppear() bool { return f.OnAppear }
func (f Flash) layer() fxLayer {
	if f.Target == FlashBackground {
		return fxOverBg
	}
	return fxOver
}

// level: on fast (the first tenth), then away (ease in).
func (f Flash) level(t time.Duration) float32 {
	d := f.duration()
	if t < 0 || t >= d {
		return 0
	}
	u := float32(t) / float32(d)
	if u < 0.1 {
		return u / 0.1
	}
	v := 1 - (u-0.1)/0.9
	return v * v
}

func (f Flash) paint(l *render.List, n *node, r render.Rect, sc float32, t time.Duration, k, op float32) {
	v := f.level(t) * k
	if v <= 0 {
		return
	}
	c := f.Color.WithAlpha(f.Color.A * v).r()
	q := render.Quad{Rect: r, Radii: scaled(n.style.Radius, sc), Opacity: op}
	if f.Target == FlashBackground {
		q.Fill = c
	} else {
		q.Border, q.BorderWidth = c, max(n.style.BorderWidth, 2)*sc
	}
	l.AddQuad(q)
}

// Sweep is a light that travels once round the element's border,
// clockwise from the top, its tail fading behind it.
type Sweep struct {
	noScale
	Color    Color
	Width    float32       // the ring's width (default the border's, at least 2)
	Duration time.Duration // default 700 ms
	OnAppear bool
}

func (s Sweep) duration() time.Duration {
	if s.Duration <= 0 {
		return 700 * time.Millisecond
	}
	return s.Duration
}
func (s Sweep) onAppear() bool { return s.OnAppear }
func (Sweep) layer() fxLayer   { return fxOver }
func (Sweep) motion() bool     { return true }

// at is where the head is (radians, from the top, clockwise) and how
// bright the ring is, t into it: in and out at the ends.
func (s Sweep) at(t time.Duration) (angle, v float32) {
	d := s.duration()
	if t < 0 || t >= d {
		return 0, 0
	}
	u := float32(t) / float32(d)
	e := u * u * (3 - 2*u) // smooth start and stop
	return -math.Pi/2 + 2*math.Pi*e, float32(math.Sin(math.Pi * float64(u)))
}

func (s Sweep) paint(l *render.List, n *node, r render.Rect, sc float32, t time.Duration, k, op float32) {
	angle, v := s.at(t)
	v *= k
	if v <= 0 {
		return
	}
	w := s.Width
	if w <= 0 {
		w = max(n.style.BorderWidth, 2)
	}
	c := s.Color.WithAlpha(s.Color.A * v)
	// Round the centre from the head backwards: the head, its tail,
	// nothing. (Conic t runs clockwise from BorderAngle, so the tail
	// is where t is near 1.)
	l.AddQuad(render.Quad{Rect: r, Radii: scaled(n.style.Radius, sc), Opacity: op, BorderWidth: w * sc,
		Border: Transparent.r(), Border2: Transparent.r(), Border3: c.r(), BorderStops: 3,
		BorderAngle: angle, BorderConic: true})
}

// Pop bumps the element's size up a little (Scale, default 1.04) and
// settles it back: a nudge, as when something arrives.
type Pop struct {
	Scale    float32
	Duration time.Duration // default 240 ms
	OnAppear bool
}

func (p Pop) duration() time.Duration {
	if p.Duration <= 0 {
		return 240 * time.Millisecond
	}
	return p.Duration
}
func (p Pop) onAppear() bool { return p.OnAppear }
func (Pop) layer() fxLayer   { return fxUnder }
func (Pop) motion() bool     { return true }
func (Pop) paint(*render.List, *node, render.Rect, float32, time.Duration, float32, float32) {
}

// scaleAt: up quickly (a third of the way), then back, easing in.
func (p Pop) scaleAt(t time.Duration, k float32) float32 {
	d := p.duration()
	if t < 0 || t >= d {
		return 1
	}
	s := p.Scale
	if s == 0 {
		s = 1.04
	}
	u := float32(t) / float32(d)
	var v float32
	if u < 1.0/3 {
		v = easeOut(u * 3)
	} else {
		w := (u - 1.0/3) * 1.5
		v = 1 - w*w
	}
	return 1 + (s-1)*v*k
}

// effectsStrength is how strongly effects play in c: 0 not at all.
func (c *frameCtx) effectsStrength() float32 {
	lv := EffectsFull
	if c.win != nil {
		lv = c.win.effects
	}
	if c.reduced && lv == EffectsFull {
		lv = EffectsSubtle
	}
	switch lv {
	case EffectsOff:
		return 0
	case EffectsSubtle:
		return 0.5
	}
	return 1
}

// startEffects starts the element's effects whose triggers changed (in
// restyle: fresh says it has just appeared).
func (n *node) startEffects(c *frameCtx, fresh bool) {
	fxs := n.el.effects
	if len(fxs) == 0 {
		n.effectRuns = nil
		return
	}
	if len(n.effectRuns) != len(fxs) { // new ones start from their triggers as they are
		old := n.effectRuns
		n.effectRuns = make([]fxRun, len(fxs))
		for i := range n.effectRuns {
			if i < len(old) {
				n.effectRuns[i] = old[i]
			} else {
				n.effectRuns[i].trigger = fxs[i].trigger
			}
		}
	}
	on := c.effectsStrength() > 0
	for i, e := range fxs {
		run := &n.effectRuns[i]
		play := e.trigger != run.trigger && e.trigger != ""
		if fresh && e.fx.onAppear() && e.trigger != "" {
			play = true
		}
		if e.trigger == "" && run.trigger != "" {
			run.start = time.Time{} // "" again: it stops
		}
		run.trigger = e.trigger
		if play && on && !(c.reduced && e.fx.motion()) {
			run.start = c.now
		}
	}
}

// stepEffects ends effects that have run their course; it reports whether
// any are still running.
func (n *node) stepEffects(now time.Time) bool {
	running := false
	for i := range n.effectRuns {
		run := &n.effectRuns[i]
		if run.start.IsZero() || i >= len(n.el.effects) {
			continue
		}
		if now.Sub(run.start) >= n.el.effects[i].fx.duration() {
			run.start = time.Time{}
			continue
		}
		running = true
	}
	return running
}

// paintEffects draws the running effects of a layer.
func (n *node) paintEffects(l *render.List, c *frameCtx, r render.Rect, op float32, at fxLayer) {
	k := c.effectsStrength()
	for i := range n.effectRuns {
		run := n.effectRuns[i]
		if run.start.IsZero() || i >= len(n.el.effects) || k == 0 || n.el.effects[i].fx.layer() != at {
			continue
		}
		n.el.effects[i].fx.paint(l, n, r, c.scale, c.now.Sub(run.start), k, op)
	}
}

// effectScale is how much the running effects scale the element.
func (n *node) effectScale(c *frameCtx) float32 {
	s := float32(1)
	if len(n.effectRuns) == 0 {
		return s
	}
	k := c.effectsStrength()
	for i, run := range n.effectRuns {
		if !run.start.IsZero() && i < len(n.el.effects) && k > 0 {
			s *= n.el.effects[i].fx.scaleAt(c.now.Sub(run.start), k)
		}
	}
	return s
}

// ------------------------------------------------------------- shadows --

// shadowAnim animates a list of shadows: pairs of the same index move
// between each other; one with no partner fades in or out from a
// transparent copy of itself.
type shadowAnim struct {
	from, to, cur []Shadow
	start         time.Time
	dur           time.Duration
	init          bool
}

func shadowsEqual(a, b []Shadow) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (a *shadowAnim) target(s []Shadow, d time.Duration, now time.Time) {
	if !a.init || d <= 0 {
		a.from, a.to, a.cur, a.init, a.dur = s, s, s, true, 0
		return
	}
	if shadowsEqual(s, a.to) {
		return
	}
	a.from, a.to, a.start, a.dur = a.cur, s, now, d
}

func (a *shadowAnim) step(now time.Time) bool {
	if a.dur == 0 || shadowsEqual(a.cur, a.to) {
		a.cur = a.to
		return false
	}
	t := float32(now.Sub(a.start)) / float32(a.dur)
	if t >= 1 {
		a.cur, a.dur = a.to, 0
		return false
	}
	e := easeOut(t)
	n := max(len(a.from), len(a.to))
	cur := make([]Shadow, n)
	for i := range n {
		var f, g Shadow
		switch {
		case i < len(a.from) && i < len(a.to):
			f, g = a.from[i], a.to[i]
		case i < len(a.from):
			f = a.from[i]
			g = f
			g.Color = f.Color.WithAlpha(0)
		default:
			g = a.to[i]
			f = g
			f.Color = g.Color.WithAlpha(0)
		}
		cur[i] = Shadow{
			X: f.X + (g.X-f.X)*e, Y: f.Y + (g.Y-f.Y)*e,
			Blur: f.Blur + (g.Blur-f.Blur)*e, Spread: f.Spread + (g.Spread-f.Spread)*e,
			Color: f.Color.Mix(g.Color, e), Inset: g.Inset,
		}
	}
	a.cur = cur
	return true
}
