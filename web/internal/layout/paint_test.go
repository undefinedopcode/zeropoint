package layout

import (
	"math"
	"slices"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

func TestCorners(t *testing.T) {
	p, doc := lay(t, page+`<div id="e" style="width:100px;height:60px;border:5px solid;border-radius:50%"></div>
<div id="o" style="width:100px;height:40px;border-radius:40px 40px 0 0 / 30px 30px 0 0"></div>
<div id="big" style="width:100px;height:100px;border-radius:80px"></div>`, 800)
	b := boxOf(t, p, doc, "e")
	c := cornersOf(b, b.W, b.H) // 110 x 70
	if c[0] != [2]float32{55, 35} || c.circular() || math.Abs(float64(c.ratio()-55.0/35)) > 1e-4 {
		t.Errorf("50%%: %v (ratio %v)", c, c.ratio())
	}
	if in := c.inset(5, 5, 5, 5); in[2] != [2]float32{50, 30} {
		t.Errorf("inner radii: %v", in)
	}
	b = boxOf(t, p, doc, "big")
	if c := cornersOf(b, b.W, b.H); c[0] != [2]float32{50, 50} || !c.circular() || c.ratio() != 1 {
		t.Errorf("overlapping radii are scaled down together: %v", c)
	}
	b = boxOf(t, p, doc, "o")
	if c := cornersOf(b, b.W, b.H); c[3] != ([2]float32{}) || c[1] != [2]float32{40, 30} {
		t.Errorf("elliptical radii: %v", c)
	}
	if (corners{{1, 2}, {2, 1}}).ratio() != 0 {
		t.Error("different shapes have no common ratio")
	}
}

func TestGradientStops(t *testing.T) {
	red, blue := style.RGB8(255, 0, 0), style.RGB8(0, 0, 255)
	stops := resolveStops(&style.Gradient{Stops: []style.Stop{
		{Color: red}, {Color: red}, {Color: blue, Pos: style.Pct(80), HasPos: true}, {Color: blue, Pos: style.Px(10), HasPos: true},
	}}, 100)
	got := []float64{stops[0].pos, stops[1].pos, stops[2].pos, stops[3].pos}
	if want := []float64{0, 40, 80, 80}; got[0] != want[0] || got[1] != want[1] || got[2] != want[2] || got[3] != want[3] {
		t.Errorf("stop positions %v, want %v (unplaced spaced evenly, a smaller one moved up)", got, want)
	}
	// A hint at 20% of 0..100 puts the halfway colour there.
	h := resolveStops(&style.Gradient{Stops: []style.Stop{{Color: red}, {Pos: style.Pct(20), HasPos: true, Hint: true}, {Color: blue}}}, 100)
	if c := colorAt(h, 20); math.Abs(c[0]-0.5) > 0.01 || math.Abs(c[2]-0.5) > 0.01 {
		t.Errorf("at the hint: %v", c)
	}
	g := &style.Gradient{Kind: "linear", Angle: math.Pi / 2, Stops: []style.Stop{{Color: red}, {Color: blue}}}
	pix := gradientPixels(g, 100, 10, 10, 1)
	if pix[0] < 230 || pix[2] > 25 || pix[4*9+2] < 230 || pix[4*9] > 25 {
		t.Errorf("to the right: starts %v ends %v", pix[:4], pix[36:40])
	}
	r := &style.Gradient{Kind: "linear", Repeating: true, Angle: math.Pi / 2,
		Stops: []style.Stop{{Color: red, Pos: style.Px(0), HasPos: true}, {Color: red, Pos: style.Px(5), HasPos: true},
			{Color: blue, Pos: style.Px(5), HasPos: true}, {Color: blue, Pos: style.Px(10), HasPos: true}}}
	pix = gradientPixels(r, 40, 1, 40, 1)
	for _, x := range []int{2, 12, 22, 32} {
		if pix[4*x] < 250 || pix[4*(x+5)+2] < 250 {
			t.Errorf("repeating: stripe at %d is %v, %v", x, pix[4*x:4*x+4], pix[4*(x+5):4*(x+5)+4])
		}
	}
}

func TestDashPattern(t *testing.T) {
	for _, c := range []struct {
		length, width float32
		dotted        bool
	}{{100, 2, false}, {97, 3, false}, {100, 4, true}, {5, 4, false}, {18, 4, false}, {34, 9, true}, {41, 3, true}} {
		n, on, period := dashPattern(c.length, c.width, c.dotted)
		if end := float32(n-1)*period + on; math.Abs(float64(end-c.length)) > 0.01 {
			t.Errorf("%v: %d dashes %v on, %v apart, end at %v", c, n, on, period, end)
		}
	}
}

func TestSpaced(t *testing.T) {
	// 3 tiles of 30 fit in 100: 5 of space between them each.
	at, ok := spaced("space", 0, 30, 0, 100, 0, 100)
	if !ok || len(at) != 3 || at[1] != 35 || at[2] != 70 {
		t.Errorf("space: %v %v", at, ok)
	}
	at, ok = spaced("repeat", 10, 30, 0, 100, 0, 100)
	if ok || len(at) != 4 || at[0] != -20 || at[3] != 70 {
		t.Errorf("repeat: %v", at)
	}
	if at, _ := spaced("no-repeat", 10, 30, 0, 100, 0, 100); len(at) != 1 || at[0] != 10 {
		t.Errorf("no-repeat: %v", at)
	}
}

func TestShades(t *testing.T) {
	// As Chrome draws groove, ridge, inset and outset in #69c.
	c := style.RGB8(0x66, 0x99, 0xcc)
	d, l := darken(c), lighten(c)
	b := func(v float32) int { return int(v*255 + 0.5) }
	if b(d.R) != 60 || b(d.G) != 90 || b(d.B) != 120 || b(l.R) != 127 || b(l.G) != 191 || b(l.B) != 255 {
		t.Errorf("dark %v light %v", d, l)
	}
	// Very dark colours have lighter shades, and very light ones stay.
	for _, c := range [][3]int{{0, 0x54, 0xa8}, {0x20, 0x74, 0xc8}, {0x21, 0, 0x75}, {0x80, 0x2c, 0xd4}, {0xdd, 0x89, 0xff}, {0xee, 0x9a, 0xee}} {
		v := uint8(c[0])
		g := style.RGB8(v, v, v)
		if d, l := b(darken(g).R), b(lighten(g).R); d != c[1] || l != c[2] {
			t.Errorf("%#x: dark %#x light %#x, want %#x %#x", c[0], d, l, c[1], c[2])
		}
	}
}

func TestShadesOfText(t *testing.T) {
	// A side with no colour of its own is shaded from #eee, but a table's
	// from the text's.
	p, doc := lay(t, `<div id=d style="color:red;border:4px inset"></div><div id=o style="border:4px inset red"></div>
<table id=t style="color:red;border:4px inset"><td id=c style="border:4px inset currentcolor">x</table>`, 800)
	for id, own := range map[string]bool{"d": false, "o": true, "t": false, "c": false} {
		if b := boxOf(t, p, doc, id); b.Style.Border[0].Own != own {
			t.Errorf("%s: Own %v", id, !own)
		}
	}
	if tableBorders(boxOf(t, p, doc, "d").Style.Display.Kind) || !tableBorders(boxOf(t, p, doc, "t").Style.Display.Kind) || !tableBorders(boxOf(t, p, doc, "c").Style.Display.Kind) {
		t.Error("tableBorders")
	}
}

func TestReadable(t *testing.T) {
	p, doc := lay(t, page+`<p id="plain">text</p><div style="background:#fff"><p id="onwhite">text</p></div>
<p id="styled" style="color:#333">text</p>`, 800)
	dark := style.RGB8(0x26, 0x2a, 0x33)
	p.Theme = &Theme{Canvas: dark, Text: style.RGB8(0xe4, 0xe7, 0xec), Link: style.RGB8(0xe0, 0x71, 0x9e)}
	pt := &painter{pg: p, canvas: p.Canvas()}
	if pt.canvas != dark {
		t.Errorf("canvas %v, want the theme's", pt.canvas)
	}
	col := func(id string) style.Color {
		b := boxOf(t, p, doc, id)
		return pt.readable(b, b.Style.Color)
	}
	if c := col("plain"); c != p.Theme.Text {
		t.Errorf("default text on the theme's canvas: %v", c)
	}
	if c := col("onwhite"); c != uaText {
		t.Errorf("default text on white stays black: %v", c)
	}
	if c := col("styled"); c != style.RGB8(0x33, 0x33, 0x33) {
		t.Errorf("the page's own colour is kept: %v", c)
	}
	if c := pt.readable(boxOf(t, p, doc, "plain"), uaLink); c != p.Theme.Link {
		t.Errorf("a default link: %v", c)
	}
}

func TestTransformedRects(t *testing.T) {
	p, doc := lay(t, page+`<div id="r" style="width:100px;height:100px;transform:rotate(45deg)"></div>
<div id="t" style="width:50px;height:20px;transform:translate(10px,5px) scale(2)"></div>`, 800)
	r := rect(t, p, doc, "r")
	d := float32(100 * math.Sqrt2)
	if !near(r[2], d) || !near(r[0], 50-d/2) || !near(r[1], 50-d/2) {
		t.Errorf("rotated: %v", r)
	}
	if r := rect(t, p, doc, "t"); !near(r[0], -15) || !near(r[1], 95) || !near(r[2], 100) || !near(r[3], 40) {
		t.Errorf("translated and scaled: %v", r)
	}
}

func TestBrokenImages(t *testing.T) {
	imgs := map[string][2]int{"bad.png": {-1, 0}, "ok.png": {30, 20}}
	p, doc := lay(t, page+`<img id="alt" src="bad.png" alt="Alt text"><img id="none" src="bad.png" alt="">
<img id="sized" src="bad.png" alt="Alt" style="width:50px;height:40px"><img id="ok" src="ok.png" alt="x">`, 800, imgs)
	if b := boxOf(t, p, doc, "alt"); b.Replaced != nil || b.W < altIcon+30 {
		t.Errorf("a broken image with alt text is as wide as it: %v %v", b.Replaced, b.W)
	}
	if r := rect(t, p, doc, "none"); r[2] != 0 {
		t.Errorf("a broken image without alt text: %v", r)
	}
	if r := rect(t, p, doc, "sized"); r[2] < altIcon+15 || r[2] == 50 || r[3] == 40 {
		t.Errorf("a broken image in a line, with alt text, is as big as that: %v", r)
	}
	if r := rect(t, p, doc, "ok"); r[2] != 30 || r[3] != 20 {
		t.Errorf("an image: %v", r)
	}
}

// boxOf is the box of the element with an id.
func boxOf(t *testing.T, p *Page, doc *dom.Document, id string) *Box {
	t.Helper()
	n := doc.ByID(id)
	var found *Box
	var walk func(b *Box)
	walk = func(b *Box) {
		if b == nil || found != nil {
			return
		}
		if b.Node == n && b.Pseudo == "" && !b.Anonymous {
			found = b
			return
		}
		for _, c := range b.Children {
			walk(c)
		}
		for _, ln := range b.Lines {
			for i := range ln.Frags {
				if ln.Frags[i].Kind == FragAtomic {
					walk(ln.Frags[i].Box)
				}
			}
		}
	}
	walk(p.Root)
	if found == nil {
		t.Fatalf("no box for #%s", id)
	}
	return found
}

// What's painted under a page: a frame's shows what it's over, unless
// their colour schemes differ.
func TestCanvasFills(t *testing.T) {
	white, dark := style.Color{R: 1, G: 1, B: 1, A: 1}, style.RGB8(0x12, 0x12, 0x12)
	half := style.Color{A: 0.5}
	light, darkHost := &style.Style{ColorScheme: "light"}, &style.Style{ColorScheme: "dark", Dark: true}
	for _, c := range []struct {
		css  string
		host *style.Style
		want []style.Color
	}{
		{"", nil, []style.Color{white}},
		{"", light, nil},
		{"", darkHost, []style.Color{white}},
		{"html{color-scheme:dark}", nil, []style.Color{dark}},
		{"html{color-scheme:dark}", light, []style.Color{dark}},
		{"html{color-scheme:dark}", darkHost, nil},
		{"body{background:rgba(0,0,0,.5)}", nil, []style.Color{white, half}},
		{"body{background:rgba(0,0,0,.5)}", light, []style.Color{half}},
		{"html{background:#fff}", light, []style.Color{white}},
	} {
		p, _ := lay(t, "<!doctype html><style>"+c.css+"</style><body>x", 400)
		p.Host = c.host
		if got := p.fills(); !slices.Equal(got, c.want) {
			t.Errorf("%q in %+v: %v, want %v", c.css, c.host != nil, got, c.want)
		}
	}
}
