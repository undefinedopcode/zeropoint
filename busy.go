package zeropoint

import (
	"math"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// Busy indicators: a Spinner for work of unknown length, and Skeleton
// blocks standing in for content that hasn't arrived. Both animate only
// while they're shown; with reduced motion they breathe in place
// instead of moving.

// spinPeriod is a spinner's turn; shimmerPeriod a skeleton's sweep.
const (
	spinPeriod    = 900 * time.Millisecond
	shimmerPeriod = 1600 * time.Millisecond
)

// Spinner is a ring with a bright arc going round it, size across, in
// the accent; with a label, the label beside it (dimmed).
func Spinner(t *Theme, size float32, label string) *El {
	c, track := t.Accent, t.Border
	if t.spec().mac {
		return spinnerLabel(t, macSpinner(t, size), label)
	}
	ring := Canvas(func(p *Painter) {
		w, h := p.Size()
		d := min(w, h)
		x, y := (w-d)/2, (h-d)/2
		lw := max(1.5, d/9)
		r := p.rect(x, y, d, d)
		radii := scaled([4]float32{d / 2, d / 2, d / 2, d / 2}, p.sc)
		p.l.AddQuad(render.Quad{Rect: r, Radii: radii, Border: track.r(), BorderWidth: lw * p.sc, Opacity: p.op})
		angle, op := spinnerAt(p.Now(), p.c.reduced)
		// The arc, half round: nothing for the first half, then the accent
		// rising to its head (conic t runs clockwise from BorderAngle, the
		// head where t is near 1).
		p.l.AddQuad(render.Quad{Rect: r, Radii: radii, Opacity: p.op * op, BorderWidth: lw * p.sc,
			Border: Transparent.r(), Border2: c.WithAlpha(0).r(), Border3: c.r(), BorderStops: 3,
			BorderAngle: angle, BorderConic: true})
		p.Animate()
	}).W(Px(size)).H(Px(size)).Shrink(0).widget("spinner")
	return spinnerLabel(t, ring, label)
}

func spinnerLabel(t *Theme, ring *El, label string) *El {
	if label == "" {
		return ring
	}
	return Row(ring, Text(label).Fg(t.TextDim)).Gap(8).Align(Center).widget("spinner-labelled")
}

// macSpinner is macOS's spinner: twelve spokes in the label's color,
// fading behind the brightest as it steps round once a second (still,
// with reduced motion).
func macSpinner(t *Theme, size float32) *El {
	fg := t.Text
	return Canvas(func(p *Painter) {
		w, h := p.Size()
		d := min(w, h)
		cx, cy := w/2, h/2
		lw := max(1.5, d/8)
		in, out := d*0.22, d/2-lw/2
		head := 0
		if !p.c.reduced {
			head = int(p.Now().UnixNano()/int64(time.Second/12)) % 12
		}
		for i := range 12 {
			a := float64(i)*math.Pi/6 - math.Pi/2
			age := (head - i + 12) % 12 // 0: the brightest
			op := 1 - 0.82*float32(age)/11
			sx, sy := float32(math.Cos(a)), float32(math.Sin(a))
			p.Line(cx+sx*in, cy+sy*in, cx+sx*out, cy+sy*out, lw, fg.WithAlpha(fg.A*op))
		}
		p.Animate()
	}).W(Px(size)).H(Px(size)).Shrink(0).widget("spinner")
}

// spinnerAt is the arc's angle at now (radians) and its opacity: going
// round, or with reduced motion still, breathing.
func spinnerAt(now time.Time, reduced bool) (angle, op float32) {
	u := float64(now.UnixNano()%int64(spinPeriod)) / float64(spinPeriod)
	if reduced {
		u = float64(now.UnixNano()%int64(2*spinPeriod)) / float64(2*spinPeriod)
		s := math.Sin(math.Pi * u)
		return -math.Pi / 2, float32(0.35 + 0.65*s*s)
	}
	return float32(2*math.Pi*u - math.Pi/2), 1
}

// Skeleton is a placeholder block (size it with W and H) with a light
// sweeping across it. Skeletons' sweeps line up across the window, as if
// one light passed over them all.
func Skeleton(t *Theme) *El {
	base := t.Raise(t.Surface, 0.06)
	shine := t.Raise(base, 0.08)
	return Canvas(func(p *Painter) {
		w, h := p.Size()
		bx, op := shimmerAt(p.Now(), p.c.reduced)
		if op > 0 {
			if bx < 0 { // reduced motion: the whole block, breathing
				p.Rect(0, 0, w, h, shine.WithAlpha(shine.A*op))
			} else {
				// The band, in the window's coordinates: half fading left,
				// half fading right.
				const half = 90
				x := bx - (p.ox / p.sc)
				for _, s := range []struct {
					x    float32
					fade render.Fade
				}{{x - half, render.FadeLeft}, {x, render.FadeRight}} {
					if s.x+half > 0 && s.x < w {
						p.l.AddQuad(render.Quad{Rect: p.rect(s.x, 0, half, h), Fill: shine.r(), Fade: s.fade, Opacity: p.op})
					}
				}
			}
		}
		p.Animate()
	}).Bg(base).Radius(4).MinH(Px(8)).widget("skeleton")
}

// shimmerAt is where the skeletons' band is (logical x in the window) at
// now and how strong; with reduced motion, x < 0 and a breathing
// strength.
func shimmerAt(now time.Time, reduced bool) (x, op float32) {
	u := float64(now.UnixNano()%int64(shimmerPeriod)) / float64(shimmerPeriod)
	if reduced {
		s := math.Sin(math.Pi * u)
		return -1, float32(s * s * 0.6)
	}
	// Across 1600 px, starting off the left edge.
	return float32(-200 + 1800*u), 1
}

// SkeletonText is lines of text not yet arrived: full-width lines, the
// last shorter.
func SkeletonText(t *Theme, lines int) *El {
	col := Col().Gap(8).W(Pct(100)).widget("skeleton-text")
	for i := range lines {
		w := Pct(100)
		if i == lines-1 && lines > 1 {
			w = Pct(60)
		}
		col.Kids(Skeleton(t).W(w).H(Px(t.FontSize)))
	}
	return col
}
