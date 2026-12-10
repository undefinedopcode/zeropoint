package zeropoint

import (
	"math"
	"os"
	"runtime"
	"time"
)

// Elastic scrolling, as macOS's: a touchpad drag past a scroll
// container's end stretches it (with more resistance the further it
// goes), and lifting the fingers springs it back; a kinetic scroll that
// reaches an end bounces. Only where the content can scroll along that
// axis. On by default on macOS; ZP_ELASTIC_SCROLL=1 or 0 says otherwise.
var elasticScroll = func() bool {
	switch os.Getenv("ZP_ELASTIC_SCROLL") {
	case "1":
		return true
	case "0":
		return false
	}
	return runtime.GOOS == "darwin"
}()

const (
	rubberCoeff = 0.55 // UIKit's: how hard the band pulls
	springOmega = 11   // the spring's angular frequency (critically damped): ~0.45s to settle
	springStill = 0.4  // physical pixels: closer than this, at rest
)

// stretch is one axis's overscroll: raw is how far the fingers have gone
// past the end (physical pixels, negative before the start), off the
// distance shown (the band's resistance applied), v its speed springing.
type stretch struct {
	raw, off, v float32
	springing   bool
}

// rubber is how far content dragged x past its end shows, in a view dim
// long: about x at first, never more than dim.
func rubber(x, dim float32) float32 {
	if dim <= 0 {
		return 0
	}
	a := float32(math.Abs(float64(x)))
	s := (1 - 1/(a*rubberCoeff/dim+1)) * dim
	if x < 0 {
		return -s
	}
	return s
}

// unrubber is rubber's inverse: the drag that shows off.
func unrubber(off, dim float32) float32 {
	a := float32(math.Abs(float64(off)))
	if dim <= 0 || a >= dim {
		return 0
	}
	x := (1/(1-a/dim) - 1) * dim / rubberCoeff
	if off < 0 {
		return -x
	}
	return x
}

// drag moves the axis (offset a, scrolling span, view dim long) by d
// physical pixels of a touchpad drag: into the overscroll first, if
// stretched, then the content, then past its end into the band. It
// reports whether anything moved.
func (s *stretch) drag(a *floatAnim, d, span, dim float32) bool {
	if s.springing { // the fingers catch it where it is
		s.raw, s.springing, s.v = unrubber(s.off, dim), false, 0
	}
	if s.raw != 0 {
		r := s.raw + d
		if r == 0 || (r < 0) != (s.raw < 0) {
			s.raw, d = 0, r // back past the end: the rest scrolls
		} else {
			s.raw, d = r, 0
		}
	}
	before, beforeOff := a.to, s.off
	if d != 0 {
		to := a.to + d
		switch {
		case to < 0:
			s.raw, to = to, 0
		case to > span:
			s.raw, to = to-span, span
		}
		a.jump(to)
	}
	s.off = rubber(s.raw, dim)
	return a.to != before || s.off != beforeOff
}

// release springs a stretched axis back (the fingers lifted).
func (s *stretch) release() {
	s.raw = 0
	if s.off != 0 {
		s.springing, s.v = true, 0
	}
}

// bounce starts the band at the end the content reached moving at v
// (physical pixels per second): out, and back.
func (s *stretch) bounce(v, dim float32) {
	lim := springOmega * math.E * dim * 0.12 // out at most an eighth of the view
	v = max(-lim, min(v, lim))
	s.raw, s.springing, s.v = 0, true, v
}

// step advances the spring by dt seconds (exactly, as a critically damped
// one); it reports whether it's still moving.
func (s *stretch) step(dt float32) bool {
	if !s.springing {
		return false
	}
	if dt > 0 {
		w := float32(springOmega)
		e := float32(math.Exp(float64(-w * dt)))
		x0, v0 := s.off, s.v
		s.off = (x0 + (v0+w*x0)*dt) * e
		s.v = (v0 - w*(v0+w*x0)*dt) * e
	}
	if math.Abs(float64(s.off)) < springStill && math.Abs(float64(s.v)) < 20 {
		*s = stretch{}
		return false
	}
	return true
}

// stretched reports whether n shows overscroll.
func (n *node) stretched() bool { return n.ox.off != 0 || n.oy.off != 0 }

// springs advances n's overscroll springs; it reports whether they move.
func (n *node) springs(now time.Time) bool {
	if !n.ox.springing && !n.oy.springing {
		n.slast = now
		return false
	}
	if n.slast.IsZero() { // it starts now
		n.slast = now
		return true
	}
	dt := float32(now.Sub(n.slast).Seconds())
	n.slast = now
	a := n.ox.step(dt)
	b := n.oy.step(dt)
	return a || b
}

// scrollDrag moves n by a touchpad drag of (dx, dy) physical pixels,
// elastically; it reports whether anything moved.
func (n *node) scrollDrag(dx, dy float32) bool {
	moved := false
	if dx != 0 && n.contentW-n.viewW > 0 {
		moved = n.ox.drag(&n.sx, dx, n.contentW-n.viewW, n.viewW) || moved
	}
	if dy != 0 && n.contentH-n.viewH > 0 {
		moved = n.oy.drag(&n.sy, dy, n.contentH-n.viewH, n.viewH) || moved
	}
	return moved
}

// canStretch reports whether n can take a drag of (dx, dy) elastically:
// it scrolls along that axis.
func (n *node) canStretch(dx, dy float32) bool {
	return dy != 0 && n.contentH-n.viewH > 0 || dx != 0 && n.contentW-n.viewW > 0
}

// squash is a scroll bar's thumb (length, at pos along track) with its
// container stretched off past an end (view long): shorter, against that
// end, as macOS's.
func squash(length, pos, track, off, view, sc float32) (float32, float32) {
	if off == 0 || view <= 0 {
		return length, pos
	}
	l := max(min(length, 2*scrollbarWidth*sc), length-float32(math.Abs(float64(off)))*track/view)
	if off < 0 {
		return l, 0
	}
	return l, track - l
}
