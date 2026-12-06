package svg

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// chartSVG is a chart's SVG, as a charting library makes it: areas and
// their lines in a clipped plot, grid lines, and (at hover, if not -1) a
// cursor line and a dot on each series there.
func chartSVG(hover int, extra string) string {
	return chartSVGOf(600, 200, 60, 3, hover, extra)
}

// chartSVGOf is a w×h chart of series of n points.
func chartSVGOf(w, h, n, series, hover int, extra string) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 %d %d">`, w, h, w, h)
	b.WriteString(`<style>.grid line { stroke: #333 }</style>`)
	fmt.Fprintf(&b, `<defs><clipPath id="plot"><rect x="20" y="10" width="%d" height="%d"/></clipPath>`, w-40, h-30)
	b.WriteString(`
<linearGradient id="fade" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#36c"/><stop offset="1" stop-color="#36c" stop-opacity="0.1"/></linearGradient></defs>`)
	b.WriteString(`<g class="grid">`)
	for y := 30; y < h-20; y += 40 {
		fmt.Fprintf(&b, `<line x1="20" x2="%d" y1="%d" y2="%d"/>`, w-20, y, y)
	}
	b.WriteString(`</g>`)
	x := func(i int) float64 { return 20 + float64(i)*float64(w-40)/float64(n-1) }
	bottom, step := float64(h-20), float64(h-40)/float64(series)/2
	base := make([]float64, n)
	var dots strings.Builder
	for s := range series {
		ys := make([]float64, n)
		var d strings.Builder
		for i := range n {
			ys[i] = base[i] + step*(0.75+math.Abs(math.Sin(float64(i*(s+1))*0.3)))
			if i == 0 {
				fmt.Fprintf(&d, "M%.2f,%.2f", x(i), bottom-ys[i])
			} else {
				fmt.Fprintf(&d, "C%.2f,%.2f,%.2f,%.2f,%.2f,%.2f", (x(i-1)+x(i))/2, bottom-ys[i-1], (x(i-1)+x(i))/2, bottom-ys[i], x(i), bottom-ys[i])
			}
		}
		line := d.String()
		for i := n - 1; i >= 0; i-- {
			fmt.Fprintf(&d, "L%.2f,%.2f", x(i), bottom-base[i])
		}
		fill := []string{"url(#fade)", "#c36", "#3c6"}[s%3]
		fmt.Fprintf(&b, `<g clip-path="url(#plot)"><path d="%sZ" fill="%s" fill-opacity="0.6"/><path d="%s" fill="none" stroke="#9cf" stroke-width="1.5"/></g>`, d.String(), fill, line)
		if hover >= 0 {
			fmt.Fprintf(&dots, `<circle cx="%.2f" cy="%.2f" r="4" fill="#fff" stroke="#9cf" stroke-width="2"/>`, x(hover), bottom-ys[hover])
		}
		copy(base, ys)
	}
	if hover >= 0 {
		fmt.Fprintf(&b, `<line x1="%.2f" x2="%.2f" y1="10" y2="%.0f" stroke="#888" stroke-dasharray="3 3"/>`, x(hover), x(hover), bottom)
	}
	b.WriteString(dots.String())
	b.WriteString(extra)
	return b.String()
}

