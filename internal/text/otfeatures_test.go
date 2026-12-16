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
