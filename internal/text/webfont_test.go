package text

import (
	"os"
	"testing"
)

func TestAddFont(t *testing.T) {
	data, err := os.ReadFile("../../web/internal/woff/testdata/roboto.woff")
	if err != nil {
		t.Fatal(err)
	}
	wf, err := ParseFont(data)
	if err != nil {
		t.Fatal(err)
	}
	s := New(1024, nil)
	st := Style{Family: "Page Font,sans-serif", Size: 16, Weight: 400}
	before := s.Shape("Hello", st)
	other := Style{Family: "serif", Size: 16, Weight: 400}
	kept, rich := s.Shape("Other", other), s.ShapeRich("Other", []Run{{End: 2, Style: other}, {End: 5, Style: other}}, Wrap{})
	mixed := s.ShapeRich("Other", []Run{{End: 2, Style: other}, {End: 5, Style: st}}, Wrap{})
	s.AddFont("Page Font", wf, []FontFace{{Weight: 400}})
	if s.Shape("Other", other) != kept || s.ShapeRich("Other", []Run{{End: 2, Style: other}, {End: 5, Style: other}}, Wrap{}) != rich {
		t.Error("text without the font was shaped again")
	}
	if s.ShapeRich("Other", []Run{{End: 2, Style: other}, {End: 5, Style: st}}, Wrap{}) == mixed {
		t.Error("text with the font in a part wasn't")
	}
	after := s.Shape("Hello Ж", st)
	var added *Glyph
	for i, g := range after.Lines[0].Glyphs {
		if g.Cluster == 0 {
			added = &after.Lines[0].Glyphs[i]
		}
	}
	if added == nil || added.Face == before.Lines[0].Glyphs[0].Face {
		t.Fatal("the added font wasn't used")
	}
	// What the font hasn't falls back to the system's.
	last := after.Lines[0].Glyphs[len(after.Lines[0].Glyphs)-1]
	if last.Face.Font == added.Face.Font || last.ID == 0 {
		t.Errorf("Ж: face %v, glyph %d", last.Face == added.Face, last.ID)
	}
	if _, err := ParseFont([]byte("not a font")); err == nil {
		t.Error("garbage was taken")
	}
}

// A face limited to some characters is used only for them.
func TestAddFontRanges(t *testing.T) {
	data, err := os.ReadFile("../../web/internal/woff/testdata/roboto.woff")
	if err != nil {
		t.Fatal(err)
	}
	wf, err := ParseFont(data)
	if err != nil {
		t.Fatal(err)
	}
	s := New(1024, nil)
	s.AddFont("Lower", wf, []FontFace{{Weight: 400, Ranges: [][2]rune{{'a', 'z'}}}})
	b := s.Shape("Hello", Style{Family: "Lower,sans-serif", Size: 16, Weight: 400})
	g := b.Lines[0].Glyphs
	if g[0].Face.Font == g[1].Face.Font || g[1].Face.Describe().Family != "Roboto" {
		t.Errorf("H in %v, e in %v", g[0].Face.Describe(), g[1].Face.Describe())
	}
	// Coverage counts every character in range (the iterator once skipped
	// every other one).
	var got []rune
	for it := s.added["lower"][0].face.Font.Cmap.Iter(); it.Next(); {
		r, _ := it.Char()
		got = append(got, r)
	}
	if string(got) != "delor" {
		t.Errorf("iterated %q", string(got))
	}
}

// TestFontOverrides: an @font-face rule's size-adjust and metrics are
// taken for the font's.
func TestFontOverrides(t *testing.T) {
	s, wf := overridden(t)
	s.AddFont("Plain", wf, []FontFace{{Weight: 400}})
	s.AddFont("Half", wf, []FontFace{{Weight: 400, Size: 0.5, Ascent: Override{true, 2}, Gap: Override{true, 1}}})
	at := func(fam string) (Metrics, float32) {
		st := Style{Family: fam, Size: 40, Weight: 400, Exact: true}
		return s.Metrics(st), s.Shape("Hello", st).Lines[0].Width
	}
	m, w := at("Plain")
	h, hw := at("Half")
	if d := hw - w/2; d < -0.3 || d > 0.3 {
		t.Errorf("at half its size it's %v wide, not half of %v", hw, w)
	}
	if h.Ascent != 40 || h.Gap != 20 || h.Descent != m.Descent/2 || h.XHeight != m.XHeight/2 {
		t.Errorf("metrics %+v, of %+v", h, m)
	}
	s.RemoveFont("Half")
	s.RemoveFont("Plain")
	if len(s.said) != 0 || len(s.instances) != 0 {
		t.Errorf("%d fonts kept once they're gone", len(s.said))
	}
}

func overridden(t *testing.T) (*System, *WebFont) {
	data, err := os.ReadFile("../../web/internal/woff/testdata/roboto.woff")
	if err != nil {
		t.Fatal(err)
	}
	wf, err := ParseFont(data)
	if err != nil {
		t.Fatal(err)
	}
	return New(1024, nil), wf
}
