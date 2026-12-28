package layout

import "testing"

// justify-self and a container's justify-items place blocks, as Chrome
// does (measured), and flex items' sizes by keyword and by nothing said.
func TestJustifiedBlocks(t *testing.T) {
	const in = `<b style="display:block;width:40px;height:10px"></b>`
	for _, c := range []struct {
		name, css, own string
		x, w           float32
	}{
		{"nothing said", "", "", 0, 200},
		{"end", "", "justify-self:end", 160, 40},
		{"last baseline is start", "", "justify-self:last baseline", 0, 40},
		{"its parent's", "justify-items:center", "", 80, 40},
		{"over its parent's", "justify-items:center", "justify-self:stretch", 0, 200},
		{"too wide", "width:30px", "justify-self:center", -5, 40},
		{"too wide, safely", "width:30px", "justify-self:safe center", 0, 40},
		{"auto margins first", "", "justify-self:start;margin-left:auto", 160, 40},
		{"right to left", "direction:rtl", "justify-self:start", 160, 40},
		{"over -webkit-right", "text-align:-webkit-right", "justify-self:left;width:50px", 0, 50},
		{"beside a float", "", "justify-self:end;display:flow-root", 160, 40},
		{"a flex item's own normal", "display:flex;align-items:center;height:60px", "align-self:normal;flex:calc(1 + 1) 1 0px", 0, 200},
	} {
		p, doc := lay(t, page+`<div id=c style="width:200px;`+c.css+`"><div id=a style="`+c.own+`">`+in+`</div></div>`, 600)
		a, _ := p.RectOf(doc.ByID("c"))
		b, _ := p.RectOf(doc.ByID("a"))
		if !near(b[0]-a[0], c.x) || !near(b[2], c.w) {
			t.Errorf("%s: at %g, %g wide; want %g, %g", c.name, b[0]-a[0], b[2], c.x, c.w)
		}
		if c.name == "a flex item's own normal" && !near(b[3], 60) {
			t.Errorf("%s: %g tall; want 60", c.name, b[3])
		}
	}
}

func TestColumnHeights(t *testing.T) {
	const in = `<b style="display:block;width:40px;height:50px"></b>`
	for _, c := range []struct {
		name, css, own string
		h, item        float32
	}{
		{"as tall as its items before they flex", "", "flex:1 0 0px;height:500px", 50, 50},
		{"min-content most", "height:200px", "flex-basis:200px;max-height:min-content", 200, 50},
		{"min-content least", "height:20px", "overflow:hidden;min-height:min-content", 20, 50},
		{"a gap of a height that isn't known", "", "display:flex;flex-direction:column;row-gap:50%", 50, 50},
	} {
		p, doc := lay(t, page+`<div id=c style="display:flex;flex-direction:column;width:200px;`+c.css+`"><div id=a style="`+c.own+`">`+in+`</div></div>`, 600)
		a, _ := p.RectOf(doc.ByID("c"))
		b, _ := p.RectOf(doc.ByID("a"))
		if !near(a[3], c.h) || !near(b[3], c.item) {
			t.Errorf("%s: %g tall, its item %g; want %g, %g", c.name, a[3], b[3], c.h, c.item)
		}
	}
}

// A picture with a percentage width or max-width gives way in flex
// containers in flex containers: it doesn't hold them open at its size.
func TestPicturesGiveWay(t *testing.T) {
	const img = `<canvas id=a width=500 height=500 style="max-width:100%"></canvas>`
	for _, c := range []struct{ name, html string }{
		{"in a row in a row", `<div style="display:flex;flex:1 1 auto">` + img + `</div>`},
		{"in a column in a row", `<div style="display:flex;flex-direction:column;flex:1 1 auto">` + img + `</div>`},
		{"in lines in a row", `<div style="display:flex;flex-wrap:wrap;flex:1 1 auto">` + img + `</div>`},
	} {
		p, doc := lay(t, page+`<div style="display:flex;width:100px">`+c.html+`</div>`, 600)
		if r, _ := p.RectOf(doc.ByID("a")); !near(r[2], 100) || !near(r[3], 100) {
			t.Errorf("%s: %g by %g; want 100 by 100", c.name, r[2], r[3])
		}
	}
	// Its limits along the line hold it once it's flexed, not before.
	p, doc := lay(t, page+`<div style="display:flex;width:100px"><canvas id=a width=1 height=1 style="min-width:60px;flex:1 0 auto"></canvas><i style="flex:1 0 1px"></i></div>`, 600)
	if r, _ := p.RectOf(doc.ByID("a")); !near(r[2], 60) {
		t.Errorf("a growing picture is %g wide; want 60", r[2])
	}
}

// A safe alignment keeps a grid's item from sticking out before its area,
// and white space alone is no item, even where it's kept.
func TestSafeGridItems(t *testing.T) {
	for _, c := range []struct {
		css  string
		x, y float32
	}{{"align-self:end;justify-self:end", -30, -20}, {"align-self:safe end;justify-self:safe center", 0, 0}, {"align-self:safe center", 0, 0}} {
		p, doc := lay(t, page+`<div id=c style="display:grid;grid:100%/100%;width:60px;height:30px"><div id=a style="width:90px;height:50px;`+c.css+`"></div></div>`, 600)
		a, _ := p.RectOf(doc.ByID("c"))
		b, _ := p.RectOf(doc.ByID("a"))
		if !near(b[0]-a[0], c.x) || !near(b[1]-a[1], c.y) {
			t.Errorf("%s: at %g, %g; want %g, %g", c.css, b[0]-a[0], b[1]-a[1], c.x, c.y)
		}
	}
	p, doc := lay(t, page+"<div id=c style='display:flex;white-space:pre'><div></div> \n <div></div></div>", 600)
	if n := len(p.BoxOf(doc.ByID("c")).Children); n != 2 {
		t.Errorf("%d items; want 2", n)
	}
}
