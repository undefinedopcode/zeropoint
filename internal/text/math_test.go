package text

import "testing"

// TestMathFont: a maths font's brackets stretch to what's asked, by sizes
// it has and then by pieces; a font for text has measures all the same.
func TestMathFont(t *testing.T) {
	s := New(1024, nil)
	plain := s.Math(Style{Family: "serif", Size: 100})
	if plain.Consts[AxisHeight] <= 0 || plain.Consts[FractionRuleThickness] <= 0 || plain.ScriptScale != 0.71 && !plain.Has {
		t.Errorf("serif: %+v", plain)
	}
	var m *MathFont
	for _, f := range []string{"Noto Sans Math", "DejaVu Math TeX Gyre", "Latin Modern Math", "STIX Two Math"} {
		if m = s.Math(Style{Family: f, Size: 100}); m.Has {
			break
		}
	}
	if !m.Has {
		t.Skip("no maths font here")
	}
	if !m.CanStretch('{', false, true) || m.CanStretch('x', false, true) {
		t.Error("{ stretches down, and x doesn't")
	}
	last := float32(0)
	for _, size := range []float32{10, 150, 250, 800, 2000} {
		g, ok := m.Stretch('{', false, true, size)
		if h := g.Up + g.Down; !ok || h < size-0.1 || h < last || size > 700 && h > size+3 {
			t.Errorf("{ stretched to %v is %v", size, g.Up+g.Down)
		} else {
			last = h
		}
	}
}
