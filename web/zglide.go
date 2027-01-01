package web

import (
	"math"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// Scrolling that takes time. A wheel's notch, a key or a script's smooth
// scroll eases to where it goes as Chrome's does (its
// ScrollOffsetAnimationCurve): in and out over a tenth to a fifth of a
// second, the longer it goes the sooner; turned again on the way, it goes
// on at the speed it has to where it goes now. A touchpad let go while
// moving glides on, slowing down.

// glide is one container's scrolling (n nil: the viewport's), its offsets
// across and down.
type glide struct {
	n        *dom.Node
	from, to [2]float32
	turned   time.Time // when it was last sent somewhere
	dur      time.Duration
	c1       float64    // the curve's first control point's y (its speed at the start)
	at       [2]float32 // where it last put the container
	script   bool       // a script's: it scrolls what's hidden too
	v        [2]float32 // a touchpad's, let go: px a second (to, dur, c1 unused)
	told     *scrollWait
}

// scrollWait is a script waiting for its scrolling to be over: the
// promise its call gave.
type scrollWait struct {
	left int  // glides on their way
	cut  bool // one was stopped, or sent elsewhere
	made bool // the call's done
	over func(cut bool)
}

// ended takes a glide off w (nil: nobody's waiting).
func (w *scrollWait) ended(cut bool) {
	if w == nil {
		return
	}
	w.left--
	w.cut = w.cut || cut
	if w.left == 0 && w.made {
		w.over(w.cut)
	}
}

const (
	glideTau  = 0.325 // seconds for a touchpad's speed to fall to 1/e
	glideStop = 20    // px a second: slower than this, it stops
)

// larger is the one of x and y that's further from 0.
func larger(v [2]float32) float64 {
	if math.Abs(float64(v[0])) > math.Abs(float64(v[1])) {
		return float64(v[0])
	}
	return float64(v[1])
}

func sub2(a, b [2]float32) [2]float32 { return [2]float32{a[0] - b[0], a[1] - b[1]} }

// glideTime is how long a wheel or a key takes to scroll by d: 200ms up
// to 120px, down to 100ms from 480.
func glideTime(d float64) time.Duration {
	frames := 12 - (math.Abs(d)-120)*6/360
	return time.Duration(max(6, min(12, frames)) / 60 * float64(time.Second))
}

// smoothTime is how long a script's smooth scroll takes.
func smoothTime(d float64) time.Duration {
	return time.Duration(min(math.Sqrt(math.Abs(d))/60, 0.72) * float64(time.Second))
}

// ease is cubic-bezier(0.42, c1, 0.58, 1) at p of the way, and its slope.
func ease(c1, p float64) (v, slope float64) {
	if p <= 0 {
		return 0, c1 / 0.42
	}
	if p >= 1 {
		return 1, 0
	}
	const x1, x2 = 0.42, 0.58
	bez := func(a, b, t float64) float64 { return ((1-3*b+3*a)*t+(3*b-6*a))*t*t + 3*a*t }
	der := func(a, b, t float64) float64 { return (3*(1-3*b+3*a)*t+2*(3*b-6*a))*t + 3*a }
	t := p
	for range 8 {
		d := bez(x1, x2, t) - p
		if math.Abs(d) < 1e-7 {
			break
		}
		t -= d / der(x1, x2, t) // (its slope across is never near 0)
	}
	return bez(c1, 1, t), der(c1, 1, t) / der(x1, x2, t)
}

// when is where the glide is at now, its speed (px a second, along the
// way it goes furthest), and whether it's there.
func (g *glide) when(now time.Time) (at [2]float32, speed float64, done bool) {
	t := max(0, now.Sub(g.turned))
	if g.v != [2]float32{} {
		k := math.Exp(-t.Seconds() / glideTau)
		for i := range at {
			at[i] = g.from[i] + g.v[i]*glideTau*float32(1-k)
		}
		speed = larger(g.v) * k
		return at, speed, math.Abs(speed) < glideStop
	}
	if t >= g.dur {
		return g.to, 0, true
	}
	v, slope := ease(g.c1, float64(t)/float64(g.dur))
	d := sub2(g.to, g.from)
	for i := range at {
		at[i] = g.from[i] + d[i]*float32(v)
	}
	return at, slope * larger(d) / g.dur.Seconds(), false
}

// send turns the glide, now, to where to, keeping its speed.
func (g *glide) send(to [2]float32, now time.Time, long func(d float64) time.Duration) {
	at, speed, done := g.when(now)
	if done {
		speed = 0
	}
	d := larger(sub2(to, at))
	dur, slope := long(d), 0.0
	if math.Abs(d) < 0.01 {
		dur = 0
	} else if speed != 0 {
		// No longer than its speed makes reasonable.
		if most := d / speed * 2.5; most >= 0 {
			dur = min(dur, time.Duration(most*float64(time.Second)))
		}
		slope = max(-1000, min(1000, speed*dur.Seconds()/d))
	}
	*g = glide{n: g.n, script: g.script, from: at, to: to, turned: now, dur: dur, c1: 0.42 * slope, at: g.at, told: g.told}
}

// offsetOf is where container n (nil: the viewport) is scrolled to.
func (z *Zero) offsetOf(n *dom.Node) [2]float32 {
	if n == nil {
		return [2]float32{z.scrollX, z.scrollY}
	}
	if z.page != nil && !z.fieldAt(n).typedIn() {
		return z.page.ScrollAt(n)
	}
	return z.scrolls[n]
}

// inReach is offset o kept to where container n goes.
func (z *Zero) inReach(n *dom.Node, o [2]float32, script bool) [2]float32 {
	if z.page == nil {
		return o
	}
	if f := z.fieldAt(n); n != nil && f.typedIn() {
		mx, my := z.fieldReach(f)
		return [2]float32{layout.Within(o[0], mx), layout.Within(o[1], my)}
	}
	if n != nil {
		return z.page.ScrollIn(n, o, script)
	}
	return [2]float32{max(-z.page.Left, min(o[0], z.maxX())), max(0, min(o[1], z.page.Height-z.laid.h))}
}

// putAt scrolls container n to o; it reports whether that moved it.
func (z *Zero) putAt(n *dom.Node, o [2]float32, script bool) bool {
	z.leftStart(n)
	if !script {
		z.wentBy(n, z.offsetOf(n), o)
	}
	if n == nil {
		x := z.scrollToX(o[0])
		return z.scrollTo(o[1]) || x
	}
	if f := z.fieldAt(n); f.typedIn() {
		return z.easeField(f, o)
	}
	if z.page == nil || !z.page.ScrollPut(n, o, script) {
		return false
	}
	z.scrolledIn(n)
	z.restyled()
	return true
}

// eases says whether scrolling may take time: the page is being shown,
// and its user hasn't asked for less motion.
func (z *Zero) eases() bool { return !z.reduced && z.paints > 0 }

// glideOf is container n's scrolling, if it's on its way.
func (z *Zero) glideOf(n *dom.Node) *glide {
	for _, g := range z.glides {
		if g.n == n {
			return g
		}
	}
	return nil
}

// bound is where container n is going, or is.
func (z *Zero) bound(n *dom.Node) [2]float32 {
	if g := z.glideOf(n); g != nil {
		if g.v != [2]float32{} {
			at, _, _ := g.when(z.clock())
			return z.inReach(n, at, g.script)
		}
		return g.to
	}
	return z.offsetOf(n)
}

// sent is where a script scrolled container n to: where it's going, or
// is.
func (z *Zero) sent(n *dom.Node) [2]float32 {
	if g := z.glideOf(n); g != nil && z.smoothing {
		return g.to
	}
	return z.scrolls[n]
}

// glideTo sends container n to o, taking its time over it; it reports
// whether it has anywhere to go.
func (z *Zero) glideTo(n *dom.Node, o [2]float32, long func(d float64) time.Duration) bool {
	o = z.inReach(n, o, z.smoothing)
	cur := z.offsetOf(n)
	if !z.eases() {
		z.stopGlide(n)
		return z.putAt(n, o, z.smoothing)
	}
	now := z.clock()
	g := z.glideOf(n)
	if g == nil {
		if o == cur {
			return false
		}
		g = &glide{n: n, from: cur, to: cur, at: cur, turned: now}
		z.glides = append(z.glides, g)
	}
	g.script = z.smoothing
	if w := z.scrollWait; g.told != w || w == nil {
		g.told.ended(true)
		if g.told = w; w != nil {
			w.left++
		}
	}
	g.send(o, now, long)
	z.changed()
	z.redraw()
	return true
}

// fling lets container n go on at v px a second.
func (z *Zero) fling(n *dom.Node, v [2]float32) {
	z.stopGlide(n)
	if !z.eases() || math.Abs(larger(v)) < 3*glideStop {
		return
	}
	at := z.offsetOf(n)
	z.glides = append(z.glides, &glide{n: n, from: at, at: at, turned: z.clock(), v: v})
	z.changed()
	z.redraw()
}

// stopGlide leaves container n where it is.
func (z *Zero) stopGlide(n *dom.Node) { z.endGlide(n, true) }

// endGlide ends container n's glide, cut short or having got there.
func (z *Zero) endGlide(n *dom.Node, cut bool) {
	for i, g := range z.glides {
		if g.n == n {
			z.glides = append(z.glides[:i:i], z.glides[i+1:]...)
			g.told.ended(cut)
			return
		}
	}
}

// stepGlides moves what's on its way to where it is at now (a frame's).
func (z *Zero) stepGlides(now time.Time) {
	if len(z.glides) == 0 || z.page == nil {
		return
	}
	for _, g := range append([]*glide(nil), z.glides...) {
		if d := sub2(z.offsetOf(g.n), g.at); math.Abs(larger(d)) > 1 {
			z.stopGlide(g.n) // (the page has put it elsewhere)
			z.gestureRest()
			continue
		}
		at, _, done := g.when(now)
		in := z.inReach(g.n, at, g.script)
		if g.v != [2]float32{} && in[0] != at[0] && in[1] != at[1] {
			done = true // (at its end)
		} else if g.v != [2]float32{} {
			for i := range in {
				done = done || g.v[i] != 0 && in[i] != at[i] && g.v[1-i] == 0
			}
		}
		z.putAt(g.n, in, g.script)
		g.at = z.offsetOf(g.n)
		if done {
			z.endGlide(g.n, false)
			if z.gesture == nil || z.gesture.n != g.n || !z.gesture.has {
				z.scrollEnded(g.n)
			}
			z.gestureRest()
		}
	}
}

// gliding says whether anything in the page or its frames is on its way.
func (z *Zero) gliding() bool {
	if len(z.glides) > 0 {
		return true
	}
	for _, f := range z.frames {
		if f.child.gliding() {
			return true
		}
	}
	return false
}
