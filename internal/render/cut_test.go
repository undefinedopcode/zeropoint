package render

import "testing"

// Cut takes what's after a mark, splitting a batch that ran across it,
// and Append puts it back as it was.
func TestCut(t *testing.T) {
	var l List
	l.AddQuad(Quad{Rect: Rect{0, 0, 1, 1}})
	m := l.Mark()
	l.AddQuad(Quad{Rect: Rect{1, 0, 1, 1}})
	ly := l.BeginLayer(Rect{0, 0, 9, 9})
	l.AddQuad(Quad{Rect: Rect{2, 0, 1, 1}})
	l.EndLayer(ly, 0.5)
	n := len(l.Batches)
	c := l.Cut(m)
	if len(l.Quads) != 1 || len(l.Layers) != 0 || len(l.Batches) != 1 || l.Batches[0] != (Batch{KindQuad, 0, 1}) {
		t.Fatalf("left: %d quads, batches %v", len(l.Quads), l.Batches)
	}
	want := []Batch{{KindQuad, 0, 1}, {KindLayerBegin, 0, 1}, {KindQuad, 1, 2}, {KindLayerEnd, 0, 1}}
	if len(c.Batches) != len(want) {
		t.Fatalf("cut: %v", c.Batches)
	}
	for i := range want {
		if c.Batches[i] != want[i] {
			t.Errorf("cut batch %d: %v, want %v", i, c.Batches[i], want[i])
		}
	}
	l.Append(c, 0, 0)
	if len(l.Quads) != 3 || l.Quads[2].Rect.X != 2 || len(l.Batches) != n+1 {
		t.Errorf("put back: %d quads, batches %v", len(l.Quads), l.Batches)
	}
}
