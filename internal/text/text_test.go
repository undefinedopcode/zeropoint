package text

import "testing"

func TestShapeAndRasterize(t *testing.T) {
	s := New(512)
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
			ink += int(s.Atlas.Pix[y*s.Atlas.W+x])
		}
		if ink == 0 {
			t.Fatalf("H bitmap row %d of %d is blank", y-slot.y, slot.h)
		}
	}
}
