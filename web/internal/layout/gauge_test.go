package layout

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"golang.org/x/net/html/atom"
)

// TestGauges has progress bars and meters drawn as the browser's own until
// the page styles them, and then made of boxes as full as their value.
func TestGauges(t *testing.T) {
	const css = `<style>progress, meter { display: block; width: 100px; height: 20px }
		.s { appearance: none } .s::-webkit-progress-value { background: red }</style>`
	for _, c := range []struct {
		src   string
		drawn bool
		full  float32 // how wide the full part's box is (-1: it has none)
		level int
	}{
		{`<progress value=.5>half</progress>`, true, -1, 0},
		{`<progress class=s value=30 max=40>x</progress>`, false, 75, 0},
		{`<progress class=s>x</progress>`, false, -1, 0},
		{`<progress style="background: #eee" value=2></progress>`, false, 100, 0},
		{`<meter value=.5></meter>`, true, -1, 0},
		{`<meter class=s min=10 max=20 value=12></meter>`, false, 20, 0},
		{`<meter value=.2 low=.3 high=.8 optimum=.9></meter>`, true, -1, 2},
		{`<meter value=.5 low=.3 high=.8 optimum=.9></meter>`, true, -1, 1},
		{`<meter value=.8 low=.3 high=.8 optimum=.9></meter>`, true, -1, 0},
		{`<meter value=.9 low=.3 high=.8 optimum=.5></meter>`, true, -1, 1},
	} {
		pg, doc := lay(t, css+c.src, 400)
		n := doc.Root.Find(func(n *dom.Node) bool { return n.Is(atom.Progress) || n.Is(atom.Meter) })
		b := pg.BoxOf(n)
		if drawnGauge(b) != c.drawn {
			t.Errorf("%s: drawn as the browser's own: %v", c.src, !c.drawn)
		}
		full := float32(-1)
		if len(b.Children) > 0 && len(b.Children[0].Children) > 0 {
			full = b.Children[0].Children[0].W
		}
		if abs32(full-c.full) > 0.1 {
			t.Errorf("%s: %v full, want %v", c.src, full, c.full)
		}
		if n.Is(atom.Meter) && dom.MeterLevel(n) != c.level {
			t.Errorf("%s: level %d, want %d", c.src, dom.MeterLevel(n), c.level)
		}
	}
}
