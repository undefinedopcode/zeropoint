package layout

import "testing"

// initialAt is where #a's initial letter is, and its lines' left edges.
func initialAt(t *testing.T, html string) (letter *Box, xs []float32, h float32) {
	p, doc := lay(t, `<style>body{margin:0}#a{font:20px/24px serif;width:230px}</style>`+html, 400)
	a := boxOf(t, p, doc, "a")
	for _, c := range a.Children {
		if c.initial != nil {
			letter = c
		}
	}
	if letter == nil {
		t.Fatalf("%s: no initial letter", html)
	}
	for _, ln := range a.Lines {
		x := float32(1e9)
		for _, f := range ln.Frags {
			if f.Kind == FragText {
				x = min(x, f.X)
			}
		}
		xs = append(xs, x)
	}
	return letter, xs, a.H
}

// As Chrome 159 places them.
func TestInitialLetter(t *testing.T) {
	for _, c := range []struct {
		css        string
		beside     int     // lines beside it
		h          float32 // the block's
		first, end int     // the first line's place, and the letter's baseline's line
	}{
		{"3", 3, 144, 0, 2},
		{"3 drop", 3, 144, 0, 2},
		{"3 raise", 1, 192, 48, 0},
		{"2 1", 1, 168, 24, 0},
		{"3 2", 2, 168, 24, 1},
		{"4 6", 6, 144, 0, 3},
	} {
		l, xs, h := initialAt(t, `<style>#a::first-letter{initial-letter:`+c.css+`}</style><div id=a>Abc<br>def<br>ghi<br>jkl<br>mno<br>pqr</div>`)
		n := 0
		for n < len(xs) && xs[n] > 1 {
			n++
		}
		if n != c.beside || h != c.h {
			t.Errorf("%s: %d lines beside it in %v, want %d in %v", c.css, n, h, c.beside, c.h)
		}
		if n > 0 && xs[0] != l.X+l.W {
			t.Errorf("%s: the text's at %v, the letter ends at %v", c.css, xs[0], l.X+l.W)
		}
		if got, want := l.Y+l.initial.base, float32(c.first+24*c.end+19); abs(got-want) > 1.01 {
			t.Errorf("%s: its baseline's at %v, want %v", c.css, got, want)
		}
	}
	// To the right, among text going so; in the middle of centred text.
	if l, _, _ := initialAt(t, `<style>#a::first-letter{initial-letter:3}</style><div id=a dir=rtl>Abc<br>def</div>`); l.X+l.W != 230 {
		t.Errorf("right to left, it ends at %v", l.X+l.W)
	}
	if l, xs, _ := initialAt(t, `<style>#a{text-align:center}#a::first-letter{initial-letter:3}</style><div id=a>Abc<br>def</div>`); l.X < 50 || abs(l.X+l.W-xs[0]) > 0.1 {
		t.Errorf("centred, it's at %v to %v, the text at %v", l.X, l.X+l.W, xs[0])
	}
}

// Annotations over bases in lines with right-to-left text.
func TestRubyBidi(t *testing.T) {
	p, doc := lay(t, `<style>div{font:20px/40px serif}</style><div id=a dir=rtl><ruby id=r>אב12ג<rt id=n>אabבג</rt></ruby> אאא</div>`, 400)
	if n := boxOf(t, p, doc, "n"); n.X < 300 || n.X+n.W > 400.1 {
		t.Errorf("the annotation's at %v to %v", n.X, n.X+n.W)
	}
	lay(t, `<div dir=rtl style="font-size:64px"><ruby>אב12ג<rt>אabבג</ruby>`, 400)
}
