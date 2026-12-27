package text

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// A stroked glyph is its outline: wider than the glyph by the stroke, and
// hollow.
func TestStrokeGlyphs(t *testing.T) {
	s := New(512, nil)
	gs := s.Shape("O", Style{Size: 60}).Lines[0].Glyphs
	g := gs[0]
	k := glyphKey{face: g.Face, id: g.ID, size: 60 * 64}
	fill, _ := s.glyph(k)
	k.stroke = 4 * 64
	line, ok := s.glyph(k)
	if !ok || abs(line.w-fill.w-4) > 2 || abs(line.h-fill.h-4) > 2 {
		t.Fatalf("filled %dx%d, stroked %dx%d", fill.w, fill.h, line.w, line.h)
	}
	at := func(x, y int) byte { return s.Atlas.Pix[((line.y+y)*s.Atlas.W+line.x+x)*4+3] }
	if at(line.w/2, line.h/2) != 0 || at(line.w/2, 2) < 200 {
		t.Errorf("middle %d, top edge %d", at(line.w/2, line.h/2), at(line.w/2, 2))
	}
	var l render.List
	l.Reset()
	s.StrokeGlyphs(&l, gs, 10, 100, 1, 0, render.Color{A: 1}, 1)
	if len(l.Glyphs) != 0 {
		t.Error("a stroke of no width drew something")
	}
}

func abs(v int) int { return max(v, -v) }
