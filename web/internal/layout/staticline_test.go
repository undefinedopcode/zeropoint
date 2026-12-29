package layout

import "testing"

// What's placed where it would have been, and aligned by itself, goes by a
// point on its line, or by its container's width; as Chrome has it.
func TestStaticAlignment(t *testing.T) {
	css := `<!DOCTYPE html><style>body{margin:0}.c{font:10px/25px Arial;position:relative;width:200px;height:60px;padding:0 10px}.a{position:absolute;width:50px;height:30px}</style>`
	for _, c := range []struct {
		dir, before, align string
		x, y               float32
	}{
		{"ltr", "xx<br>yyy", "start", 10, 50}, {"ltr", "xx<br>yyy", "center", -15, 47.5}, {"ltr", "xx<br>yyy", "end", -40, 45},
		{"ltr", "xx<br>yyy", "safe end", 0, 45}, {"rtl", "xx<br>yyy", "center", 185, 47.5}, {"rtl", "xx<br>yyy", "self-end", 160, 45},
		{"ltr", "", "center", 85, -15}, {"ltr", "", "safe end", 160, 0}, {"rtl", "", "left", 160, 0},
	} {
		checkBoxes(t, css+`<div class=c style="direction:`+c.dir+`">`+c.before+`<div class=a id=a style="align-self:`+c.align+`;justify-self:`+c.align+`"></div></div>`, 400, []box{{"a", c.x, c.y, 50, 30}})
	}
}

// Left and right are the page's in a grid that goes right to left, and
// self-start the item's own.
func TestGridSides(t *testing.T) {
	for _, c := range []struct {
		dir, own, v string
		x           float32
	}{{"rtl", "rtl", "left", 100}, {"rtl", "rtl", "right", 250}, {"rtl", "ltr", "self-start", 100}, {"ltr", "rtl", "self-start", 150}, {"ltr", "ltr", "left", 0}} {
		checkBoxes(t, `<!DOCTYPE html><style>body{margin:0}</style><div style="direction:`+c.dir+`;display:grid;width:300px;grid-template-columns:200px"><div id=a style="width:50px;height:5px;direction:`+c.own+`;justify-self:`+c.v+`"></div></div>`, 400, []box{{"a", c.x, 0, 50, 5}})
	}
}

// Text in a box with display: contents makes its line as tall as it says.
func TestContentsLineHeight(t *testing.T) {
	css := `<!DOCTYPE html><style>body{margin:0}div{font:20px/30px Arial}span,i::before{display:contents;line-height:80px}i::before{content:"x";border:50px solid}</style>`
	checkBoxes(t, css+`<div id=a>b <span>big</span> a</div>`, 400, []box{{"a", 0, 0, 400, 80}})
	checkBoxes(t, css+`<div id=a><i>x</i></div>`, 400, []box{{"a", 0, 0, 400, 80}})
}

// What's in a flow-root list-item stays in it.
func TestFlowRootListItem(t *testing.T) {
	checkBoxes(t, `<!DOCTYPE html><style>body{margin:0;line-height:20px}</style><div id=a style="display:flow-root list-item"><div style="margin:20px 0">x</div></div><div id=b style="display:list-item flow-root"><p style="float:left;margin:0;height:40px">x</div>`, 400, []box{{"a", 0, 0, 400, 60}, {"b", 0, 60, 400, 40}})
}
