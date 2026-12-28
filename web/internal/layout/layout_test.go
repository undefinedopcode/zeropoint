package layout

import (
	"encoding/base64"
	"fmt"
	"github.com/undefinedopcode/zeropoint/web/internal/svg"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

var sys = text.New(1024, nil)

// lay lays src out in a viewport w wide (images, if given, are their
// natural sizes).
func lay(t testing.TB, src string, w float32, images ...map[string][2]int) (*Page, *dom.Document) {
	t.Helper()
	doc, err := dom.ParseString(src)
	if err != nil {
		t.Fatal(err)
	}
	st := style.New(css.Env{Width: float64(w), Height: 600, Scale: 1})
	st.LoadDocument(doc, nil, nil)
	st.Compute(doc)
	root := Build(doc, nil)
	l := &Layout{Text: sys, Quirks: doc.Quirks}
	if len(images) > 0 {
		l.Images = func(u string) (int, int, bool) {
			s, ok := images[0][u]
			return s[0], s[1], ok && s[0] >= 0 // a negative width: it failed
		}
	}
	return l.Run(root, w, 600), doc
}

// rect is an element's border box, by id.
func rect(t testing.TB, p *Page, doc *dom.Document, id string) [4]float32 {
	t.Helper()
	n := doc.ByID(id)
	if n == nil {
		t.Fatalf("no #%s", id)
	}
	r, ok := p.Rects()[n]
	if !ok {
		t.Fatalf("#%s has no box", id)
	}
	return r
}

func near(a, b float32) bool { return math.Abs(float64(a-b)) < 0.51 }

// lines are a block's lines' texts.
func lines(t testing.TB, p *Page, doc *dom.Document, id string) []string {
	t.Helper()
	var b *Box
	var find func(x *Box)
	find = func(x *Box) {
		if x.Node == doc.ByID(id) && x.Kind == Block && x.Pseudo == "" {
			b = x
		}
		for _, c := range x.Children {
			find(c)
		}
	}
	find(p.Root)
	if b == nil {
		t.Fatalf("no block #%s", id)
	}
	var out []string
	for _, ln := range b.Lines {
		var sb strings.Builder
		for _, f := range ln.Frags {
			if f.Kind == FragText {
				sb.WriteString(f.Text)
			}
		}
		out = append(out, sb.String())
	}
	return out
}

const page = `<!doctype html><body style="margin:0;font: 16px/20px Arial">`

func TestMarginCollapsing(t *testing.T) {
	p, doc := lay(t, page+`
<div id="a" style="margin-bottom:20px;height:10px"></div>
<div id="b" style="margin-top:30px;height:10px"></div>
<div id="wrap" style="margin-top:10px"><div id="inner" style="margin-top:40px;height:10px"></div></div>
<div id="empty" style="margin:15px 0"></div>
<div id="c" style="margin-top:5px;height:10px"></div>
<div id="neg" style="margin-top:-8px;height:10px"></div>
<div id="pad" style="padding-top:1px"><div id="kid" style="margin-top:12px;height:10px"></div></div>`, 400)
	for _, c := range []struct {
		id string
		y  float32
	}{
		{"a", 0}, {"b", 40}, // 30 wins over 20
		{"wrap", 90}, {"inner", 90}, // the child's 40 collapses with the parent's 10
		{"c", 115},   // 100 + max(15, 15, 5)
		{"neg", 117}, // 125 - 8
		{"pad", 127}, {"kid", 140},
	} {
		if r := rect(t, p, doc, c.id); !near(r[1], c.y) {
			t.Errorf("#%s at y %v, want %v", c.id, r[1], c.y)
		}
	}
	// The body's own margin collapses with its first child's: an h1's
	// margin pushes the body down.
	p, doc = lay(t, `<!doctype html><body id="body"><h1 id="h" style="margin-top:30px">x</h1>`, 400)
	if b, h := rect(t, p, doc, "body"), rect(t, p, doc, "h"); !near(b[1], 30) || !near(h[1], 30) {
		t.Errorf("body at %v, h1 at %v; want both at 30", b[1], h[1])
	}
}

func TestWidths(t *testing.T) {
	p, doc := lay(t, page+`
<div id="auto" style="margin:0 10px"></div>
<div id="fixed" style="width:100px;padding:5px;border:2px solid"></div>
<div id="bb" style="width:100px;padding:5px;border:2px solid;box-sizing:border-box"></div>
<div id="centre" style="width:200px;margin:0 auto"></div>
<div id="right" style="width:200px;margin-left:auto"></div>
<div id="pct" style="width:25%"></div>
<div id="calc" style="width:calc(50% - 20px)"></div>
<div id="max" style="max-width:150px"></div>
<div id="min" style="width:10px;min-width:60px"></div>`, 400)
	for _, c := range []struct {
		id   string
		x, w float32
	}{
		{"auto", 10, 380}, {"fixed", 0, 114}, {"bb", 0, 100}, {"centre", 100, 200}, {"right", 200, 200},
		{"pct", 0, 100}, {"calc", 0, 180}, {"max", 0, 150}, {"min", 0, 60},
	} {
		if r := rect(t, p, doc, c.id); !near(r[0], c.x) || !near(r[2], c.w) {
			t.Errorf("#%s at x %v width %v, want %v %v", c.id, r[0], r[2], c.x, c.w)
		}
	}
}

func TestHeights(t *testing.T) {
	p, doc := lay(t, page+`
<div id="text">one line</div>
<div id="two" style="width:60px">two words</div>
<div id="h" style="height:50px;max-height:30px"></div>
<div id="minh" style="min-height:40px">x</div>
<div id="lh" style="line-height:32px">x</div>`, 400)
	for _, c := range []struct {
		id string
		h  float32
	}{{"text", 20}, {"two", 40}, {"h", 30}, {"minh", 40}, {"lh", 32}} {
		if r := rect(t, p, doc, c.id); !near(r[3], c.h) {
			t.Errorf("#%s height %v, want %v", c.id, r[3], c.h)
		}
	}
}

// An inline-block's or image's percentage height is of its containing
// block's height when that's definite (YouTube's thumbnails are 100% of
// an absolutely positioned box), and is auto when it isn't.
func TestAtomicInlinePercentHeight(t *testing.T) {
	p, doc := lay(t, page+`
<div style="height:150px"><span id="ib" style="display:inline-block;width:50px;height:100%"></span></div>
<div style="height:150px"><img id="img" alt="" style="display:inline-block;width:50px;height:50%"></div>
<div style="position:relative;width:200px;padding-top:120px"><div style="position:absolute;top:0;left:0;width:100%;height:100%"><img id="thumb" alt="" style="display:inline-block;width:100%;height:100%;min-height:1px"></div></div>
<div><span id="auto" style="display:inline-block;width:50px;height:100%">x</span></div>`, 400)
	for _, c := range []struct {
		id string
		h  float32
	}{{"ib", 150}, {"img", 75}, {"thumb", 120}, {"auto", 20}} {
		if r := rect(t, p, doc, c.id); !near(r[3], c.h) {
			t.Errorf("#%s height %v, want %v", c.id, r[3], c.h)
		}
	}
}

func TestLineBreaking(t *testing.T) {
	p, doc := lay(t, page+`
<p id="wrap" style="width:120px">one two three four five six</p>
<p id="nowrap" style="width:120px;white-space:nowrap">one two three four five six</p>
<p id="pre" style="white-space:pre">  a  b
c</p>
<p id="br">first<br>second</p>
<p id="collapse">  lots   of   <b> space </b>  here  </p>
<p id="anywhere" style="width:40px;overflow-wrap:anywhere">abcdefghijkl</p>
<p id="long" style="width:40px">abcdefghijkl mn</p>
<p id="url" style="width:60px">a/bcdefgh?ijk</p>`, 400)
	for _, c := range []struct {
		id   string
		want string
	}{
		{"wrap", "one two three|four five six"},
		{"nowrap", "one two three four five six"},
		{"pre", "  a  b|c"},
		{"br", "first|second"},
		{"collapse", "lots of space here"},
		{"long", "abcdefghijkl|mn"},
		{"url", "a/bcdefgh?|ijk"},
	} {
		if got := strings.Join(lines(t, p, doc, c.id), "|"); got != c.want {
			t.Errorf("#%s lines %q, want %q", c.id, got, c.want)
		}
	}
	got := lines(t, p, doc, "anywhere")
	if len(got) < 2 || strings.Join(got, "") != "abcdefghijkl" {
		t.Errorf("overflow-wrap: anywhere lines %q", got)
	}
}

func TestTextAlign(t *testing.T) {
	p, _ := lay(t, page+`
<p id="c" style="width:200px;text-align:center">ab</p>
<p id="r" style="width:200px;text-align:right">ab</p>
<p id="j" style="width:100px;text-align:justify">aa bb cc dd ee ff gg</p>
<p id="i" style="width:200px;text-indent:30px">ab</p>`, 400)
	frag := func(id string, line int) (Frag, float32) {
		var out Frag
		var lw float32
		var find func(b *Box)
		find = func(b *Box) {
			if b.Node != nil && b.Node.ID() == id && len(b.Lines) > line {
				ln := b.Lines[line]
				out, lw = ln.Frags[0], ln.X
			}
			for _, k := range b.Children {
				find(k)
			}
		}
		find(p.Root)
		return out, lw
	}
	c, cx := frag("c", 0)
	if !near(c.X-cx, (200-c.W)/2) {
		t.Errorf("centred at %v (width %v)", c.X-cx, c.W)
	}
	r, rx := frag("r", 0)
	if !near(r.X-rx+r.W, 200) {
		t.Errorf("right-aligned ends at %v", r.X-rx+r.W)
	}
	j, _ := frag("j", 0)
	if !near(j.W, 100) {
		t.Errorf("justified line is %v wide, want 100", j.W)
	}
	i, ix := frag("i", 0)
	if !near(i.X-ix, 30) {
		t.Errorf("indented by %v", i.X-ix)
	}
}

func TestVerticalAlign(t *testing.T) {
	p, doc := lay(t, page+`<p>x<span id="sub" style="vertical-align:sub">s</span><span id="sup" style="vertical-align:super">s</span><span id="base">b</span><span id="big" style="font-size:40px">B</span></p>`, 400)
	base, sub, sup, big := rect(t, p, doc, "base"), rect(t, p, doc, "sub"), rect(t, p, doc, "sup"), rect(t, p, doc, "big")
	if !(sub[1] > base[1] && sup[1] < base[1]) {
		t.Errorf("sub at %v, super at %v, baseline text at %v", sub[1], sup[1], base[1])
	}
	// Bigger text sits on the same baseline: its top is higher.
	if !(big[1] < base[1] && big[1]+big[3] > base[1]+base[3]) {
		t.Errorf("40px text %v around 16px text %v", big, base)
	}
}

func TestInlineBlockAndImages(t *testing.T) {
	imgs := map[string][2]int{"a.png": {40, 20}}
	p, doc := lay(t, page+`<p id="p">a <span id="ib" style="display:inline-block;padding:2px">pill</span> b
<img id="nat" src="a.png"> <img id="w" src="a.png" width="80"> <img id="none" src="missing.png">
<img id="both" src="missing.png" width="10" height="12"> <img id="ar" src="missing.png" style="width:30px;aspect-ratio:3/1"></p>`, 400, imgs)
	ib := rect(t, p, doc, "ib")
	if ib[2] < 20 || ib[2] > 60 {
		t.Errorf("inline-block shrinks to its content: %v wide", ib[2])
	}
	for _, c := range []struct {
		id   string
		w, h float32
	}{{"nat", 40, 20}, {"w", 80, 40}, {"none", 0, 0}, {"both", 10, 12}, {"ar", 30, 10}} {
		r := rect(t, p, doc, c.id)
		if !near(r[2], c.w) || !near(r[3], c.h) {
			t.Errorf("#%s is %vx%v, want %vx%v", c.id, r[2], r[3], c.w, c.h)
		}
	}
	// Images sit on the baseline: the bottom of the natural image is at
	// the text's baseline.
	nat, pp := rect(t, p, doc, "nat"), rect(t, p, doc, "p")
	if nat[1] < pp[1] {
		t.Errorf("image above its paragraph: %v in %v", nat, pp)
	}
}

func TestLists(t *testing.T) {
	p, doc := lay(t, page+`<ol id="ol"><li id="one">one</li><li>two</li><li value="7">seven</li><li>eight</li></ol>
<ul><li id="disc">x</li></ul><ol type="a" style="list-style-type:lower-roman"><li>x</li><li>y</li></ol>`, 400)
	var markers []string
	var find func(b *Box)
	find = func(b *Box) {
		if b.Marker != nil && len(b.Marker.Lines) > 0 {
			var sb strings.Builder
			for _, f := range b.Marker.Lines[0].Frags {
				if f.Kind == FragText {
					sb.WriteString(f.Text)
				} else if f.Kind == FragAtomic {
					sb.WriteString(f.Box.Replaced.Symbol)
				}
			}
			markers = append(markers, strings.TrimSpace(sb.String()))
			ln, first := b.Marker.Lines[0], b.Lines[0]
			if !near(ln.Y+ln.Baseline, first.Y+first.Baseline) || ln.X+ln.W > first.X+0.5 {
				t.Errorf("marker %q isn't beside the first line", sb.String())
			}
		}
		for _, c := range b.Children {
			find(c)
		}
	}
	find(p.Root)
	want := "1.|2.|7.|8.|disc|i.|ii."
	if got := strings.Join(markers, "|"); got != want {
		t.Errorf("markers %q, want %q", got, want)
	}
	if one := rect(t, p, doc, "one"); !near(one[0], 40) {
		t.Errorf("list items are indented 40px: %v", one[0])
	}
}

func TestGeneratedContent(t *testing.T) {
	p, doc := lay(t, page+`<style>.c{counter-reset:n}.c p::before{counter-increment:n;content:"(" counter(n) ") "}
q::before{content:open-quote}q::after{content:close-quote}</style>
<div class="c"><p id="a">A</p><p id="b">B</p></div><p id="q"><q>hi</q></p>`, 400)
	if got := strings.Join(lines(t, p, doc, "b"), ""); got != "(2) B" {
		t.Errorf("counter: %q", got)
	}
	if got := strings.Join(lines(t, p, doc, "q"), ""); got != "“hi”" {
		t.Errorf("quotes: %q", got)
	}
}

func TestBlockInInline(t *testing.T) {
	p, doc := lay(t, page+`<div id="d"><span id="s">before<div id="blk">block</div>after</span></div>`, 400)
	var d *Box
	var find func(b *Box)
	find = func(b *Box) {
		if b.Node == doc.ByID("d") && b.Kind == Block {
			d = b
		}
		for _, c := range b.Children {
			find(c)
		}
	}
	find(p.Root)
	if len(d.Children) != 3 || !d.Children[0].Anonymous || d.Children[1].Node != doc.ByID("blk") || !d.Children[2].Anonymous {
		t.Fatalf("children: %d", len(d.Children))
	}
	// The span's box reaches from its first text's to its last's, round
	// the block (as Chrome's getBoundingClientRect).
	if s := rect(t, p, doc, "s"); !near(s[1], 1) || !near(s[3], 57) || !near(s[2], 400) {
		t.Errorf("the span reaches round the block: %v", s)
	}
}

func TestDisplay(t *testing.T) {
	p, doc := lay(t, page+`<div id="none" style="display:none">x</div><div style="display:contents"><p id="in">in</p></div>`, 400)
	if _, ok := p.Rects()[doc.ByID("none")]; ok {
		t.Error("display: none has a box")
	}
	if r := rect(t, p, doc, "in"); r[3] != 20 {
		t.Errorf("display: contents's child: %v", r)
	}
}

func TestHitTest(t *testing.T) {
	p, doc := lay(t, page+`<p>Some text and <a id="a" href="x">a link</a> here.</p>`, 400)
	r := rect(t, p, doc, "a")
	n := p.HitTest(r[0]+2, r[1]+r[3]/2)
	for n != nil && !n.IsElement() {
		n = n.Parent
	}
	if n != doc.ByID("a") {
		t.Errorf("hit %v", n)
	}
	if y, ok := p.Top(doc.ByID("a")); !ok || !near(y, r[1]) {
		t.Errorf("Top %v %v", y, ok)
	}
}

func TestQuirksLineHeight(t *testing.T) {
	// In quirks mode a line holding only an image is the image's height.
	imgs := map[string][2]int{"a.png": {10, 10}}
	p, doc := lay(t, `<body style="margin:0"><div id="d"><img src="a.png"></div>`, 400, imgs)
	if r := rect(t, p, doc, "d"); !near(r[3], 10) {
		t.Errorf("quirks: %v", r[3])
	}
	p, doc = lay(t, `<!doctype html><body style="margin:0"><div id="d"><img src="a.png"></div>`, 400, imgs)
	if r := rect(t, p, doc, "d"); r[3] <= 10 {
		t.Errorf("standards: the line's strut adds descent below the image: %v", r[3])
	}
}

func TestCorpusNeverPanics(t *testing.T) {
	files, _ := filepath.Glob("../../testdata/corpus/*.html")
	if len(files) == 0 {
		t.Skip("no corpus")
	}
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range []float32{1024, 320, 0} {
			p, _ := lay(t, string(src), w)
			if p.Height < 600 || math.IsNaN(float64(p.Height)) {
				t.Errorf("%s at %v: height %v", f, w, p.Height)
			}
		}
	}
}

