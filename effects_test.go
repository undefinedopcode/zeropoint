package zeropoint

import (
	"github.com/undefinedopcode/zeropoint/internal/render"
	"math"
	"testing"
	"time"
)

func shadowBox(trigger string, fx Effect, sh ...Shadow) *El {
	b := Col().ID("box").W(Px(100)).H(Px(60)).Radius(8).Bg(Hex("#202020")).Transition(200 * time.Millisecond)
	b.style.Shadows = sh
	if fx != nil {
		b.Effect(trigger, fx)
	}
	return Col(b).Padding(40)
}

// Transition moves shadows: a pair between each other, a new one in from
// transparent; and ends exactly at the target, then stops asking for
// frames.
func TestShadowTransition(t *testing.T) {
	a := Shadow{Y: 2, Blur: 4, Color: Hex("#000000").WithAlpha(0.5)}
	b := Shadow{Y: 10, Blur: 20, Spread: 2, Color: Hex("#3080ff")}
	h := newHarness(t, shadowBox("", nil, a))
	step(h, shadowBox("", nil, b, b), 0)
	step(h, nil, 100*time.Millisecond)
	n := h.node("box")
	cur := n.shadows.cur
	if len(cur) != 2 || cur[0].Y <= a.Y || cur[0].Y >= b.Y || cur[1].Color.A <= 0 || cur[1].Color.A >= 1 || !h.w.animating {
		t.Fatalf("midway %+v", cur)
	}
	step(h, nil, 150*time.Millisecond)
	if !shadowsEqual(n.shadows.cur, []Shadow{b, b}) || h.w.animating {
		t.Fatalf("end %+v, animating %v", n.shadows.cur, h.w.animating)
	}
	// Away again: the extra one fades out, then it's gone.
	step(h, shadowBox("", nil, a), 0)
	step(h, nil, 300*time.Millisecond)
	if !shadowsEqual(n.shadows.cur, []Shadow{a}) {
		t.Fatalf("back %+v", n.shadows.cur)
	}
}

// A glow rises, holds and fades to nothing.
func TestGlowTimeline(t *testing.T) {
	g := Glow{Rise: 100 * time.Millisecond, Hold: 50 * time.Millisecond, Decay: 200 * time.Millisecond}
	ms := func(v int) time.Duration { return time.Duration(v) * time.Millisecond }
	if g.level(0) != 0 || g.level(ms(50)) <= 0.5 || g.level(ms(100)) != 1 || g.level(ms(149)) != 1 {
		t.Fatal("rise and hold")
	}
	if l := g.level(ms(250)); l <= 0 || l >= 0.5 || g.level(ms(350)) != 0 || g.duration() != ms(350) {
		t.Fatalf("decay %v", l)
	}
	if (Glow{}).duration() != ms(320) {
		t.Fatal("defaults")
	}
}

