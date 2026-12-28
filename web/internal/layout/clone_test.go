package layout

import "testing"

// box-decoration-break: clone gives an inline box its edges on every line,
// broken as Chrome breaks them: the ends repeated at a break aren't counted.
func TestClonedInlines(t *testing.T) {
	const word = `<b style="display:inline-block;width:40px;height:10px"></b>`
	const words = word + "<wbr>" + word + "<wbr>" + word
	for _, c := range []struct {
		w     string
		style string
		want  []float32
	}{
		{"110px", "", []float32{100, 60}},                           // (sliced: 20+80, 40+20)
		{"110px", "box-decoration-break:clone", []float32{120, 80}}, // (the first sticks out)
		{"110px", "-webkit-box-decoration-break:clone", []float32{120, 80}},
		{"min-content", "box-decoration-break:clone", []float32{80, 80, 80}},
	} {
		p, doc := lay(t, page+`<div style="font-size:0;width:`+c.w+`"><span id=a style="padding:0 20px;`+c.style+`">`+words+`</span></div>`, 600)
		var got []float32
		for _, ln := range p.BoxOf(doc.ByID("a")).Parent.Lines {
			for _, f := range ln.Frags {
				if f.Kind == FragBox && f.Box.Node == doc.ByID("a") {
					got = append(got, f.W)
					if c.style != "" && (!f.Start || !f.End) {
						t.Errorf("%s: a piece without its edges", c.style)
					}
				}
			}
		}
		same := len(got) == len(c.want)
		for i := range got {
			same = same && near(got[i], c.want[i])
		}
		if !same {
			t.Errorf("%s in %s: pieces %v; want %v", c.style, c.w, got, c.want)
		}
	}
}
