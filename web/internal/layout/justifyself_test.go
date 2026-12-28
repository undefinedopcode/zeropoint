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