// An effect plays when its trigger changes (not at first, nor for the
// same trigger again), draws under the element while it runs, then the
// window goes idle.
func TestEffectTrigger(t *testing.T) {
	glow := Glow{Color: Hex("#ff8000")}
	h := newHarness(t, shadowBox("a", glow))
	var glowAt render.Shadow
	glowing := func() int {
		n := 0
		for _, s := range h.w.list.Shadows {
			if s.Color.R == 1 && s.Color.B == 0 {
				n, glowAt = n+1, s
			}
		}
		return n
	}
	if h.w.animating || glowing() != 0 {
		t.Fatal("played on appearing")
	}
	step(h, shadowBox("a", glow), 0)
	if h.w.animating {
		t.Fatal("played again for the same trigger")
	}
	step(h, shadowBox("b", glow), 0)
	step(h, nil, 80*time.Millisecond)
	box := h.node("box")
	if !h.w.animating || glowing() != 1 {
		t.Fatalf("not playing: %d", glowing())
	}
	if s := glowAt; s.Rect.X >= box.abs.X || s.Rect.W <= box.abs.W {
		t.Fatalf("not round the box: %+v vs %+v", s.Rect, box.abs)
	}
	full := glowAt.Color.A
	step(h, nil, 300*time.Millisecond)
	if h.w.animating || glowing() != 0 {
		t.Fatal("still going")
	}

	// Subtle: at half strength. Off: not at all.
	h.w.SetEffects(EffectsSubtle)
	step(h, shadowBox("c", glow), 0)
	step(h, nil, 80*time.Millisecond)
	if glowing() != 1 || glowAt.Color.A > full*0.51 {
		t.Fatalf("subtle %v vs %v", glowAt.Color.A, full)
	}
	step(h, nil, time.Second)
	h.w.SetEffects(EffectsOff)
	step(h, shadowBox("d", glow), 0)
	step(h, nil, 80*time.Millisecond)
	if h.w.animating || glowing() != 0 {
		t.Fatal("played with effects off")
	}

	// OnAppear: as it appears, too.
	h.w.SetEffects(EffectsFull)
	step(h, Col(shadowBox("d", glow), Col().ID("new").W(Px(20)).H(Px(20)).Effect("x", Glow{Color: Hex("#ff8000"), OnAppear: true})), 0)
	step(h, nil, 50*time.Millisecond)
	if !h.w.animating || glowing() != 1 {
		t.Fatal("OnAppear didn't play")
	}
}

// Each effect's timeline: starts from nothing (or 1, for Pop's scale),
// and ends exactly at its duration.
func TestEffectTimelines(t *testing.T) {
	ms := func(v int) time.Duration { return time.Duration(v) * time.Millisecond }
	p := Pulse{Period: ms(400), Times: 3}
	if p.duration() != ms(1200) || p.level(0) != 0 || p.level(ms(200)) < 0.99 || p.level(ms(400)) > 0.01 ||
		p.level(ms(600)) < 0.99 || p.level(ms(1200)) != 0 {
		t.Fatal("pulse")
	}
	if (Pulse{Times: -1}).duration() != ms(1800) {
		t.Fatal("pulse: always finite")
	}
	f := Flash{}
	if f.duration() != ms(300) || f.level(0) != 0 || f.level(ms(30)) != 1 || f.level(ms(299)) > 0.01 || f.level(ms(300)) != 0 {
		t.Fatal("flash")
	}
	s := Sweep{}
	if a, v := s.at(0); v != 0 || a != -math.Pi/2 {
		t.Fatal("sweep start")
	}
	if a, v := s.at(ms(350)); v < 0.99 || math.Abs(float64(a-math.Pi/2)) > 0.01 {
		t.Fatalf("sweep halfway: %v %v", a, v)
	}
	if _, v := s.at(ms(700)); v != 0 {
		t.Fatal("sweep end")
	}
	pop := Pop{}
	if pop.scaleAt(0, 1) != 1 || pop.scaleAt(ms(80), 1) < 1.039 || pop.scaleAt(ms(240), 1) != 1 ||
		pop.scaleAt(ms(80), 0.5) > 1.021 {
		t.Fatal("pop")
	}
}

