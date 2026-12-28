package layout

import (
	"strings"
	"testing"
)

func TestAbsolute(t *testing.T) {
	p, doc := lay(t, page+`<div id="cb" style="position:relative;margin:10px;padding:5px;border:2px solid;height:100px">
<div id="tl" style="position:absolute;top:4px;left:6px;width:20px;height:10px"></div>
<div id="br" style="position:absolute;bottom:0;right:0;width:20px;height:10px"></div>
<div id="st" style="position:absolute;left:10px;right:30px;top:0;bottom:50%"></div>
<div id="c" style="position:absolute;inset:0;margin:auto;width:40px;height:20px"></div>
<div id="fit" style="position:absolute;top:0;right:0">shrinks</div>
<div id="mm" style="position:absolute;left:0;right:0;max-width:50px;min-height:30px"></div>
</div>
<div id="vp" style="position:absolute;right:0;bottom:0;width:10px;height:10px"></div>`, 400)
	// The containing block is the padding box: 12,12 (margin and
	// border), 376 by 110.
	for _, c := range []struct {
		id         string
		x, y, w, h float32
	}{
		{"tl", 18, 16, 20, 10},
		{"br", 12 + 376 - 20, 12 + 110 - 10, 20, 10},
		{"st", 22, 12, 376 - 40, 55},
		{"c", 12 + (376-40)/2, 12 + (110-20)/2, 40, 20},
		{"mm", 12, 17, 50, 30},   // no top or bottom: its static position, the content's top
		{"vp", 390, 590, 10, 10}, // no positioned ancestor: the viewport
	} {
		r := rect(t, p, doc, c.id)
		if !near(r[0], c.x) || !near(r[1], c.y) || !near(r[2], c.w) || !near(r[3], c.h) {
			t.Errorf("#%s is %v, want %v", c.id, r, [4]float32{c.x, c.y, c.w, c.h})
		}
	}
	if f := rect(t, p, doc, "fit"); f[2] > 80 || !near(f[0]+f[2], 388) {
		t.Errorf("an absolute box with auto width shrinks to fit, from its right: %v", f)
	}
	// It doesn't take room: the containing block is as tall as it says.
	if cb := rect(t, p, doc, "cb"); !near(cb[3], 114) {
		t.Errorf("containing block %v", cb)
	}
}

func TestStaticPosition(t *testing.T) {
	p, doc := lay(t, page+`<div style="position:relative"><p style="margin:0">before</p>
<div id="s" style="position:absolute">static</div><p id="after" style="margin:0">after</p>
<p style="margin:0">text <span id="in" style="position:absolute">in a line</span> more</p></div>`, 400)
	if s, a := rect(t, p, doc, "s"), rect(t, p, doc, "after"); !near(s[1], 20) || !near(a[1], 20) {
		t.Errorf("static position %v, and what follows %v: both at 20", s, a)
	}
	if in := rect(t, p, doc, "in"); !near(in[1], 40) || in[0] < 20 {
		t.Errorf("static position in a line: %v", in)
	}
}

// A block-level absolute box after inline content starts a line of its
// own, below it, as a block would (Chrome's): a typeahead's results after
// its full-width input go under it, not beside it. One that was inline
// stays on its line.
func TestStaticPositionBlockAfterInline(t *testing.T) {
	p, doc := lay(t, page+`<form style="position:relative;width:400px;margin:0"><input id=i style="display:inline-block;width:100%;height:40px;border:0;padding:0;box-sizing:border-box"><div id=r style="position:absolute;width:100%">results</div></form>
<div style="position:relative;width:400px;margin-top:100px"><div id=b style="position:absolute">x</div>text <span id=s style="position:absolute">y</span><span id=k style="position:absolute;display:block">z</span></div>`, 800)
	i, r := rect(t, p, doc, "i"), rect(t, p, doc, "r")
	if !near(r[0], i[0]) || !near(r[1], i[1]+40) {
		t.Errorf("results at %v, input at %v: want under it", r, i)
	}
	b, s, k := rect(t, p, doc, "b"), rect(t, p, doc, "s"), rect(t, p, doc, "k")
	if !near(b[1], 140) || !near(b[0], 0) {
		t.Errorf("a block at the line's start: %v, want 0,140", b)
	}
	if !near(s[1], 140) || s[0] < 20 {
		t.Errorf("an inline one after text stays on the line: %v", s)
	}
	if !near(k[0], 0) || !near(k[1], 140+b[3]) {
		t.Errorf("a block after text: %v, want 0,%v", k, 140+b[3])
	}
}

