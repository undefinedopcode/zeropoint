package text

import "testing"

// Features turn the font's off: kerning, ligatures.
func TestFeatures(t *testing.T) {
	s := New(1024, nil)
	st := Style{Family: "DejaVu Sans", Size: 40, Weight: 400}
	b := s.Shape("AVAV fi", st)
	if f := b.Lines[0].Glyphs[0].Face; f == nil || f.Describe().Family != "DejaVu Sans" {
		t.Skip("no DejaVu Sans")
	}
	st.Features = "kern 0"
	if k := s.Shape("AVAV fi", st); k.Lines[0].Width <= b.Lines[0].Width {
		t.Errorf("kern 0: %v, kerned %v", k.Lines[0].Width, b.Lines[0].Width)
	}
	st.Features = "liga 0"
	if l := s.Shape("AVAV fi", st); len(l.Lines[0].Glyphs) != len(b.Lines[0].Glyphs)+1 {
		t.Errorf("liga 0: %d glyphs, %d with the ligature", len(l.Lines[0].Glyphs), len(b.Lines[0].Glyphs))
	}
}

// A "g"'s descender crosses an underline's band; an "x" doesn't reach it.
func TestInk(t *testing.T) {
	s := New(1024, nil)
	b := s.Shape("gx", Style{Family: "DejaVu Sans", Size: 20, Weight: 400})
	if len(b.Lines) == 0 || len(b.Lines[0].Glyphs) != 2 || b.Lines[0].Glyphs[0].Face.Describe().Family != "DejaVu Sans" {
		t.Skip("no DejaVu Sans")
	}
	g, x := b.Lines[0].Glyphs[0], b.Lines[0].Glyphs[1]
	x0, x1, ok := s.Ink(g, 2, 3)
	if !ok || x0 < 0 || x1 > g.Advance()+1 || x1-x0 < 2 {
		t.Errorf("g's ink: %v %v %v", x0, x1, ok)
	}
	if _, _, ok := s.Ink(x, 2, 3); ok {
		t.Error("x reaches below the baseline")
	}
}

// A family with no bold or italic face has them synthesized, unless
// NoSynth says not to; one with them uses its own.
func TestSynthesis(t *testing.T) {
	s := New(1024, nil)
	st := Style{Family: "DejaVu Sans Mono", Size: 20, Weight: 400}
	plain := s.Shape("H", st).Lines[0].Glyphs[0]
	if plain.Face == nil || plain.Face.Describe().Family != "DejaVu Sans Mono" {
		t.Skip("no DejaVu Sans Mono")
	}
	ink := func(g Glyph) (w int, left int) {
		s.mu.Lock()
		defer s.mu.Unlock()
		sl, _ := s.glyph(glyphKey{face: g.Face, id: g.ID, size: g.size})
		return sl.w, sl.left
	}
	pw, _ := ink(plain)
	st.Weight = 700
	bold := s.Shape("H", st).Lines[0].Glyphs[0]
	if bold.Face.Describe().Aspect.Weight >= 600 {
		// The family has a bold face: it's used, as is.
		if s.synthOf[bold.Face] != 0 {
			t.Error("synthesized bold over a bold face")
		}
	} else if bw, _ := ink(bold); s.synthOf[bold.Face]&synthBold == 0 || bw <= pw {
		t.Errorf("no synthesized bold: %d vs %d wide", bw, pw)
	}
	st.Weight, st.Italic, st.NoSynth = 400, true, NoSynthStyle
	if g := s.Shape("H", st).Lines[0].Glyphs[0]; s.synthOf[g.Face] != 0 {
		t.Error("synthesized italic with font-synthesis: none")
	}

	// Straight on the bitmaps.
	bm := Bitmap{W: 2, H: 4, Top: 4, Pix: make([]byte, 4*8)}
	for i := range bm.Pix {
		bm.Pix[i] = 255
	}
	if b := embolden(bm, 24); b.W <= bm.W || b.Pix[4*(b.W-2)] == 0 {
		t.Errorf("embolden: %d wide", b.W)
	}
	o := oblique(bm)
	first := func(y int) int {
		for x := range o.W {
			if o.Pix[4*(o.W*y+x)] > 128 {
				return x
			}
		}
		return -1
	}
	if o.W <= bm.W || first(0) <= first(3) {
		t.Errorf("oblique: top row from %d, bottom from %d", first(0), first(3))
	}
}

// Fonts sized by a metric of their own come out with it as asked,
// whichever family it is.
func TestAdjust(t *testing.T) {
	s := New(1024, nil)
	for _, fam := range []string{"DejaVu Sans", "DejaVu Serif"} {
		g := s.Shape("x", Style{Family: fam, Size: 100, Weight: 400, Adjust: Adjust{By: AdjustX, Of: 0.4}}).Lines[0].Glyphs[0]
		if g.Face == nil || g.Face.Describe().Family != fam {
			t.Skip("no " + fam)
		}
		if m := s.metricOf(g.Face, AdjustX) * float32(g.size) / 64; m < 39.9 || m > 40.1 {
			t.Errorf("%s: x-height %v, want 40", fam, m)
		}
	}
}