func TestNeverPanics(t *testing.T) {
	for _, src := range []string{
		``, `<html></html>`, `text only`, `<p>`, `<span><div><span><div>x</div></span></div></span>`,
		`<ul><li style="display:inline">x</li></ul>`, `<li>orphan</li>`, `<img>`, `<img src="">`,
		`<input><select><option>a</option></select><textarea>t</textarea><button>b</button>`,
		`<p style="width:-10px;padding:-5px">x</p>`, `<p style="font-size:0">x</p>`, `<p style="letter-spacing:-100px">abc</p>`,
		`<p style="white-space:pre">` + strings.Repeat("\t", 50) + `</p>`, `<div style="display:inline-block"><div style="display:inline-block"></div></div>`,
		`<p style="text-indent:-500px">x</p>`, `<svg width="10" height="10"><rect/></svg>`, `<br><br><br>`,
		`<span style="vertical-align:top"><span style="vertical-align:bottom">x</span></span>`,
		`<p>` + strings.Repeat("word ", 2000) + `</p>`, `<b>` + strings.Repeat("<i>", 300) + "deep",
		"שלום world مرحبا", `<p style="text-transform:capitalize">ß ﬁ x</p>`,
	} {
		for _, w := range []float32{400, 1} {
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("%q at %v: %v", src, w, r)
					}
				}()
				lay(t, src, w)
			}()
		}
	}
}