func TestRelative(t *testing.T) {
	p, doc := lay(t, page+`<div id="d" style="position:relative;left:10px;top:5px;height:20px"><p id="kid" style="margin:0">kid</p></div>
<div id="n" style="height:20px"></div>
<p style="margin:0">a <span id="s" style="position:relative;left:-3px;bottom:2px">span</span></p>
<div id="rb" style="position:relative;right:20%;width:50%;height:1px"></div>`, 400)
	if d := rect(t, p, doc, "d"); !near(d[0], 10) || !near(d[1], 5) {
		t.Errorf("relative box at %v", d)
	}
	if k := rect(t, p, doc, "kid"); !near(k[0], 10) || !near(k[1], 5) {
		t.Errorf("what's in it moves with it: %v", k)
	}
	if n := rect(t, p, doc, "n"); !near(n[1], 20) {
		t.Errorf("what follows isn't moved: %v", n)
	}
	s := rect(t, p, doc, "s")
	p2, doc2 := lay(t, page+`<div style="height:40px"></div><p style="margin:0">a <span id="s">span</span></p>`, 400)
	s2 := rect(t, p2, doc2, "s")
	if !near(s[0], s2[0]-3) || !near(s[1], s2[1]-2) {
		t.Errorf("relative span at %v, unmoved %v", s, s2)
	}
	if rb := rect(t, p, doc, "rb"); !near(rb[0], -80) {
		t.Errorf("right: 20%% moves left by 80: %v", rb)
	}
}

// Relatively positioned atomic inlines move too, percentages of their
// containing block's height included: reCAPTCHA's image grid shows each
// tile's part of one picture so (an <img> 300% the size of a clipping
// box, top and left -100% per step).
func TestRelativeAtomic(t *testing.T) {
	p, doc := lay(t, page+`<style>.w{width:100px;height:100px;overflow:hidden;position:relative}.w img{position:relative;width:300%;height:300%}</style>
<div class=w id=w1><img id=img src="g.png" style="top:-100%;left:-200%"></div>
<div class=w id=w2><span id=ib style="display:inline-block;width:10px;height:10px;position:relative;top:50%;left:10%"></span></div>
<div style="width:100px"><img id=auto src="g.png" style="width:10px;position:relative;top:50%;left:5px"></div>`, 400, map[string][2]int{"g.png": {300, 300}})
	w1, img := rect(t, p, doc, "w1"), rect(t, p, doc, "img")
	if !near(img[0]-w1[0], -200) || !near(img[1]-w1[1], -100) || !near(img[2], 300) {
		t.Errorf("the image at %v in its box at %v: want -200,-100 from it, 300 wide", img, w1)
	}
	w2, ib := rect(t, p, doc, "w2"), rect(t, p, doc, "ib")
	if !near(ib[0]-w2[0], 10) || ib[1]-w2[1] < 50 {
		t.Errorf("the inline-block at %v in its box at %v: want 10 right, 50 down", ib, w2)
	}
	// An auto-height containing block: a percentage top is none.
	a := rect(t, p, doc, "auto")
	p2, doc2 := lay(t, page+`<div style="height:200px"></div><div style="width:100px"><img id=auto src="g.png" style="width:10px"></div>`, 400, map[string][2]int{"g.png": {300, 300}})
	if a2 := rect(t, p2, doc2, "auto"); !near(a[0], a2[0]+5) || !near(a[1], a2[1]) {
		t.Errorf("relative image at %v, unmoved %v", a, a2)
	}
}

func TestFixed(t *testing.T) {
	p, doc := lay(t, page+`<div style="height:2000px"></div><div id="f" style="position:fixed;top:0;left:0;width:50px;height:20px"><a id="a">fixed</a></div>`, 400)
	if f := rect(t, p, doc, "f"); f[1] != 0 {
		t.Errorf("fixed at %v", f)
	}
	// Scrolled, it's still at the top of the view.
	n, _ := p.Hit(5, 5, 1000)
	for n != nil && !n.IsElement() {
		n = n.Parent
	}
	if n != doc.ByID("a") {
		t.Errorf("hit %v in the fixed box when scrolled", n)
	}
	if p.Height != 2000 {
		t.Errorf("a fixed box doesn't add to the page's height: %v", p.Height)
	}
}

func hitID(p *Page, x, y, sy float32) string {
	n, _ := p.Hit(x, y, sy)
	for n != nil && (!n.IsElement() || n.ID() == "") {
		n = n.Parent
	}
	if n == nil {
		return ""
	}
	return n.ID()
}

