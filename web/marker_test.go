package web

import (
	"encoding/base64"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// List markers and aligned blocks go where Chrome paints them, as
// testdata/markers.txt has it.
func TestMarkerPlaces(t *testing.T) {
	font, err := os.ReadFile("testdata/Ahem.ttf")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("testdata/markers.txt")
	if err != nil {
		t.Fatal(err)
	}
	var cases [][]string
	page := `<!doctype html><script>log = []</script><style>@font-face{font-family:Ah;src:url(data:font/ttf;base64,` + base64.StdEncoding.EncodeToString(font) +
		`)}body{margin:0;font:10px/1 Ah;color:#00f}.c{height:60px;position:relative;overflow:hidden;contain:strict}ul{margin:0;padding:0 60px;list-style-type:'X'}</style>`
	for _, l := range strings.Split(string(data), "\n") {
		if p := strings.Split(l, " | "); len(p) == 4 && l[0] != '#' {
			cases = append(cases, p)
			page += "<div class=c>" + p[1] + "</div>"
		}
	}
	z := scripted(t, &site{pages: map[string]string{"https://a.test/": page}}, "https://a.test/")
	z.Settle(testText, 1024, 600, 200e6)
	waitEval(t, z, `document.fonts.ready.then(() => 1)`)
	z.Settle(testText, 1024, 600, 200e6)

	var tops []*dom.Node
	z.cur.dom.Root.Walk(func(n *dom.Node) bool {
		if n.Attr("class") == "c" {
			tops = append(tops, n)
		}
		return true
	})
	if len(tops) != len(cases) {
		t.Fatalf("%d cases, %d boxes", len(cases), len(tops))
	}
	for i, c := range cases {
		top := z.page.BoxOf(tops[i])
		var red, blue *[4]float32
		add := func(to **[4]float32, x, y, w, h float32) {
			r := [4]float32{x, max(0, y - top.Y), x + w, min(60, y - top.Y + h)}
			if o := *to; o != nil {
				r = [4]float32{min(r[0], o[0]), min(r[1], o[1]), max(r[2], o[2]), max(r[3], o[3])}
			}
			*to = &r
		}
		var walk func(b *layout.Box, marker bool)
		walk = func(b *layout.Box, marker bool) {
			marker = marker || b.Pseudo == "marker"
			for _, ln := range b.Lines {
				for _, f := range ln.Frags {
					in := marker
					for p := f.Box; p != nil; p = p.Parent {
						in = in || p.Pseudo == "marker"
					}
					to := &blue
					if in {
						to = &red
					}
					switch {
					case f.Kind == layout.FragText && strings.TrimSpace(f.Text) != "":
						em := f.Box.Style.Font.Size
						add(to, f.X, f.Baseline-0.8*em, f.W-f.Box.Style.LetterSpacing, em)
					case f.Kind == layout.FragAtomic && in:
						x, y, w, h := f.Box.ContentBox()
						switch f.Box.Replaced.Symbol { // (what of its square it covers)
						case "down":
							y, h = y+0.07*h, 0.86*h
						case "right":
							w *= 0.86
						case "left":
							x, w = x+0.14*w, 0.86*w
						}
						add(to, x, y, w, h)
					}
				}
			}
			for _, k := range b.Children {
				walk(k, marker)
			}
			if b.Marker != nil {
				walk(b.Marker, true)
			}
			if b.Style != nil && b.Style.Background.Color.R > 0.9 && b.Style.Background.Color.A > 0 {
				add(&red, b.X, b.Y, b.W, b.H)
			}
		}
		walk(top, false)
		for j, got := range []*[4]float32{red, blue} {
			want, say := c[2+j], "-"
			ok := got == nil && want == "-"
			if got != nil {
				say = fmt.Sprint(*got)
				var w [4]float32
				if n, _ := fmt.Sscanf(want, "%f,%f,%f,%f", &w[0], &w[1], &w[2], &w[3]); n == 4 {
					ok = true
					for k := range w {
						ok = ok && math.Abs(float64(w[k]-got[k])) <= 2.1
					}
				}
			}
			if !ok {
				t.Errorf("%s: %s at %s, Chrome's %s", c[0], []string{"marker", "text"}[j], say, want)
			}
		}
	}
}