// Example output for debugging: the tree with positions.
func dump(b *Box, depth int, sb *strings.Builder) {
	name := "anon"
	if b.Node != nil {
		name = b.Node.Tag
	}
	fmt.Fprintf(sb, "%s%s %v,%v %vx%v\n", strings.Repeat("  ", depth), name, b.X, b.Y, b.W, b.H)
	for _, ln := range b.Lines {
		for _, f := range ln.Frags {
			fmt.Fprintf(sb, "%s  %q %v,%v %vx%v\n", strings.Repeat("  ", depth), f.Text, f.X, f.Y, f.W, f.H)
		}
	}
	for _, c := range b.Children {
		if c.Kind == Block {
			dump(c, depth+1, sb)
		}
	}
}

var _ = dump

// A box with pointer-events: none isn't hit: what's under it is.
func TestHitPointerEventsNone(t *testing.T) {
	src := `<body style="margin:0"><button id=b style="width:100px;height:40px">SSO</button>
<div id=o style="position:absolute;left:0;top:0;width:300px;height:300px;pointer-events:none"><span id=s>over</span></div>
<div id=c style="position:absolute;left:200px;top:0;width:50px;height:50px"></div>`
	p, doc := lay(t, src, 800)
	if n := p.HitTest(10, 30); n == nil || n.ID() != "b" && (n.Parent == nil || n.Parent.ID() != "b") {
		t.Errorf("under the overlay: hit %v, want the button", n)
	}
	if n := p.HitTest(210, 10); n != doc.ByID("c") {
		t.Errorf("a box over it that takes clicks: hit %v", n)
	}
}

