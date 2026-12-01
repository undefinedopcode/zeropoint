package zeropoint

import (
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

func fadeBox(key string) *El {
	content := Col(Text("content " + key)).Key(key).Grow(1).Bg(Hex("#303030"))
	return Col(Col(content).ID("fade").W(Px(200)).H(Px(100)).Crossfade(200 * time.Millisecond)).Padding(20)
}

// A crossfade: the frame its content changes, the old is kept as a
// texture (shown as it was); then drawn under the new as that fades in;
// then dropped, and the window goes idle with nothing kept.
func TestCrossfade(t *testing.T) {
	h := newHarness(t, fadeBox("a"))
	if h.w.animating || len(h.w.list.Layers) != 0 {
		t.Fatal("a layer before any change")
	}
	step(h, fadeBox("a"), 0)
	if h.w.animating {
		t.Fatal("same content faded")
	}
	step(h, fadeBox("b"), 0)
	var kept uint64
	for _, ly := range h.w.list.Layers {
		if ly.Keep != 0 {
			kept = ly.Keep
		}
	}
	if kept == 0 || !h.w.animating {
		t.Fatalf("nothing kept: %+v", h.w.list.Layers)
	}
	step(h, nil, 100*time.Millisecond)
	if len(h.w.list.Kepts) != 1 || h.w.list.Kepts[0].ID != kept || h.w.list.Kepts[0].Opacity != 1 {
		t.Fatalf("midway kepts %+v", h.w.list.Kepts)
	}
	newOp := float32(-1)
	for _, ly := range h.w.list.Layers {
		newOp = ly.Opacity
	}
	if newOp <= 0 || newOp >= 1 {
		t.Fatalf("new content at %v", newOp)
	}
	step(h, nil, 150*time.Millisecond)
	if len(h.w.list.Drop) != 1 || h.w.list.Drop[0] != kept || len(h.w.list.Kepts) != 0 {
		t.Fatalf("not dropped: drop %v kepts %v", h.w.list.Drop, h.w.list.Kepts)
	}
	step(h, nil, 16*time.Millisecond)
	if h.w.animating || len(h.w.list.Drop) != 0 || len(h.w.list.Layers) != 0 {
		t.Fatalf("after: animating %v drop %v layers %v", h.w.animating, h.w.list.Drop, h.w.list.Layers)
	}
	// Effects off: no fade at all.
	h.w.SetEffects(EffectsOff)
	step(h, fadeBox("c"), 0)
	if h.w.animating || len(h.w.list.Layers) != 0 {
		t.Fatal("faded with effects off")
	}
}

// Saturation and Brightness of 1 cost nothing; otherwise the element's
// drawn in a layer composited through them, and they transition.
func TestGroupColour(t *testing.T) {
	box := func(sat, bright float32) *El {
		return Col(Col(Text("hi")).ID("g").W(Px(100)).H(Px(50)).Bg(Hex("#3080ff")).
			Saturation(sat).Brightness(bright).Transition(200 * time.Millisecond)).Padding(20)
	}
	h := newHarness(t, box(1, 1))
	if len(h.w.list.Layers) != 0 {
		t.Fatal("a layer at 1, 1")
	}
	step(h, box(0, 0.5), 0)
	step(h, nil, 100*time.Millisecond)
	if len(h.w.list.Layers) != 1 {
		t.Fatalf("layers %+v", h.w.list.Layers)
	}
	ly := h.w.list.Layers[0]
	if ly.Saturation <= 0 || ly.Saturation >= 1 || ly.Brightness <= 0.5 || ly.Brightness >= 1 {
		t.Fatalf("midway %+v", ly)
	}
	step(h, nil, 150*time.Millisecond)
	if ly := h.w.list.Layers[0]; ly.Saturation != 0 || ly.Brightness != 0.5 || h.w.animating {
		t.Fatalf("end %+v", ly)
	}
	_ = render.Layer{}
}

// CrossfadeOn: pages in a stack, one shown; switching fades from the page
// just hidden (painted as it was, into the texture) to the one shown.
func TestCrossfadeOn(t *testing.T) {
	pages := func(cur string) *El {
		var kids []*El
		for _, k := range []string{"a", "b"} {
			kids = append(kids, Col(Text("page "+k)).Key(k).Grow(1).Bg(Hex("#303030")).Invisible(k != cur))
		}
		return Col(Stack(kids...).W(Px(200)).H(Px(100)).CrossfadeOn(cur, 120*time.Millisecond)).Padding(20)
	}
	h := newHarness(t, pages("a"))
	step(h, pages("a"), 0)
	if h.w.animating || len(h.w.list.Layers) != 0 {
		t.Fatal("faded with no change")
	}
	glyphsA := len(h.w.list.Glyphs)
	step(h, pages("b"), 0)
	var kept bool
	for _, ly := range h.w.list.Layers {
		kept = kept || ly.Keep != 0
	}
	// The hidden page a is in the texture, and b drawn too (in the layer
	// at 0): both pages' glyphs.
	if !kept || len(h.w.list.Glyphs) <= glyphsA {
		t.Fatalf("kept %v glyphs %d (one page %d)", kept, len(h.w.list.Glyphs), glyphsA)
	}
	step(h, nil, 60*time.Millisecond)
	if len(h.w.list.Kepts) != 1 {
		t.Fatalf("kepts %v", h.w.list.Kepts)
	}
	step(h, nil, 80*time.Millisecond)
	step(h, nil, 16*time.Millisecond)
	if h.w.animating || len(h.w.list.Layers) != 0 {
		t.Fatal("still fading")
	}
}
