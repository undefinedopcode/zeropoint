package layout

import (
	"strings"
	"testing"
)

// A float before an inline element that starts with a block is where the
// block's margin puts that, if there are other blocks beside it (Chrome's).
func TestFloatBeforeSplitInline(t *testing.T) {
	const f = `<i id=a style="float:left;width:60px;height:30px"></i>`
	for _, c := range []struct {
		html string
		y    float32
	}{
		{f + `<b><p style="margin:14px 0">x</p></b><div>y</div>`, 14},
		{f + `<b><p style="margin:14px 0">x</p></b>`, 0},
		{`<p style="margin:0 0 14px;height:20px"></p>` + f + `<b><p style="margin:40px 0">x</p></b>`, 60},
		{`<p style="margin:0 0 14px;height:20px"></p>` + f + `<b><p style="margin:-5px 0">x</p></b>`, 29},
		{`<p style="margin:0 0 14px;height:20px"></p><b>` + f + `<p style="margin:-5px 0">x</p></b>`, 29},
		{`<p style="margin:0 0 14px;height:20px"></p>` + f + `<p style="margin:40px 0">x</p>`, 34},
	} {
		p, doc := lay(t, `<body style="margin:0"><div style="display:flow-root">`+c.html+`</div>`, 300)
		if r, ok := p.View(p, 0, 0, 400).Rect(doc.ByID("a")); !ok || r[1] != c.y {
			t.Errorf("%s: at %v, want %v", c.html, r[1], c.y)
		}
	}
}

// Vertical text is as long as there's room for: what the insets of a
// positioned box leave, or for a flex container's items the height it's in.
func TestRoomForVerticalText(t *testing.T) {
	const text = `<i style="display:inline-block;width:20px;height:60px"></i> <i style="display:inline-block;width:20px;height:60px"></i> <i style="display:inline-block;width:20px;height:60px"></i>`
	for _, c := range []struct {
		html string
		h    float32
	}{
		{`<div id=a style="writing-mode:vertical-rl;position:absolute;top:50px;font-size:0">` + text + `</div>`, 150},
		{`<div id=a style="writing-mode:vertical-rl;position:absolute;top:10px;font-size:0">` + text + `</div>`, 180},
		{`<div id=a style="writing-mode:vertical-rl;position:absolute;top:150px;font-size:0">` + text + `</div>`, 60},
		{`<div style="writing-mode:vertical-rl;display:flex;height:150px;font-size:0"><div id=a>` + text + `</div></div>`, 150},
		{`<div id=a style="writing-mode:vertical-rl;display:inline-grid;font-size:0"><div>` + text + `</div></div>`, 180},
	} {
		p, doc := lay(t, `<body style="margin:0"><div style="position:relative;height:200px">`+c.html+`</div>`, 300)
		if r, ok := p.View(p, 0, 0, 400).Rect(doc.ByID("a")); !ok || r[3] != c.h {
			t.Errorf("%s: %v high, want %v", c.html, r[3], c.h)
		} else if strings.Contains(c.html, "inline-grid") && r[2] != 20 {
			t.Errorf("%s: %v wide, want one line's 20", c.html, r[2])
		}
	}
}

// A grid's as wide as its vertical items are in the height of the tracks
// they're in, not of the whole grid.
func TestVerticalItemsInTracks(t *testing.T) {
	const box = `<i style="display:inline-block;width:20px;height:40px"></i>`
	const item = `<div style="writing-mode:vertical-lr;font-size:0">` + box + ` ` + box + ` ` + box + ` ` + box + `</div>`
	for _, c := range []struct {
		html string
		w    float32
	}{
		{`<div id=a style="display:grid;width:min-content;height:160px">` + item + `</div>`, 20},
		{`<div id=a style="display:grid;width:min-content;height:160px;grid-template-rows:1fr 1fr">` + item + `</div>`, 40},
		{`<div id=a style="display:inline-grid;height:160px;grid-template-rows:repeat(4,1fr)">` + item + `</div>`, 80},
		{`<div id=a style="display:grid;width:min-content;height:160px"><div style="display:grid;grid-template:160px/subgrid"><div style="display:grid;grid-template:repeat(4,1fr)/subgrid">` + item + `</div></div></div>`, 80},
		{`<div id=a style="display:grid;width:min-content"><div style="display:grid;grid-template:repeat(4,1fr)/subgrid;height:160px">` + item + `</div></div>`, 80},
		{`<div id=a style="writing-mode:vertical-rl;display:grid;grid-template-columns:1fr 1fr;height:160px"><div style="font-size:0">` + box + ` ` + box + ` ` + box + ` ` + box + `</div><div></div></div>`, 40},
	} {
		p, doc := lay(t, `<body style="margin:0">`+c.html, 300)
		if r, ok := p.View(p, 0, 0, 400).Rect(doc.ByID("a")); !ok || r[2] != c.w {
			t.Errorf("%s: %v wide, want %v", c.html, r[2], c.w)
		}
	}
}

// A list item's marker isn't on a line of vertical text in it: it has one
// of its own, at the item's top.
func TestMarkerBesideVertical(t *testing.T) {
	for h, want := range map[string]float32{"60px": 60, "10px": 20} {
		p, doc := lay(t, `<body style="margin:0;font:14px/20px sans-serif"><div id=a style="display:list-item;margin-left:20px"><div id=b style="writing-mode:vertical-rl;height:`+h+`">a</div></div>`, 300)
		v := p.View(p, 0, 0, 400)
		a, _ := v.Rect(doc.ByID("a"))
		if b, ok := v.Rect(doc.ByID("b")); !ok || b[1] != 0 || a[3] != want {
			t.Errorf("%s: text at %v in %v high, want %v", h, b[1], a[3], want)
		}
	}
}
