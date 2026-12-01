package zeropoint

import (
	"github.com/undefinedopcode/zeropoint/internal/render"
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
