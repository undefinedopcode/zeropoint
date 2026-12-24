package layout

import (
	"runtime"
	"testing"
)

// box is an expected border box, by id.
type box struct {
	id         string
	x, y, w, h float32
}

func checkBoxes(t *testing.T, src string, w float32, want []box) {
	t.Helper()
	p, doc := lay(t, page+src, w)
	for _, c := range want {
		r := rect(t, p, doc, c.id)
		if !near(r[0], c.x) || !near(r[1], c.y) || !near(r[2], c.w) || !near(r[3], c.h) {
			t.Errorf("#%s is %v, want %v", c.id, r, [4]float32{c.x, c.y, c.w, c.h})
		}
	}
}

func TestFlexGrowAndBasis(t *testing.T) {
	checkBoxes(t, `<div style="display:flex;width:400px">
<div id="a" style="flex:1 1 100px;height:10px"></div><div id="b" style="flex:2 1 0;height:10px"></div><div id="c" style="flex:0 0 25%;height:10px"></div></div>`, 800,
		[]box{{"a", 0, 0, 100 + 200.0/3, 10}, {"b", 100 + 200.0/3, 0, 400.0 / 3, 10}, {"c", 300, 0, 100, 10}})
}

func TestFlexShrink(t *testing.T) {
	// 600 of basis in 300: each shrinks by its share (shrink x basis).
	checkBoxes(t, `<div style="display:flex;width:300px">
<div id="a" style="flex:0 1 200px;height:5px"></div><div id="b" style="flex:0 2 400px;height:5px"></div></div>`, 800,
		[]box{{"a", 0, 0, 200 - 300*200.0/1000, 5}, {"b", 200 - 300*200.0/1000, 0, 400 - 300*800.0/1000, 5}})
}

func TestFlexAlignment(t *testing.T) {
	checkBoxes(t, `<div style="display:flex;justify-content:space-between;align-items:center;width:300px;height:100px">
<div id="a" style="width:50px;height:20px"></div><div id="b" style="width:50px;height:40px"></div><div id="c" style="width:50px;height:20px;align-self:flex-end"></div></div>
<div style="display:flex;width:300px;height:60px"><div id="s" style="width:50px"></div><div id="am" style="width:50px;height:10px;margin:auto"></div><div id="r" style="width:50px;height:10px;margin-left:auto"></div></div>`, 800,
		[]box{{"a", 0, 40, 50, 20}, {"b", 125, 30, 50, 40}, {"c", 250, 80, 50, 20},
			{"s", 0, 100, 50, 60}, // stretched
			{"am", 100, 125, 50, 10}, {"r", 250, 100, 50, 10}})
}

func TestFlexWrapAndGap(t *testing.T) {
	checkBoxes(t, `<div style="display:flex;flex-wrap:wrap;gap:10px 20px;width:300px">
<div id="a" style="width:120px;height:30px"></div><div id="b" style="width:120px;height:20px"></div><div id="c" style="width:120px;height:20px"></div></div>`, 800,
		[]box{{"a", 0, 0, 120, 30}, {"b", 140, 0, 120, 20}, {"c", 0, 40, 120, 20}})
}

func TestFlexDirectionAndOrder(t *testing.T) {
	checkBoxes(t, `<div style="display:flex;flex-direction:row-reverse;width:300px">
<div id="a" style="width:50px;height:10px"></div><div id="b" style="width:50px;height:10px"></div></div>
<div style="display:flex;flex-direction:column;width:300px"><div id="c" style="height:10px;order:2"></div><div id="d" style="height:20px;width:40px;align-self:center"></div></div>
<div style="display:flex;flex-direction:column-reverse;height:100px"><div id="e" style="height:10px"></div><div id="f" style="height:20px"></div></div>`, 800,
		[]box{{"a", 250, 0, 50, 10}, {"b", 200, 0, 50, 10},
			{"d", 130, 10, 40, 20}, {"c", 0, 30, 300, 10},
			{"e", 0, 130, 800, 10}, {"f", 0, 110, 800, 20}})
}

