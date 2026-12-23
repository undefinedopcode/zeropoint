package render

import "testing"

func fills(l *List) (out []float32) {
	for _, b := range l.Batches {
		if b.Kind == KindQuad {
			for _, q := range l.Quads[b.Start:b.End] {
				out = append(out, q.Fill.R)
			}
		}
	}
	return out
}

func box(n, x, y, w, h float32) Quad {
	return Quad{Rect: Rect{x, y, w, h}, Fill: Color{R: n, A: 1}, Opacity: 1}
}

// What fills a slot is drawn where the slot is, merged or not, clipped as
// it is, and says what's over it.
func TestSlots(t *testing.T) {
	page := &List{}
	page.AddQuad(box(1, 0, 0, 100, 100))
	page.PushClip(Clip{Rect: Rect{0, 0, 100, 40}})
	page.AddSlot("a", Rect{10, 10, 50, 50})
	page.PopClip()
	page.AddQuad(box(3, 0, 0, 100, 20))
	page.AddSlot("gone", Rect{0, 0, 5, 5})

	l := &List{}
	l.AddQuad(box(0, 0, 0, 300, 300))
	m := l.Mark()
	l.Append(page, 100, 100)
	c := l.Covers(m)
	if len(c) != 1 || len(c["a"]) != 1 || c["a"][0] != (Rect{110, 110, 50, 10}) {
		t.Errorf("covers %v", c)
	}
	l.Fill(m, func(s Slot) bool {
		if s.Key != "a" {
			return false
		}
		if s.Rect != (Rect{110, 110, 50, 50}) {
			t.Errorf("the slot at %v", s.Rect)
		}
		l.AddQuad(box(2, s.Rect.X, s.Rect.Y, s.Rect.W, s.Rect.H))
		l.AddGlyph(Glyph{Rect: Rect{115, 125, 5, 5}})
		return true
	})
	l.AddQuad(box(4, 0, 0, 1, 1))
	check := func(when string) {
		t.Helper()
		f := fills(l)
		if len(f) != 5 {
			t.Fatalf("%s: drawn %v", when, f)
		}
		for i, v := range f {
			if v != float32(i) {
				t.Fatalf("%s: drawn %v", when, f)
			}
		}
	}
	check("filled")
	if len(l.Slots) != 0 {
		t.Error("slots left")
	}
	for _, q := range l.Quads {
		if q.Fill.R == 2 && q.Clip.Rect != (Rect{100, 100, 100, 40}) {
			t.Errorf("clipped to %v", q.Clip.Rect)
		}
	}
	l.Merge()
	check("merged")
}