// An inline <svg>'s shapes take their paint from the page's style
// sheets (styled-components' icons: fill none, stroke currentColor),
// over their presentation attributes, and currentColor is their color.
func TestInlineSVGPaintFromCSS(t *testing.T) {
	p, doc := lay(t, page+`<style>
.ic { color: rgb(0, 0, 255) } .ic .a { fill: rgb(0, 200, 0) } .ic .b { fill: none; stroke: currentColor; stroke-width: 4 }
.ic g { fill: currentColor }
</style><svg id=s class=ic width=30 height=10 viewBox="0 0 30 10">
<rect class="a" x="0" y="0" width="10" height="10" fill="red"/><rect class="b" x="12" y="2" width="6" height="6" fill="red"/>
<g><rect x="20" y="0" width="10" height="5"/><rect x="20" y="5" width="10" height="5" fill="rgb(255,0,0)"/></g></svg>`, 400)
	b := p.BoxOf(doc.ByID("s"))
	if b == nil || b.Replaced == nil {
		t.Fatal("no svg box")
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(b.Replaced.URL, "data:image/svg+xml;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := svg.Parse(data)
	if err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	px := d.Render(30, 10)
	at := func(x, y int) [3]byte { i := (y*30 + x) * 4; return [3]byte{px[i], px[i+1], px[i+2]} }
	for _, c := range []struct {
		x, y int
		want [3]byte
		what string
	}{
		{5, 5, [3]byte{0, 200, 0}, "a class's fill over the attribute"},
		{15, 5, [3]byte{0, 0, 0}, "fill none: the inside unpainted"},
		{12, 5, [3]byte{0, 0, 255}, "stroke currentColor"},
		{25, 2, [3]byte{0, 0, 255}, "fill inherited from a group's rule"},
		{25, 8, [3]byte{255, 0, 0}, "an attribute over an inherited fill"},
	} {
		if got := at(c.x, c.y); got != c.want {
			t.Errorf("%s: (%d,%d) is %v, want %v\n%s", c.what, c.x, c.y, got, c.want, data)
		}
	}
}

// What the page's style sheets hide in an inline <svg>, or make
// transparent, isn't drawn: Material's select arrow is two triangles,
// one of them opacity 0 till the menu opens.
func TestInlineSVGHiddenByCSS(t *testing.T) {
	p, doc := lay(t, page+`<style>
.ic .up { opacity: 0 } .ic .gone { display: none } .ic .hid { visibility: hidden }
</style><svg id=s class=ic width=40 height=10 viewBox="0 0 40 10">
<rect x="0" y="0" width="10" height="10" fill="rgb(0,0,255)"/><rect class="up" x="10" y="0" width="10" height="10" fill="red"/>
<rect class="gone" x="20" y="0" width="10" height="10" fill="red"/><rect class="hid" x="30" y="0" width="10" height="10" fill="red"/></svg>`, 400)
	b := p.BoxOf(doc.ByID("s"))
	if b == nil || b.Replaced == nil {
		t.Fatal("no svg box")
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(b.Replaced.URL, "data:image/svg+xml;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	d, err := svg.Parse(data)
	if err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	px := d.Render(40, 10)
	at := func(x, y int) [4]byte { i := (y*40 + x) * 4; return [4]byte{px[i], px[i+1], px[i+2], px[i+3]} }
	if got := at(5, 5); got != [4]byte{0, 0, 255, 255} {
		t.Errorf("the shown rect: %v", got)
	}
	for _, x := range []int{15, 25, 35} {
		if got := at(x, 5); got[3] != 0 {
			t.Errorf("(%d,5) drawn: %v\n%s", x, got, data)
		}
	}
}

// A <video> shows its poster (nothing plays here), which also sizes it;
// with none it's an empty 300x150.
func TestVideoPoster(t *testing.T) {
	p, doc := lay(t, page+`<video id=v poster="/still.jpg"></video><video id=w></video>`, 800)
	if b := p.BoxOf(doc.ByID("v")); b == nil || b.Replaced == nil || !strings.HasSuffix(b.Replaced.URL, "/still.jpg") {
		t.Errorf("poster: %+v", b)
	}
	if b := p.BoxOf(doc.ByID("w")); b == nil || b.Replaced == nil || b.Replaced.URL != "" || b.W != 300 || b.H != 150 {
		t.Errorf("no poster: %+v", b)
	}
}

// A control given a width keeps its height: it has a natural size but no
// natural ratio. Google's search box (a one-row textarea 700px wide) was
// as tall as an image of its default size would be.
func TestControlWidthKeepsHeight(t *testing.T) {
	p, doc := lay(t, `<textarea id=a rows=1 style="line-height:22px;padding:0;border:0;width:600px"></textarea>
<textarea id=b rows=2 style="line-height:20px;padding:0;border:0;width:50px;display:block"></textarea>
<input id=c style="line-height:22px;height:auto;padding:0;border:0;width:700px">`, 1024)
	for id, h := range map[string]float32{"a": 22, "b": 40} {
		if b := boxOf(t, p, doc, id); b.H != h {
			t.Errorf("%s: %vx%v, want height %v", id, b.W, b.H, h)
		}
	}
	if b := boxOf(t, p, doc, "c"); b.H > 40 {
		t.Errorf("input: %vx%v, its height went with its width", b.W, b.H)
	}
}

// A grid item's percentage width is of its grid area, not the grid:
// Google's side panel (width: 100%, and a round() of 100% after it) was
// as wide as the page.
func TestGridItemPercentWidth(t *testing.T) {
	p, doc := lay(t, `<div style="display:grid;grid-template-columns:1fr 300px;width:1000px">
<div id=a style="grid-column:2;width:100%">a</div></div>
<div style="display:grid;grid-template-columns:1fr 300px;width:1000px">
<div id=b style="grid-column:2;width:100%;width:calc(round(nearest, 100% + .2px, 1px) + .02px)">b</div></div>
<div style="display:grid;grid-template-columns:1fr repeat(3, 100px) 1fr;width:1000px">
<div id=c style="grid-column:span 2/-2;width:50%;max-width:min(80px, 100%)">c</div></div>`, 1024)
	for id, want := range map[string][2]float32{"a": {700, 300}, "b": {700, 300.02}, "c": {450, 80}} {
		b := boxOf(t, p, doc, id)
		x := b.X - b.Parent.X // in its grid
		if abs32(x-want[0]) > 0.01 || abs32(b.W-want[1]) > 0.01 {
			t.Errorf("%s: at %v, %v wide; want %v, %v", id, x, b.W, want[0], want[1])
		}
	}
}

// A button's content is in its middle when the button is taller than it,
// as in browsers; a div's stays at its top.
func TestButtonCentresContent(t *testing.T) {
	p, doc := lay(t, `<button id=b style="display:block;height:50px;width:44px;padding:0;border:0"><div id=i style="height:24px;width:24px;margin:auto"></div></button>
<button id=t style="height:60px;padding:0;border:0;font-size:10px;line-height:20px">text</button>
<div id=d style="height:50px"><div id=j style="height:24px"></div></div>`, 1024)
	b, i := boxOf(t, p, doc, "b"), boxOf(t, p, doc, "i")
	if y := i.Y - b.Y; abs32(y-13) > 0.01 {
		t.Errorf("icon %v from the button's top, want 13", y)
	}
	tb := boxOf(t, p, doc, "t")
	if len(tb.Lines) == 0 || abs32(tb.Lines[0].Y-tb.Y-20) > 0.01 {
		t.Errorf("text line %v from the button's top, want 20", tb.Lines[0].Y-tb.Y)
	}
	if d, j := boxOf(t, p, doc, "d"), boxOf(t, p, doc, "j"); j.Y != d.Y {
		t.Errorf("a div's content moved: %v", j.Y-d.Y)
	}
}

// An inline-block holding only a float has no line box, so it sits on
// its bottom edge: a line with only the float on it gave it a baseline
// (Google's apps button, its link floated, sat 9px low).
func TestInlineBlockOfAFloatSitsOnItsBottom(t *testing.T) {
	p, doc := lay(t, `<!doctype html><div style="font:40px sans-serif;display:flex;height:0"><div><div id=d style="display:inline-block;height:48px;padding:4px;box-sizing:border-box"><a style="display:block;float:right;padding:8px"><svg viewBox="0 0 24 24" style="width:24px;height:24px"></svg></a></div></div></div>
<div id=p style="font:14px sans-serif"><div id=e style="display:inline-block;height:48px">x</div></div>`, 1024)
	d := boxOf(t, p, doc, "d")
	if y := d.Y - d.Parent.Parent.Y; abs32(y) > 0.01 {
		t.Errorf("the inline-block is %v below its line's top, want 0", y)
	}
	// With text it sits on the text's baseline, as before.
	if e := boxOf(t, p, doc, "e"); e.LastBaseline < 0 || e.LastBaseline > 20 {
		t.Errorf("an inline-block with text: baseline %v", e.LastBaseline)
	}
}