// Each effect plays and draws where it should, then the window goes idle;
// reduced motion skips the ones that move.
func TestEffectsPlay(t *testing.T) {
	accent := Hex("#ff8000")
	cases := []struct {
		name string
		fx   Effect
		draw func(h *harness) bool
	}{
		{"pulse", Pulse{Color: accent, Period: 200 * time.Millisecond, Times: 1}, func(h *harness) bool {
			for _, s := range h.w.list.Shadows {
				if s.Color.R == 1 && s.Color.B == 0 {
					return true
				}
			}
			return false
		}},
		{"flash border", Flash{Color: accent}, func(h *harness) bool {
			return hasQuad(h, func(q render.Quad) bool { return q.Border.R == 1 && q.BorderWidth >= 2 })
		}},
		{"flash background", Flash{Color: accent, Target: FlashBackground}, func(h *harness) bool {
			return hasQuad(h, func(q render.Quad) bool { return q.Fill.R == 1 && q.Fill.B == 0 })
		}},
		{"sweep", Sweep{Color: accent}, func(h *harness) bool {
			return hasQuad(h, func(q render.Quad) bool { return q.BorderConic && q.BorderStops == 3 })
		}},
		{"pop", Pop{Scale: 1.2}, func(h *harness) bool {
			bg := Hex("#202020").r()
			return hasQuad(h, func(q render.Quad) bool { return q.Fill == bg && q.Rect.W > 100*h.w.scale+1 })
		}},
	}
	for _, tc := range cases {
		h := newHarness(t, shadowBox("a", tc.fx))
		step(h, shadowBox("b", tc.fx), 0)
		step(h, nil, 60*time.Millisecond)
		if !h.w.animating || !tc.draw(h) {
			t.Fatalf("%s: not playing", tc.name)
		}
		step(h, nil, 2*time.Second)
		if h.w.animating || tc.draw(h) {
			t.Fatalf("%s: still going", tc.name)
		}
		h.w.SetReducedMotion(true)
		step(h, shadowBox("c", tc.fx), 0)
		step(h, nil, 60*time.Millisecond)
		if moves := tc.fx.motion(); moves == tc.draw(h) {
			t.Fatalf("%s: reduced motion (moves %v)", tc.name, moves)
		}
	}
}

func hasQuad(h *harness, f func(render.Quad) bool) bool {
	for _, q := range h.w.list.Quads {
		if f(q) {
			return true
		}
	}
	return false
}

// Transition moves the drawn border width, the radius and Dim; a gradient
// border goes to the renderer as one.
func TestBorderRadiusDim(t *testing.T) {
	box := func(bw, r, dim float32) *El {
		return Col(Col().ID("box").W(Px(100)).H(Px(60)).Bg(Hex("#202020")).Border(bw, Hex("#808080")).Radius(r).
			Dim(dim).Transition(200*time.Millisecond).BorderGradient(90, Hex("#ff0000"), Hex("#00ff00"), Hex("#0000ff"))).Padding(40)
	}
	h := newHarness(t, box(1, 4, 0))
	n := h.node("box")
	step(h, box(5, 20, 0.6), 0)
	step(h, nil, 100*time.Millisecond)
	if n.bw.cur <= 1 || n.bw.cur >= 5 || n.radius[0].cur <= 4 || n.radius[0].cur >= 20 || n.dim.cur <= 0 || n.dim.cur >= 0.6 {
		t.Fatalf("midway bw %v r %v dim %v", n.bw.cur, n.radius[0].cur, n.dim.cur)
	}
	step(h, nil, 150*time.Millisecond)
	if n.bw.cur != 5 || n.radius[0].cur != 20 || n.dim.cur != 0.6 || h.w.animating {
		t.Fatal("not at the end")
	}
	sc := h.w.scale
	if !hasQuad(h, func(q render.Quad) bool {
		return q.BorderStops == 3 && q.Border.R == 1 && q.Border3.B == 1 && q.BorderWidth == 5*sc && q.Radii[0] == 20*sc
	}) {
		t.Fatal("no gradient border")
	}
	if !hasQuad(h, func(q render.Quad) bool { return q.Fill.A > 0.59 && q.Fill.A < 0.61 && q.Fill.R == 0 }) {
		t.Fatal("no dim")
	}
}

// A trigger back to "" stops its effect; then a new trigger plays it.
func TestEffectStopsOnEmpty(t *testing.T) {
	p := Pulse{Color: Hex("#e8a317"), Times: 3}
	h := newHarness(t, shadowBox("", p))
	step(h, shadowBox("1", p), 0)
	if !h.node("box").effectRuns[0].start.Equal(h.now) || !h.w.animating {
		t.Fatal("didn't start")
	}
	step(h, shadowBox("", p), 100*time.Millisecond)
	if !h.node("box").effectRuns[0].start.IsZero() {
		t.Fatal("still running")
	}
	step(h, nil, 16*time.Millisecond)
	if h.w.animating {
		t.Fatal("still animating")
	}
	step(h, shadowBox("2", p), 0)
	if h.node("box").effectRuns[0].start.IsZero() {
		t.Fatal("didn't play again")
	}
}