func TestStackingOrder(t *testing.T) {
	p, _ := lay(t, page+`<div id="rel" style="position:relative;height:100px">
<div id="z3" style="position:absolute;left:0;top:0;width:50px;height:50px;z-index:3"></div>
<div id="z1" style="position:absolute;left:20px;top:20px;width:50px;height:50px;z-index:1"></div>
<div id="auto" style="position:absolute;left:40px;top:40px;width:50px;height:50px"></div>
<div id="neg" style="position:absolute;left:0;top:0;width:100px;height:130px;z-index:-1"></div>
</div>
<div id="after" style="height:50px"></div>
<div id="flt" style="float:left;width:50px;height:50px;margin-top:-30px"></div>`, 400)
	for _, c := range []struct {
		x, y float32
		want string
	}{
		{30, 30, "z3"},     // z 3 over z 1
		{60, 60, "z1"},     // z 1 over auto (0)
		{85, 85, "auto"},   // auto over the box it's in
		{95, 5, "rel"},     // a positioned box (z auto) over a negative z-index
		{95, 110, "after"}, // the blocks after it too
		{10, 130, "flt"},   // a float over the block it overlaps
	} {
		if got := hitID(p, c.x, c.y, 0); got != c.want {
			t.Errorf("at %v,%v: %q, want %q", c.x, c.y, got, c.want)
		}
	}
}

func TestZIndexEscapesAutoParent(t *testing.T) {
	// A positioned box with z-index auto doesn't make a stacking
	// context: a z-index in it competes with its siblings'.
	p, _ := lay(t, page+`<div style="position:relative;height:100px">
<div style="position:relative"><div id="menu" style="position:absolute;top:0;left:0;width:100px;height:100px;z-index:2"></div></div>
<div id="later" style="position:relative;z-index:1;height:50px"></div></div>`, 400)
	if got := hitID(p, 10, 10, 0); got != "menu" {
		t.Errorf("the menu is under a later sibling: %q", got)
	}
}

func TestScrollContainer(t *testing.T) {
	p, doc := lay(t, page+`<div id="s" style="height:50px;overflow:auto"><p id="a" style="margin:0;height:40px">a</p><p id="b" style="margin:0;height:40px">b</p></div><div id="h" style="height:20px;overflow:hidden"><p style="height:90px;margin:0">x</p></div>`, 400)
	s := blockOf(p, "s")
	if _, my := p.ScrollRange(s); !near(my, 30) {
		t.Fatalf("scroll range %v, want 30", my)
	}
	if _, my := p.ScrollRange(blockOf(p, "h")); my != 0 {
		t.Errorf("overflow: hidden scrolls only by script: range %v", my)
	}
	if got := hitID(p, 5, 45, 0); got != "b" {
		t.Errorf("before scrolling, at 45: %q", got)
	}
	_, inner := p.Hit(5, 10, 0)
	if !p.ScrollBy(inner, 0, 100) {
		t.Fatal("the wheel over it doesn't scroll it")
	}
	if o := p.Scroll[doc.ByID("s")]; o[1] != 30 {
		t.Errorf("scrolled to %v, want its end, 30", o)
	}
	if got := hitID(p, 5, 5, 0); got != "a" {
		t.Errorf("scrolled 30, at 5: %q (a's bottom 10px show)", got)
	}
	if got := hitID(p, 5, 15, 0); got != "b" {
		t.Errorf("scrolled 30, at 15: %q", got)
	}
	// Below the box, its content is clipped away.
	if got := hitID(p, 5, 55, 0); got == "b" {
		t.Error("hit content clipped out of the box")
	}
	if p.ScrollBy(inner, 0, 10) {
		t.Error("at its end, it still scrolls (the page should)")
	}
}

func TestSticky(t *testing.T) {
	p, _ := lay(t, page+`<div id="wrap" style="height:300px"><div id="st" style="position:sticky;top:0;height:20px"></div><div style="height:200px"></div></div><div style="height:1000px"></div>`, 400)
	if got := hitID(p, 5, 5, 100); got != "st" {
		t.Errorf("scrolled 100, the sticky box isn't at the top: %q", got)
	}
	if got := hitID(p, 5, 5, 310); got == "st" {
		t.Error("the sticky box leaves its containing block")
	}
	if got := hitID(p, 5, 5, 285); got != "st" {
		t.Errorf("scrolled 285, the sticky box is pushed up but showing: %q", got)
	}
}

// A sticky box in a fixed one (no scroller between) stays where it is
// as the page scrolls: the fixed box doesn't scroll.
func TestStickyInFixed(t *testing.T) {
	p, _ := lay(t, page+`<div style="position:fixed;top:0;left:0;width:60px;height:300px"><div style="height:400px"><div id="st" style="position:sticky;top:50px;height:20px;margin-top:50px"></div></div></div><div style="height:3000px"></div>`, 400)
	for _, sy := range []float32{0, 200, 1000} {
		if got := hitID(p, 5, 55, sy); got != "st" {
			t.Errorf("scrolled %v, the sticky box isn't at 50: %q", sy, got)
		}
	}
	if got := hitID(p, 5, 255, 200); got == "st" {
		t.Error("scrolled 200, the sticky box slid down with the page")
	}
}

