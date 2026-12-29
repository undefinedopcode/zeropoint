package render

import "testing"

func TestSegmentTransforms(t *testing.T) {
	var l List
	l.AddLine(10, 10, 20, 30, 2, Color{1, 1, 1, 1}, 1)
	m := Mark{}
	l.ScaleSince(m, 0, 0, 2)
	q := l.Quads[0]
	if q.Radii != (Radii{20, 20, 40, 60}) || q.BorderWidth != 4 {
		t.Fatalf("scaled %+v", q)
	}
	l.Translate(1, 2)
	if q := l.Quads[0]; q.Radii != (Radii{21, 22, 41, 62}) {
		t.Fatalf("translated %+v", q)
	}
	l.AddCustom(Rect{0, 0, 5, 5}, nil)
	if b := l.Batches[len(l.Batches)-1]; b.Kind != KindCustom || len(l.Batches) != 2 {
		t.Fatalf("batches %+v", l.Batches)
	}
}

func TestShadowBounds(t *testing.T) {
	box := Rect{10, 10, 100, 40}
	in := Shadow{Rect: Rect{10, 12, 100, 40}, Sigma: 4, Inset: true, Box: box}
	if b := in.Bounds(); b != box {
		t.Errorf("inset bounds %v, want the box %v", b, box)
	}
	out := Shadow{Rect: box, Sigma: 4}
	if b := out.Bounds(); b != (Rect{-2, -2, 124, 64}) {
		t.Errorf("outer bounds %v, want the blur's reach", b)
	}
}

// Moving or scaling a list keeps a perspective layer's map: a point
// drawn there before is drawn where it moved to (w's sign kept, though
// the window's origin is behind the eye).
func TestConjugatePerspective(t *testing.T) {
	y := Layer{Transform: [6]float32{-5, -0.4, 0, -3, 3200, 90}, Persp: [3]float32{0.0046, 0, -2}}
	x0, y0, ok := y.Apply(660, 100)
	if !ok {
		t.Fatal("not in front of the eye")
	}
	if _, _, ok := y.Apply(0, 0); ok {
		t.Fatal("the origin should be behind the eye")
	}
	m := y
	m.Conjugate([6]float32{1, 0, 0, 1, 30, -20}) // moved
	if x1, y1, ok := m.Apply(690, 80); !ok || abs32(x1-(x0+30)) > 1e-2 || abs32(y1-(y0-20)) > 1e-2 {
		t.Errorf("moved: %v %v %v, want %v %v", x1, y1, ok, x0+30, y0-20)
	}
	s := y
	s.Conjugate([6]float32{2, 0, 0, 2, 0, 0}) // scaled about the origin
	if x1, y1, ok := s.Apply(1320, 200); !ok || abs32(x1-2*x0) > 1e-2 || abs32(y1-2*y0) > 1e-2 {
		t.Errorf("scaled: %v %v %v, want %v %v", x1, y1, ok, 2*x0, 2*y0)
	}
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// Appending keeps a transformed layer's contents unclipped (they're
// where they are before it's turned): its own clip gets the one it's
// put in.
func TestAppendTurnedLayer(t *testing.T) {
	var src List
	src.AddQuad(Quad{Rect: Rect{0, 0, 10, 10}})
	ly := src.BeginLayer(Rect{})
	src.AddQuad(Quad{Rect: Rect{500, 0, 300, 20}})
	src.Layers[ly].Transform = [6]float32{0, 1, -1, 0, 0, 0}
	src.Layers[ly].Rect = Rect{500, 0, 300, 20}
	src.Layers[ly].Mask = []Image{{Rect: Rect{500, 0, 300, 20}, Clip: NoClip}}
	src.EndLayer(ly, 1)
	var l List
	l.PushClip(Clip{Rect: Rect{0, 0, 600, 300}})
	l.Append(&src, 0, 0)
	if c := l.Quads[0].Clip.Rect; c != (Rect{0, 0, 600, 300}) {
		t.Errorf("outside the layer: clip %v, want the view", c)
	}
	if c := l.Quads[1].Clip.Rect; c == (Rect{0, 0, 600, 300}) {
		t.Errorf("in the turned layer: clipped to the view")
	}
	if c := l.Layers[0].Mask[0].Clip; c != NoClip {
		t.Errorf("the turned layer's mask: clipped to %v", c)
	}
	if c := l.Layers[0].Clip.Rect; c != (Rect{0, 0, 600, 300}) {
		t.Errorf("the layer's clip %v, want the view", c)
	}
}
