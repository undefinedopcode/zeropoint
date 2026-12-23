package layout

import (
	"reflect"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

func TestParseSrcset(t *testing.T) {
	cases := map[string][]srcCandidate{
		"a.jpg 100w, b.jpg 200w":        {{url: "a.jpg", w: 100}, {url: "b.jpg", w: 200}},
		"a.jpg, b.jpg 2x":               {{url: "a.jpg"}, {url: "b.jpg", density: 2, x: true}},
		" a.jpg 1.5x ,b.jpg":            {{url: "a.jpg", density: 1.5, x: true}, {url: "b.jpg"}},
		"w_300,h_200/a.jpg 300w":        {{url: "w_300,h_200/a.jpg", w: 300}}, // commas in a URL
		"a.jpg,, b.jpg":                 {{url: "a.jpg"}, {url: "b.jpg"}},
		"a.jpg 100w 2x, b.jpg -1w, c 3": nil, // bad descriptors drop each
		"a.jpg 100w 50h":                {{url: "a.jpg", w: 100}},
	}
	for in, want := range cases {
		if got := parseSrcset(in); !reflect.DeepEqual(got, want) && !(len(got) == 0 && len(want) == 0) {
			t.Errorf("%q: %+v, want %+v", in, got, want)
		}
	}
}

func TestImageSource(t *testing.T) {
	env := css.Env{Width: 1280, Height: 900, Scale: 1}
	hi := env
	hi.Scale = 2
	cases := []struct {
		html    string
		env     css.Env
		src     string
		density float64
	}{
		// sizes picks the width; the least candidate covering it wins.
		{`<img src="big.jpg" srcset="s.jpg 100w, m.jpg 200w, big.jpg 2400w" sizes="195px">`, env, "m.jpg", 200.0 / 195},
		{`<img src="big.jpg" srcset="s.jpg 100w, m.jpg 200w, l.jpg 400w, big.jpg 2400w" sizes="195px">`, hi, "l.jpg", 400.0 / 195},
		{`<img src="big.jpg" srcset="s.jpg 320w, m.jpg 640w, big.jpg 2400w" sizes="(max-width: 768px) 100vw, 550px">`, env, "m.jpg", 640.0 / 550},
		{`<img srcset="s.jpg 320w, m.jpg 640w" sizes="(min-width: 1000px) calc(50vw - 20px), 100vw">`, env, "m.jpg", 640.0 / 620},
		// No sizes: 100vw. Nothing big enough: the biggest.
		{`<img srcset="s.jpg 320w, m.jpg 640w">`, env, "m.jpg", 640.0 / 1280},
		// Densities, with src as 1x.
		{`<img src="a.jpg" srcset="a2.jpg 2x">`, env, "a.jpg", 1},
		{`<img src="a.jpg" srcset="a2.jpg 2x">`, hi, "a2.jpg", 2},
		{`<img src="a.jpg">`, env, "a.jpg", 1},
		// <picture>: the first <source> that matches and can be shown.
		{`<picture><source type="image/jxr" srcset="x.jxr"><source media="(max-width: 600px)" srcset="narrow.jpg"><source srcset="w.webp 800w" sizes="400px"><img src="i.jpg"></picture>`, env, "w.webp", 2},
		{`<picture><source media="(max-width: 600px)" srcset="narrow.jpg"><img src="i.jpg" srcset="i2.jpg 2x"></picture>`, hi, "i2.jpg", 2},
		// No viewport known: src as before.
		{`<img src="big.jpg" srcset="s.jpg 100w" sizes="10px">`, css.Env{}, "big.jpg", 1},
	}
	for _, c := range cases {
		doc, err := dom.Parse(strings.NewReader(c.html))
		if err != nil {
			t.Fatal(err)
		}
		var img *dom.Node
		doc.Root.Walk(func(n *dom.Node) bool {
			if n.Tag == "img" {
				img = n
			}
			return true
		})
		src, d := ImageSource(img, c.env)
		if src != c.src || d-c.density > 1e-9 || c.density-d > 1e-9 {
			t.Errorf("%s at %vx: %s %v, want %s %v", c.html, c.env.Scale, src, d, c.src, c.density)
		}
	}
}

func TestSizesValues(t *testing.T) {
	env := css.Env{Width: 1000, Height: 800, Scale: 1}
	for in, want := range map[string]float64{
		"": 1000, "0": 0, "10px": 10, "50vw": 500, "calc(1px + 2px": 3, "min(-10px, 1px)": 0, "-1px": 1000, "5": 1000, "1x": 1000,
		"(max-width: 10px) 1px, 7px": 7, "(min-width: 1px) 3px, 7px": 3, "(min-width: 1px) or (bogus) 3px": 3, "all 3px": 1000,
		"not print 5px, 6px": 6, "auto": 42, "AUTO , 3px": 42, "3px, auto": 3, "calc(1px / 0)": 1000,
	} {
		if got := sourceSize(in, 42, env); got != want {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
	if got := sourceSize("auto, 9px", -1, env); got != 9 {
		t.Errorf("auto, not laid out: %v", got)
	}
}