func svgOf(t *testing.T, hover int, extra string) *Doc {
	t.Helper()
	src := chartSVG(hover, extra) + "</svg>"
	d, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// A document drawn again over the last version's pixels, where Changed
// says, is just as it would be drawn whole; and Changed says it's only a
// part when it's changed a little.
func TestRenderOver(t *testing.T) {
	const w, h = 600, 200
	for _, c := range []struct {
		name               string
		from, to           int
		fromExtra, toExtra string
		part               bool // only a part to draw again (not all, not none)
	}{
		{"hover moves", 10, 30, "", "", true},
		{"hover starts", -1, 30, "", "", true},
		{"hover ends", 30, -1, "", "", true},
		{"no change", 30, 30, "", "", false},
		{"a dot added at the end", 30, 30, "", `<circle cx="100" cy="50" r="3" fill="red"/>`, true},
		{"its colour", 30, 30, `<circle cx="100" cy="50" r="3" fill="red"/>`, `<circle cx="100" cy="50" r="3" fill="blue"/>`, true},
		{"in a group's opacity", 30, 30, `<g opacity="0.5"><rect x="5" y="5" width="9" height="9"/></g>`, `<g opacity="0.4"><rect x="5" y="5" width="9" height="9"/></g>`, true},
		{"the gradient", 30, 30, `<linearGradient id="fade2"/>`, `<style>stop { stop-color: #f00 }</style>`, false},
		{"reordered", 30, 30, `<rect x="5" y="5" width="9" height="9"/><rect x="8" y="8" width="9" height="9" fill="red"/>`, `<rect x="8" y="8" width="9" height="9" fill="red"/><rect x="5" y="5" width="9" height="9"/>`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			from, to := svgOf(t, c.from, c.fromExtra), svgOf(t, c.to, c.toExtra)
			prev, want := from.Render(w, h), to.Render(w, h)
			rs, ok := to.Paints(w, h).Changed(from.Paints(w, h))
			if !ok {
				if c.part {
					t.Fatal("redrawn whole")
				}
				return
			}
			area := Area(rs)
			t.Logf("again: %v: %.1f%%", rs, 100*float64(area)/float64(w*h))
			if c.part && (area == 0 || area > w*h/2) {
				t.Errorf("drawn again: %d of %d pixels", area, w*h)
			}
			if !c.part && area != 0 && c.from == c.to && c.fromExtra == c.toExtra {
				t.Errorf("unchanged, but %d pixels drawn again", area)
			}
			got := to.RenderOver(w, h, prev, rs)
			for i := range got {
				if got[i] != want[i] {
					p := i / 4
					t.Fatalf("pixel %d,%d: %v, drawn whole %v", p%w, p/w, got[i&^3:i&^3+4], want[i&^3:i&^3+4])
				}
			}
		})
	}
}

func BenchmarkHover(b *testing.B) {
	const w, h = 1250, 340 // (a page's chart: 24 hours at 5 minutes)
	var docs []*Doc
	for i := range 2 {
		d, _ := Parse([]byte(chartSVGOf(w, h, 288, 8, 100+5*i, "") + "</svg>"))
		docs = append(docs, d)
	}
	prev := docs[0].Render(w, h)
	before := docs[0].Paints(w, h)
	b.Run("whole", func(b *testing.B) {
		for range b.N {
			docs[1].Render(w, h)
		}
	})
	b.Run("changed", func(b *testing.B) {
		for range b.N {
			p := docs[1].Paints(w, h)
			rs, _ := p.Changed(before)
			docs[1].RenderOver(w, h, prev, rs)
		}
	})
}

// Hovering along a chart, each version drawn over the last's pixels (on
// canvases used again), is as each would be drawn whole.
func TestRenderOverHovering(t *testing.T) {
	const w, h = 400, 150
	doc := func(hover int) *Doc {
		d, err := Parse([]byte(chartSVGOf(w, h, 40, 3, hover, "") + "</svg>"))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	prevDoc := doc(-1)
	prev, paints := prevDoc.Render(w, h), prevDoc.Paints(w, h)
	for _, hover := range []int{3, 4, 20, 39, 0, -1, 17, 18, 18, 2} {
		d := doc(hover)
		p := d.Paints(w, h)
		rs, ok := p.Changed(paints)
		if !ok {
			t.Fatalf("hover %d: redrawn whole", hover)
		}
		got, want := d.RenderOver(w, h, prev, rs), d.Render(w, h)
		for i := range got {
			if got[i] != want[i] {
				px := i / 4
				t.Fatalf("hover %d (parts %v): pixel %d,%d: %v, drawn whole %v", hover, rs, px%w, px/w, got[i&^3:i&^3+4], want[i&^3:i&^3+4])
			}
		}
		prev, paints = got, p
	}
}