func TestEllipsis(t *testing.T) {
	p, _ := lay(t, page+`<div id="e" style="width:100px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis">a long line of text that overflows</div>`, 400)
	b := blockOf(p, "e")
	var sb strings.Builder
	var end float32
	for _, f := range b.Lines[0].Frags {
		if !f.hidden {
			sb.WriteString(f.Text)
			end = max(end, f.X+f.W)
		}
	}
	got := sb.String()
	if x, _ := Reach(b); x < 50 {
		t.Errorf("what's cut off can't be scrolled to: %v past the box", x)
	}
	if !strings.HasSuffix(got, "…") || len(got) >= len("a long line of text that overflows") || end > 100.5 {
		t.Errorf("ellipsized %q, ending at %v", got, end)
	}
}

// A vertical -webkit-box with -webkit-line-clamp keeps its first lines
// (through the blocks in it), the last ending in "…"; display: flex with
// a clamp is unclamped, as in Chrome.
func TestLineClamp(t *testing.T) {
	text := "one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen"
	p, doc := lay(t, page+`<div id="c" style="width:100px;display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;overflow:hidden;line-height:20px">`+text+`</div>
<div id="n" style="width:100px;display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;overflow:hidden;line-height:20px"><p style="margin:0">one</p><p id="p2" style="margin:0">`+text+`</p></div>
<div id="f" style="width:100px;display:flex;flex-direction:column;-webkit-line-clamp:2;overflow:hidden;line-height:20px">`+text+`</div>
<div id="s" style="width:100px;display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;line-height:20px">one</div>`, 400)
	lastText := func(b *Box, i int) string {
		var sb strings.Builder
		for _, f := range b.Lines[i].Frags {
			sb.WriteString(f.Text)
		}
		return sb.String()
	}
	c := blockOf(p, "c")
	if r := rect(t, p, doc, "c"); r[3] != 40 {
		t.Errorf("clamped to 2 lines: %v high", r[3])
	}
	if got := lastText(c, 1); !strings.HasSuffix(got, "…") {
		t.Errorf("the second line: %q", got)
	}
	if r := rect(t, p, doc, "n"); r[3] != 40 {
		t.Errorf("clamped through its blocks: %v high", r[3])
	}
	if got := lastText(blockOf(p, "p2"), 0); !strings.HasSuffix(got, "…") {
		t.Errorf("the nested block's first line: %q", got)
	}
	if r := rect(t, p, doc, "f"); r[3] <= 40 {
		t.Errorf("display: flex clamped: %v high", r[3])
	}
	if r := rect(t, p, doc, "s"); r[3] != 20 || strings.Contains(lastText(blockOf(p, "s"), 0), "…") {
		t.Errorf("a short one: %v high, %q", r[3], lastText(blockOf(p, "s"), 0))
	}
}

// Text that doesn't wrap isn't broken by overflow-wrap or word-break
// (Google's source chips: nowrap under an inherited break-word).
func TestNowrapBreakWord(t *testing.T) {
	p, doc := lay(t, page+`<div style="overflow-wrap:break-word"><div id="a" style="width:60px;white-space:nowrap">Megaport Documentation</div>
<div id="b" style="width:60px;white-space:nowrap;word-break:break-all">Megaport Documentation</div>
<div id="c" style="width:60px;white-space:nowrap;overflow-wrap:anywhere">Megaport Documentation</div>
<div id="w" style="width:60px">Megaport Documentation</div></div>`, 400)
	for _, id := range []string{"a", "b", "c"} {
		if n := len(blockOf(p, id).Lines); n != 1 {
			t.Errorf("%s: %d lines", id, n)
		}
	}
	if n := len(blockOf(p, "w").Lines); n < 3 {
		t.Errorf("wrapping text, broken in its words: %d lines", n)
	}
	_ = doc
}

func TestVisibility(t *testing.T) {
	p, doc := lay(t, page+`<p style="margin:0">[<span id="h" style="visibility:hidden">hidden</span>]<span id="v">x</span></p>`, 400)
	h, v := rect(t, p, doc, "h"), rect(t, p, doc, "v")
	if h[2] < 20 || v[0] < h[0]+h[2] {
		t.Errorf("hidden text takes its room: %v, then %v", h, v)
	}
	if got := hitID(p, h[0]+5, h[1]+5, 0); got == "h" {
		t.Error("hidden text is hit")
	}
}
