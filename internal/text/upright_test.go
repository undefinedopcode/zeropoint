package text

import "testing"

func TestTurned(t *testing.T) {
	px := func(v ...byte) (out []byte) {
		for _, b := range v {
			out = append(out, b, b, b, b)
		}
		return out
	}
	// (turned a quarter clockwise again, it's as it was)
	got := turned(Bitmap{W: 3, H: 2, Left: 1, Top: 5, Pix: px(1, 2, 3, 4, 5, 6)})
	if got.W != 2 || got.H != 3 || got.Left != -5 || got.Top != 4 || string(got.Pix) != string(px(3, 6, 2, 5, 1, 4)) {
		t.Errorf("turned: %+v", got)
	}
}

func TestStandsUp(t *testing.T) {
	for r, want := range map[rune]bool{'A': false, ' ': false, '!': false, '—': false, '…': false, 'ｱ': false, 'я': false,
		'漢': true, 'か': true, 'ー': true, '、': true, '「': true, '（': true, '한': true, '“': true, '😀': true, '①': true} {
		if standsUp(r) != want {
			t.Errorf("%c: %v", r, !want)
		}
	}
}

func TestVertical(t *testing.T) {
	s := New(1024, nil)
	b := s.Shape("ab", Style{Family: "sans-serif", Size: 20, Exact: true, Vert: VertUpright})
	gs := b.Lines[0].Glyphs
	if len(gs) != 2 || !gs[0].Upright() || gs[0].Start() != 0 || gs[1].Start() != gs[0].Advance() || gs[0].Y <= 0 {
		t.Errorf("upright: %+v", gs)
	}
	b = s.Shape("ab", Style{Family: "sans-serif", Size: 20, Exact: true, Vert: VertMixed})
	if gs := b.Lines[0].Glyphs; len(gs) != 2 || gs[0].Upright() || gs[0].turn != turnSide || gs[0].Y <= 0 {
		t.Errorf("on its side: %+v", gs)
	}
}
