package zeropoint

import (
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

// Effect is a one-shot effect played on an element (El.Effect).
type Effect interface {
	duration() time.Duration
	onAppear() bool
	// paint draws the effect at t into its run, k its strength (0-1].
	paint(l *render.List, n *node, r render.Rect, sc float32, t time.Duration, k, op float32)
}

// Effect plays fx each time trigger changes (a focus count, a pane's ID:
// whatever says "again"); not when the element first appears, unless fx
// says to, nor while trigger is "". The element needs an ID or Key, so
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
	v := g.level(t) * k
	if v <= 0 {
		return
	}
	g = g.withDefaults()
	sp := g.Spread * v * sc
	radii := scaled(n.style.Radius, sc)
	l.AddShadow(render.Shadow{
		Rect:    render.Rect{X: r.X - sp, Y: r.Y - sp, W: r.W + 2*sp, H: r.H + 2*sp},
		Radius:  max(radii[0], radii[1]) + sp,
		Color:   g.Color.WithAlpha(g.Color.A * v).r(),
		Sigma:   g.Blur * sc / 2,
		Opacity: op,
	})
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
		run.trigger = e.trigger
		if play && on {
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

// paintEffects draws the running effects, under the element.
func (n *node) paintEffects(l *render.List, c *frameCtx, r render.Rect, op float32) {
	k := c.effectsStrength()
	for i := range n.effectRuns {
		run := n.effectRuns[i]
		if run.start.IsZero() || i >= len(n.el.effects) || k == 0 {
			continue
		}
		n.el.effects[i].fx.paint(l, n, r, c.scale, c.now.Sub(run.start), k, op)
	}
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
			Color: f.Color.Mix(g.Color, e),
		}
	}
	a.cur = cur
	return true
}
