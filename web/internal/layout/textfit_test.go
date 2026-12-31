package layout

import (
	"math"
	"testing"
)

// Text fitted to its lines (text-fit), by Chrome 159's rules: fonts scaled,
// boxes and spacing in pixels not.
func TestTextFit(t *testing.T) {
	near := func(a, b float32) bool { return math.Abs(float64(a-b)) < 0.1 }
	p, doc := lay(t, page+`<pre style="margin:0;font:20px monospace"><span id=m>aaaa</span></pre>`, 600)
	r, _ := p.RectOf(doc.ByID("m"))
	ch, lh := r[2]/4, r[3]
	for _, c := range []struct {
		name, css, html string
		w               []float32 // the lines' widths, in characters
		scale           []float32 // how much taller each is
	}{
		{"one line", "grow", "abcd", []float32{16}, []float32{4}},
		{"by the fullest", "grow", "abcd<br>ab", []float32{16, 8}, []float32{4, 4}},
		{"each", "grow per-line-all", "abcd<br>ab", []float32{16, 16}, []float32{4, 8}},
		{"those that wrap", "grow per-line", "abcdefgh ijklmnopqr", []float32{16, 10}, []float32{2, 1}},
		{"no more than that", "grow 150%", "abcd", []float32{6}, []float32{1.5}},
		{"never less", "grow", "abcdefghijklmnopqrst", []float32{20}, []float32{1}},
		{"smaller", "shrink", "abcdefghijklmnopqrstuvwxyzabcdef<br>ab", []float32{16, 1}, []float32{0.5, 0.5}},
		{"no less than that", "shrink 80%", "abcdefghijklmnopqrstuvwxyzabcdef", []float32{25.6}, []float32{0.8}},
		{"never more", "shrink", "abcd", []float32{4}, []float32{1}},
		{"beside a box", "grow", `<i style="display:inline-block;width:8ch"></i>abcd`, []float32{8}, []float32{2}},
		{"with a float in it", "grow", `<i style="float:left"></i>abcd`, []float32{4}, []float32{1}},
		{"with ruby", "grow", `<ruby>ab<rt>a</rt></ruby>cd`, nil, nil},
	} {
		p, doc := lay(t, page+`<pre id=b style="margin:0;font:20px monospace;white-space:normal;width:16ch;text-fit:`+c.css+`">`+c.html+`</pre>`, 600)
		b := p.BoxOf(doc.ByID("b"))
		for i := range c.w {
			if i >= len(b.Lines) {
				t.Errorf("%s: %d lines; want %d", c.name, len(b.Lines), len(c.w))
				break
			}
			var w, h float32
			for _, f := range b.Lines[i].Frags {
				if f.Kind == FragText {
					w, h = w+f.W, f.H
				}
			}
			if !near(w/ch, c.w[i]) || !near(h/lh, c.scale[i]) {
				t.Errorf("%s, line %d: %.2f characters wide, scaled by %.2f; want %g and %g", c.name, i, w/ch, h/lh, c.w[i], c.scale[i])
			}
		}
		if c.w == nil && !near(b.Lines[0].Frags[len(b.Lines[0].Frags)-1].H, lh) {
			t.Errorf("%s: it's scaled", c.name)
		}
	}
	// Its size otherwise is as without it.
	p, doc = lay(t, page+`<div style="width:300px"><pre id=b style="margin:0;font:20px monospace;width:max-content;text-fit:shrink">abcd</pre></div>`, 600)
	if r, _ := p.RectOf(doc.ByID("b")); !near(r[2]/ch, 4) {
		t.Errorf("as wide as it needs: %.2f characters; want 4", r[2]/ch)
	}
}
