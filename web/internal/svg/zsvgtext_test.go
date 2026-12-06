package svg

import (
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// boxes shapes text as a box a character (but spaces), half the size
// wide, as tall as its ascent (0.8 of the size); the descent's 0.2.
func boxes(got *[]string) func(string, Font) TextRun {
	return func(s string, f Font) TextRun {
		*got = append(*got, s)
		w := f.Size / 2
		var r TextRun
		for i, c := range []rune(s) {
			if c != ' ' {
				r.Segs = append(r.Segs, icon.RectPath(float64(i)*w, -0.8*f.Size, w, 0.8*f.Size, 0, 0)...)
			}
		}
		r.Advance, r.Ascent, r.Descent = float64(len([]rune(s)))*w, 0.8*f.Size, 0.2*f.Size
		return r
	}
}

// inked is the columns and rows of a picture's pixels with ink (alpha over
// half), as the box they're in.
func inked(pix []byte, w, h int) (x0, y0, x1, y1 int) {
	x0, y0, x1, y1 = w, h, -1, -1
	for y := range h {
		for x := range w {
			if pix[4*(y*w+x)+3] > 127 {
				x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x+1), max(y1, y+1)
			}
		}
	}
	return
}

func TestText(t *testing.T) {
	const w, h = 200, 100
	for _, c := range []struct {
		name, body     string
		x0, y0, x1, y1 int    // the ink's box
		shaped         string // the runs shaped, | between
	}{
		{"at x, y", `<text x="10" y="50" font-size="20">abc</text>`, 10, 34, 40, 50, "abc"},
		{"anchored middle", `<text x="100" y="50" font-size="20" text-anchor="middle">abcd</text>`, 80, 34, 120, 50, "abcd"},
		{"anchored end, by CSS", `<style>text { text-anchor: end }</style><text x="100" y="50" font-size="20">ab</text>`, 80, 34, 100, 50, "ab"},
		{"dy in em", `<text x="10" y="50" dy="0.5em" font-size="20">a</text>`, 10, 44, 20, 60, "a"},
		{"central", `<text x="10" y="50" font-size="20" dominant-baseline="central">a</text>`, 10, 40, 20, 56, "a"},
		{"tspans go on", `<text x="10" y="50" font-size="20">ab<tspan font-size="40">c</tspan><tspan dx="10">d</tspan></text>`, 10, 18, 70, 50, "ab|c|d"},
		{"a tspan's own x anchors apart", `<text x="100" y="30" font-size="20" text-anchor="end">ab<tspan x="100" y="80">abcd</tspan></text>`, 60, 14, 100, 80, "ab|abcd"},
		{"white space", "<text x=\"10\" y=\"50\" font-size=\"20\">\n   a \t b\n  <tspan> c </tspan>  </text>", 10, 34, 60, 50, "a b |c"},
		{"inherited, transformed", `<g font-size="10" transform="translate(5 5) scale(2)"><text x="10" y="20">ab</text></g>`, 25, 29, 45, 45, "ab"},
		{"none shown", `<text x="10" y="50" display="none">a</text><text x="10" y="50" visibility="hidden">b</text>`, 200, 100, -1, -1, "b"},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, err := Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="200" height="100">` + c.body + `</svg>`))
			if err != nil {
				t.Fatal(err)
			}
			var shaped []string
			d.Shape = boxes(&shaped)
			x0, y0, x1, y1 := inked(d.Render(w, h), w, h)
			if [4]int{x0, y0, x1, y1} != [4]int{c.x0, c.y0, c.x1, c.y1} {
				t.Errorf("ink %d,%d to %d,%d, want %d,%d to %d,%d", x0, y0, x1, y1, c.x0, c.y0, c.x1, c.y1)
			}
			if got := strings.Join(shaped, "|"); got != c.shaped {
				t.Errorf("shaped %q, want %q", got, c.shaped)
			}
		})
	}
	// Without a shaper, nothing (as before).
	d, _ := Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20"><text x="1" y="15">a</text></svg>`))
	if x0, _, _, _ := inked(d.Render(20, 20), 20, 20); x0 != 20 {
		t.Error("text drawn without a shaper")
	}
}
