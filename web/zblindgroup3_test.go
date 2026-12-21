package web

import "testing"

// Vertical writing modes: an orthogonal flow's size, where its blocks go
// (right to left, or left to right for vertical-lr), logical margins,
// offset sizes, and switching writing modes while a script runs.
func TestBlindWritingModes(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://w.test/": `<!doctype html><body style="margin:0">
<div id=m style="position:absolute;left:0;top:0;width:800px"></div>`}}, "https://w.test/")
	got := eval(t, z, `var m = document.getElementById('m');
		var rel = function (x, p) { var a = x.getBoundingClientRect(), b = p.getBoundingClientRect(); return [a.left - b.left, a.top - b.top, a.width, a.height].map(Math.round).join(); };
		m.innerHTML = '<div style="writing-mode:vertical-rl;inline-size:100px;block-size:50px"></div>' +
			'<div style="writing-mode:vertical-rl;width:100px;height:60px"><i style="display:block;inline-size:20px;block-size:10px;margin-block-start:3px"></i><i style="display:block;inline-size:20px;block-size:15px"></i></div>';
		var a = m.children[0], c = m.children[1], i = c.firstChild, r = [a.offsetWidth + 'x' + a.offsetHeight];
		r.push(rel(i, c) + ' ' + rel(c.lastChild, c), i.offsetWidth + 'x' + i.offsetHeight, getComputedStyle(i).marginRight);
		c.style.writingMode = 'vertical-lr'; r.push(rel(i, c) + ' ' + rel(c.lastChild, c));
		c.style.writingMode = 'horizontal-tb'; r.push(rel(i, c));
		r.join(' | ')`)
	want := "50x100 | 87,0,10,20 72,0,15,20 | 10x20 | 3px | 3,0,10,20 13,0,15,20 | 0,0,20,10"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
