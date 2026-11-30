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