func TestFlexItemsAreBlocks(t *testing.T) {
	// Text runs become anonymous items; floats don't float; an absolute
	// child is placed where the container's alignment would put it.
	p, doc := lay(t, page+`<div id="f" style="display:flex;width:300px;height:100px;justify-content:center;align-items:center;position:relative">text<span id="s" style="float:right;width:30px;height:10px"></span>
<div id="abs" style="position:absolute;width:40px;height:20px"></div></div>`, 800)
	f := blockOf(p, "f")
	if len(f.Children) != 3 || !f.Children[0].Anonymous {
		t.Fatalf("children %d, first anonymous %v", len(f.Children), f.Children[0].Anonymous)
	}
	if s := rect(t, p, doc, "s"); !near(s[1], 45) || s[0] > 280 {
		t.Errorf("a floated flex item is an item: %v", s)
	}
	if a := rect(t, p, doc, "abs"); !near(a[0], 130) || !near(a[1], 40) {
		t.Errorf("absolute child at %v, want centred (130, 40)", a)
	}
}

func TestFlexPercentHeights(t *testing.T) {
	// A centred item's height isn't definite: a percentage in it is auto.
	checkBoxes(t, `<div style="display:flex;align-items:center;height:100px"><div id="c"><div id="p" style="height:100%;width:10px"><div style="height:30px"></div></div></div></div>
<div style="display:flex;height:100px"><div id="s"><div id="q" style="height:50%;width:10px"></div></div></div>`, 800,
		[]box{{"p", 0, 35, 10, 30}, {"q", 0, 100, 10, 50}})
}

func TestInlineFlexBaseline(t *testing.T) {
	// An inline-flex sits on its first item's baseline, even clipped.
	p, doc := lay(t, page+`<div><span id="x">x</span><span style="display:inline-flex;overflow:hidden;padding-top:10px"><span><span id="a">a</span></span></span></div>`, 800)
	if x, a := rect(t, p, doc, "x"), rect(t, p, doc, "a"); !near(x[1], a[1]) {
		t.Errorf("text in the inline-flex at %v, beside it at %v", a, x)
	}
}

// aspect-ratio sizes a box with an auto height from its width (of its
// box-sizing box), percentages in it resolve against that, a grid's
// auto row takes it, and content taller than the ratio stretches it
// (overflow visible). An input stretched in a flex row keeps its own
// height: a control has no ratio of its own.
func TestAspectRatio(t *testing.T) {
	f, g, gh := float32(165), float32(235), float32(22)
	if runtime.GOOS != "linux" {
		f, g, gh = 200, 200, 20 // (its fonts' fields are narrower than half)
	}
	checkBoxes(t, `<div id="a" style="width:320px;aspect-ratio:16/9"></div>
<div id="b" style="width:200px;aspect-ratio:2;padding:10px;box-sizing:border-box"></div>
<div style="width:100px;aspect-ratio:1"><div id="c" style="height:50%"></div></div>
<div style="display:grid;grid-template-rows:auto 1fr;width:300px;height:400px"><div id="d" style="aspect-ratio:3/1"></div><div id="d2"></div></div>
<div id="e" style="width:100px;aspect-ratio:10"><div style="height:30px"></div></div>
<div style="display:flex;width:400px"><input id="f" style="flex:1;height:20px;box-sizing:border-box"><input id="g" style="flex:1;box-sizing:border-box;border:0;padding:0;font:16px/20px monospace"></div>`, 800,
		[]box{{"a", 0, 0, 320, 180}, {"b", 0, 180, 200, 100}, {"c", 0, 280, 100, 50},
			{"d", 0, 380, 300, 100}, {"d2", 0, 480, 300, 300}, {"e", 0, 780, 100, 30},
			{"f", 0, 810, f, 20}, {"g", f, 810, g, gh}}) // (g's automatic minimum is its width by its font, 235 in Chrome)
}

// An absolutely positioned child of a flex or grid container beside its
// text is placed as if the container's only item, not after the text in
// the text run's anonymous item (cricket.com.au's toggles: a label's
// ::after highlight, centred by align-items and justify-content, was
// under the next option). Places are Chrome's.
func TestFlexAbsBesideText(t *testing.T) {
	for _, c := range []struct {
		box    string
		x, y   float32
		absBox string
	}{
		{"display:flex;align-items:center;justify-content:center", 0, 0, "width:100%;height:100%"},
		{"display:flex;align-items:flex-end;justify-content:flex-end", 150, 30, "width:50px;height:10px"},
		{"display:flex;flex-direction:column;align-items:center;justify-content:center", 75, 15, "width:50px;height:10px"},
		{"display:grid;place-items:center", 75, 15, "width:50px;height:10px"},
	} {
		p, doc := lay(t, `<!doctype html><body style="margin:0"><div style="position:relative;width:200px;height:40px;`+c.box+`">Text<div id="a" style="position:absolute;`+c.absBox+`"></div></div>`, 800)
		if r := rect(t, p, doc, "a"); r[0] != c.x || r[1] != c.y {
			t.Errorf("%s: at %v,%v, want %v,%v", c.box, r[0], r[1], c.x, c.y)
		}
	}
}

