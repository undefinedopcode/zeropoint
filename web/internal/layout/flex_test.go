package layout

import "testing"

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
	checkBoxes(t, `<div id="a" style="width:320px;aspect-ratio:16/9"></div>
<div id="b" style="width:200px;aspect-ratio:2;padding:10px;box-sizing:border-box"></div>
<div style="width:100px;aspect-ratio:1"><div id="c" style="height:50%"></div></div>
<div style="display:grid;grid-template-rows:auto 1fr;width:300px;height:400px"><div id="d" style="aspect-ratio:3/1"></div><div id="d2"></div></div>
<div id="e" style="width:100px;aspect-ratio:10"><div style="height:30px"></div></div>
<div style="display:flex;width:400px"><input id="f" style="flex:1;height:20px;box-sizing:border-box"><input id="g" style="flex:1;box-sizing:border-box;border:0;padding:0;font:16px/20px monospace"></div>`, 800,
		[]box{{"a", 0, 0, 320, 180}, {"b", 0, 180, 200, 100}, {"c", 0, 280, 100, 50},
			{"d", 0, 380, 300, 100}, {"d2", 0, 480, 300, 300}, {"e", 0, 780, 100, 30},
			{"f", 0, 810, 204, 20}, {"g", 204, 810, 196, 20}}) // (basis 0: f's padding and border on top)
}
