package layout

import "testing"

// Turned in 3D: a card flipped in its parent's 3D space shows its back
// face, not its front; a turn in perspective is wider at the near edge,
// and stays in front of the eye however far it is from the perspective's
// origin.
func TestTransform3D(t *testing.T) {
	p, doc := lay(t, page+`<style>
.scene { width: 160px; height: 120px; perspective: 400px; margin: 20px }
.card { height: 100%; position: relative; transform-style: preserve-3d }
.face { position: absolute; inset: 0; backface-visibility: hidden }
.back { transform: rotateY(180deg) }
</style>
<div class=scene><div class=card id=c1><div class=face id=f1></div><div class="face back" id=b1></div></div></div>
<div class=scene><div class=card id=c2 style="transform: rotateY(180deg)"><div class=face id=f2></div><div class="face back" id=b2></div></div></div>
<div class=scene style="margin-left: 600px"><div class=card id=c3 style="transform: rotateY(50deg)"></div></div>
<div style="width: 200px; height: 200px; transform: rotateY(45deg); transform-style: preserve-3d"><div id=k style="width: 200px; height: 200px; transform: rotateY(-45deg)"></div></div>
<div style="width: 200px; height: 200px; transform: rotateY(45deg)"><div id=f style="width: 200px; height: 200px; transform: rotateY(-45deg)"></div></div>`, 800)
	box := func(id string) *Box {
		b := p.BoxOf(doc.ByID(id))
		if b == nil {
			t.Fatalf("no box for #%s", id)
		}
		return b
	}
	for id, want := range map[string]bool{"f1": false, "b1": true, "f2": true, "b2": false} {
		if got := facesAway(box(id)); got != want {
			t.Errorf("#%s faces away: %v", id, got)
		}
	}
	c := box("c3")
	m, translate, ok := transformOf(c)
	if !ok || translate || m.affine() {
		t.Fatalf("rotateY in perspective: %v (translate %v)", m, translate)
	}
	edge := func(x float32) float64 {
		_, y0, ok0 := m.apply(float64(x), float64(c.Y))
		_, y1, ok1 := m.apply(float64(x), float64(c.Y+c.H))
		if !ok0 || !ok1 {
			t.Fatalf("x %v behind the eye", x)
		}
		return y1 - y0
	}
	if l, r := edge(c.X), edge(c.X+c.W); l <= r || r <= 0 {
		t.Errorf("edges: left %v, right %v", l, r)
	}
	// Turns in the same 3D space undo each other; flattened, they don't.
	if r := rect(t, p, doc, "k"); !near(r[2], 200) {
		t.Errorf("turned back in its parent's 3D space: %v wide", r[2])
	}
	if r := rect(t, p, doc, "f"); !near(r[2], 100) {
		t.Errorf("turned back in a flattened parent: %v wide", r[2])
	}
}
