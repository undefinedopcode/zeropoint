package layout

import (
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// throughMasks is how much of a pixel each of the page's masked layers
// lets through, from its window's corner.
func throughMasks(l *render.List, x, y float32) []float32 {
	var out []float32
	for _, ly := range l.Layers {
		if len(ly.Mask) == 0 {
			continue
		}
		v := float32(1)
		for _, m := range ly.Mask {
			r := m.Rect
			if x < r.X || y < r.Y || x >= r.X+r.W || y >= r.Y+r.H {
				v = 0
				continue
			}
			px := int((x - r.X) / r.W * float32(m.Src.W))
			py := int((y - r.Y) / r.H * float32(m.Src.H))
			v *= float32(m.Src.Pix[4*(py*m.Src.W+px)+3]) / 255
		}
		out = append(out, v)
	}
	return out
}

func TestMixedMasks(t *testing.T) {
	const left, right = "linear-gradient(90deg,#000 50%,transparent 50%)", "linear-gradient(90deg,transparent 50%,#000 50%)"
	for _, c := range []struct {
		style       string
		left, right float32
	}{
		{"mask-image:" + left, 1, 0},
		{"mask-image:" + left + "," + right, 1, 1}, // (added, not multiplied)
		{"mask-image:" + left + "," + right + ";mask-composite:intersect", 0, 0},
		{"mask-image:" + left + "," + left + ";mask-composite:exclude", 0, 0},
		{"mask-image:linear-gradient(#000,#000)," + left + ";mask-composite:subtract", 0, 1},
		{"mask-image:linear-gradient(#f00,#f00);mask-mode:luminance", 0.2125, 0.2125},
		{"mask-image:url(#m)", 1, 0},
		{"mask-image:url(#m);mask-mode:alpha", 1, 1},
		{"mask-image:url(#nope)," + left, 1, 0},
		{"mask-image:" + left + ";mask-origin:content-box;padding:0 0 0 50px;box-sizing:border-box;mask-repeat:no-repeat", 0, 1},
	} {
		p, _ := lay(t, page+`<svg style="position:absolute" width=0 height=0><mask id=m maskUnits=userSpaceOnUse width=100 height=50>
<rect width=50 height=50 fill=white /><rect x=50 width=50 height=50 fill=black /></mask></svg>
<div style="position:absolute;top:0;left:0;width:100px;height:50px;background:red;`+c.style+`"></div>`, 400)
		l := painted(p, 1, 0)
		// (the content box's left half begins half way)
		a, b := throughMasks(l, 20, 25), throughMasks(l, 70, 25)
		if len(a) != 1 {
			if c.left != 0 || c.right != 0 || len(a) != 0 { // (nothing through: maybe no layer)
				t.Errorf("%s: %d masked layers", c.style, len(a))
			}
			continue
		}
		if d := a[0] - c.left; d > 0.01 || d < -0.01 {
			t.Errorf("%s: left %g, want %g", c.style, a[0], c.left)
		}
		if d := b[0] - c.right; d > 0.01 || d < -0.01 {
			t.Errorf("%s: right %g, want %g", c.style, b[0], c.right)
		}
	}
}

// An inline box's mask runs on from line to line, and its clip-path is of
// its first line's box.
func TestInlineMasks(t *testing.T) {
	p, _ := lay(t, page+`<div style="position:absolute;top:0;left:0;width:100px;line-height:20px;font-size:16px"><span id=a style="mask-image:linear-gradient(90deg,#000 50%,transparent 50%)"><b style="display:inline-block;width:90px;height:10px;background:red"></b> <b style="display:inline-block;width:90px;height:10px;background:red"></b></span></div>`, 400)
	l := painted(p, 1, 0)
	one, two := throughMasks(l, 40, 10), throughMasks(l, 40, 30)
	if len(one) != 1 || one[0] < 0.99 || two[0] > 0.01 {
		t.Errorf("through the first line %v, the second %v; want all, none", one, two)
	}
}

// Percentages of an inline box's margins and padding are of the width of
// what its lines are in, and its content box is inside them.
func TestInlineEdges(t *testing.T) {
	p, doc := lay(t, page+`<div style="width:400px"><span id=a style="margin-left:5%;padding:0 10%;border:4px solid"><b style="display:inline-block;width:50px;height:10px"></b></span></div>`, 600)
	b := p.BoxOf(doc.ByID("a"))
	r, ok := piecesRound(b)
	if !ok || !near(r[0], 20) || !near(r[2], 50+80+8) {
		t.Errorf("its piece is %v; want from 20, 138 wide", r)
	}
	if x, _, w, _ := edgeBox(b, r[0], r[1], r[2], r[3], "content-box"); !near(x, 64) || !near(w, 50) {
		t.Errorf("its content box is from %g, %g wide; want 64, 50", x, w)
	}
}

// An <svg>'s elements are drawn with the masks and clip-paths the page's
// style sheets give them, over their attributes'.
func TestSVGCutByStyle(t *testing.T) {
	_, doc := lay(t, page+`<style>#a{mask:url(#m);clip-path:inset(10px)}#b{clip-path:none}svg{zoom:2}</style>
<svg id=s><mask id=m></mask><rect id=a /><rect id=b clip-path="url(#q)" /></svg>`, 400)
	for id, want := range map[string]string{"a": ";mask:url(#m)|;clip-path:inset(10px)", "b": ";clip-path:none"} {
		x := doc.ByID(id)
		got := svgStyle(x, doc.ByID("s"), nil, nil)
		for w := range strings.SplitSeq(want, "|") {
			if !strings.Contains(got, w) {
				t.Errorf("#%s's style is %q, without %q", id, got, w)
			}
		}
	}
}
