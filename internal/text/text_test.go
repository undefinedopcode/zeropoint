package text

import "testing"

func TestShapeAndRasterize(t *testing.T) {
	s := New(512, nil)
	b := s.Shape("Hello, gopu ✓\nsecond line", Style{Size: 16})
	if len(b.Lines) != 2 || b.Width <= 0 || b.LineHeight <= 0 {
		t.Fatalf("bad block: %d lines, width %v, line height %v", len(b.Lines), b.Width, b.LineHeight)
	}
	if len(b.Lines[0].Glyphs) < 12 {
		t.Fatalf("expected glyphs for the first line, got %d", len(b.Lines[0].Glyphs))
	}
	mono := s.Shape("iiii", Style{Family: "monospace", Size: 16})
	wide := s.Shape("MMMM", Style{Family: "monospace", Size: 16})
	if mono.Width != wide.Width {
		t.Errorf("monospace widths differ: %v vs %v", mono.Width, wide.Width)
	}
	g := b.Lines[0].Glyphs[0]
	slot, ok := s.glyph(glyphKey{g.Face, g.ID, b.Lines[0].size, 0})
	if !ok || slot.w == 0 || slot.h == 0 {
		t.Fatalf("H did not rasterize: %+v", slot)
	}
	// An H has ink in every row of its bitmap (both stems run top to
	// bottom), which catches bitmaps written with the wrong stride.
	for y := slot.y; y < slot.y+slot.h; y++ {
		var ink int
		for x := slot.x; x < slot.x+slot.w; x++ {
			ink += int(s.Atlas.Pix[(y*s.Atlas.W+x)*4+3])
		}
		if ink == 0 {
			t.Fatalf("H bitmap row %d of %d is blank", y-slot.y, slot.h)
		}
	}
}

func TestCarets(t *testing.T) {
	s := New(256, nil)
	l := s.Shape("héllo ✓ ffi", Style{Size: 16}).Lines[0]
	if l.Runes != 11 {
		t.Fatalf("runes = %d", l.Runes)
	}
	prev := float32(-1)
	for i := 0; i <= l.Runes; i++ {
		x := l.CaretX(i)
		if x < prev {
			t.Fatalf("caret %d at %v goes backwards from %v", i, x, prev)
		}
		prev = x
	}
	if l.CaretX(l.Runes) != l.Width || l.CaretX(0) != 0 {
		t.Fatalf("ends: %v, %v (width %v)", l.CaretX(0), l.CaretX(l.Runes), l.Width)
	}
	if got := l.RuneAt(l.CaretX(3) + 0.4); got != 3 {
		t.Fatalf("RuneAt near caret 3 = %d", got)
	}
	empty := s.Shape("", Style{Size: 16}).Lines[0]
	if empty.Runes != 0 || empty.CaretX(0) != 0 || empty.RuneAt(50) != 0 {
		t.Fatal("empty line carets")
	}
}

func TestMonospaceAdvancesAreWholePixels(t *testing.T) {
	s := New(256, nil)
	l := s.Shape("does something", Style{Family: "monospace", Size: 13}).Lines[0]
	for i, g := range l.Glyphs {
		if g.X != float32(int(g.X)) {
			t.Fatalf("glyph %d at x=%v, not a whole pixel", i, g.X)
		}
	}
	// Proportional text keeps fractional advances.
	p := s.Shape("does something", Style{Size: 13}).Lines[0]
	frac := false
	for _, g := range p.Glyphs {
		frac = frac || g.X != float32(int(g.X))
	}
	if !frac {
		t.Fatal("proportional text was snapped too")
	}
}