// A stretched flex item's height is definite for its children's
// percentages once its line is sized, though the container's height is
// auto; and a stretched grid item's too (cricket.com.au's series logos,
// height: 100% of a card's stretched side, were their own height).
// Heights are Chrome's.
func TestStretchedItemPercentHeights(t *testing.T) {
	tall := `<div style="height:130px;width:100px"></div>`
	for _, c := range []struct{ name, src string }{
		{"block in a flex item", `<div style="display:flex;width:400px"><div><div id="a" style="height:100%;width:50px"></div></div>` + tall + `</div>`},
		{"centred in a flex item", `<div style="display:flex;width:400px"><div style="display:flex;align-items:center"><div id="a" style="height:100%;width:50px"></div></div>` + tall + `</div>`},
		{"in a grid item", `<div style="display:grid;width:400px;grid-template-columns:100px 100px"><div><div id="a" style="height:100%">x</div></div>` + tall + `</div>`},
	} {
		p, doc := lay(t, `<!doctype html><body style="margin:0">`+c.src, 800)
		if r := rect(t, p, doc, "a"); r[3] != 130 {
			t.Errorf("%s: %v high, want 130", c.name, r[3])
		}
	}
	// (not stretched: the percentage is of nothing)
	p, doc := lay(t, `<!doctype html><body style="margin:0"><div style="display:flex;width:400px;align-items:flex-start"><div><div id="a" style="height:100%;width:50px"></div></div>`+tall+`</div>`, 800)
	if r := rect(t, p, doc, "a"); r[3] != 0 {
		t.Errorf("not stretched: %v high, want 0", r[3])
	}
}

// A text field sized by a percentage width, as a flex or grid item, adds
// nothing to its container's min-content width, so a flex item holding
// one gives way to share a row (cricket.com.au's filters); one of auto
// width holds its default width. Widths are Chrome's.
func TestFlexPercentFieldGivesWay(t *testing.T) {
	rest := `<div style="width:100%"></div><div style="width:100%"></div></div>`
	for _, inner := range []string{"display:flex", "display:grid", "display:inline-flex;width:100%"} {
		p, doc := lay(t, `<!doctype html><body style="margin:0"><div style="display:flex;width:300px"><div id="a" style="width:100%"><div style="`+inner+`"><input style="width:100%"></div></div>`+rest, 800)
		if r := rect(t, p, doc, "a"); r[2] != 100 {
			t.Errorf("%s: %v wide, want 100", inner, r[2])
		}
	}
	p, doc := lay(t, `<!doctype html><body style="margin:0"><div style="display:flex;width:100px"><input id="a"></div>`, 800)
	if r := rect(t, p, doc, "a"); r[2] <= 100 {
		t.Errorf("auto width: %v wide, want its default", r[2])
	}
}

// A flex-basis that's a keyword or a calc-size() is of the item's content
// (or, for auto, of its width or height), as Chrome sizes it.
func TestFlexBasisKeywords(t *testing.T) {
	for _, c := range []struct {
		dir, basis string
		want       float32
	}{
		{"row", "min-content", 40}, {"row", "max-content", 80}, {"row", "auto", 25},
		{"row", "calc-size(any, 57px)", 57}, {"row", "calc-size(max-content, 20%)", 40},
		{"row", "calc-size(auto, size * 2)", 50},
		{"column", "min-content", 30}, {"column", "calc-size(auto, size + 5px)", 55},
		{"column", "calc-size(max-content, size * 2)", 60}, {"column", "calc-size(stretch, size / 2)", 100},
	} {
		size := "width: 25px"
		if c.dir == "column" {
			size = "height: 50px"
		}
		p, doc := lay(t, `<!doctype html><body style="margin:0"><div style="display:flex;width:200px;height:200px;flex-direction:`+c.dir+
			`"><div id=t style="flex:0 0 auto;`+size+`;flex-basis:`+c.basis+`"><i style="float:left;width:40px;height:30px"></i><i style="float:left;width:40px;height:30px"></i></div></div>`, 800)
		r := rect(t, p, doc, "t")
		got := r[2]
		if c.dir == "column" {
			got = r[3]
		}
		if !near(got, c.want) {
			t.Errorf("%s, flex-basis: %s: %v, want %v", c.dir, c.basis, got, c.want)
		}
	}
}
