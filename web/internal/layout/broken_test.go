package layout

import "testing"

// A broken image is an icon and its alt text, which wrap in a block, and a
// framed box if it has its sizes but nothing to say. (Chrome's sizes.)
func TestBrokenImageBoxes(t *testing.T) {
	imgs := map[string][2]int{"bad.png": {-1, 0}}
	const src = `<body style="margin:0;font:16px/20px monospace"><div style="width:200px">` +
		`<img id="framed" src="bad.png" width="100" height="60">` +
		`<img id="bare" src="bad.png" width="100">` +
		`<img id="block" src="bad.png" style="display:block">` +
		`<img id="empty" src="bad.png" alt="" style="display:block">` +
		`<img id="long" src="bad.png" alt="This is a long alt text which takes up a few lines" style="display:block">` +
		`<img id="none" width="100" height="60"></div>`
	p, doc := lay(t, "<!DOCTYPE html>"+src, 800, imgs)
	for _, w := range []struct {
		id   string
		w, h float32
	}{{"framed", 100, 60}, {"bare", 16, 16}, {"block", 200, 16}, {"empty", 200, 0}, {"none", 100, 60}} {
		if r := rect(t, p, doc, w.id); !near(r[2], w.w) || !near(r[3], w.h) {
			t.Errorf("#%s is %v by %v, want %v by %v", w.id, r[2], r[3], w.w, w.h)
		}
	}
	if r := rect(t, p, doc, "long"); r[2] != 200 || r[3] < 60 {
		t.Errorf("long alt text wraps: %v", r)
	}
	// In quirks mode one size does for both.
	p, doc = lay(t, src, 800, imgs)
	if r := rect(t, p, doc, "bare"); r[2] != 100 || r[3] != 100 {
		t.Errorf("in quirks mode: %v", r)
	}
}

// A video with no picture yet has its attributes' shape, as wide as there's
// room for.
func TestVideoAttrShape(t *testing.T) {
	checkBoxes(t, `<!DOCTYPE html><style>video{width:auto;height:auto;display:block}</style><div style="width:400px">
<video id="a" width="100" height="50"></video><video id="b" width="100" height="50" style="max-width:100px"></video><video id="c"></video></div>`, 800,
		[]box{{"a", 0, 0, 400, 200}, {"b", 0, 200, 100, 50}, {"c", 0, 250, 300, 150}})
}

// align-content moves a vertical block's content along its lines' way.
func TestVerticalAlignContent(t *testing.T) {
	checkBoxes(t, `<!DOCTYPE html><style>.v{width:100px;height:50px}.v>div{width:30px;height:10px}</style>
<div class="v" style="writing-mode:vertical-lr;align-content:center"><div id="a"></div></div>
<div class="v" style="writing-mode:vertical-rl;align-content:end"><div id="b"></div></div>`, 800,
		[]box{{"a", 35, 0, 30, 10}, {"b", 0, 50, 30, 10}})
}
