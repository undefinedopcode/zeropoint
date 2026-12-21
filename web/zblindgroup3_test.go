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

// Anchor positioning: anchor() and anchor-size() in insets and sizes
// (with calc() and fallbacks), position-area, a fallback position for
// one that overflows, a popover's source as its implicit anchor, and
// computed values.
func TestBlindAnchors(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://a.test/": `<!doctype html><body style="margin:0">
<style>
.box { position: relative; width: 400px; height: 200px; }
#anc { position: absolute; left: 100px; top: 50px; width: 40px; height: 20px; anchor-name: --a1; }
#t1 { position: absolute; position-anchor: --a1; left: anchor(right); top: anchor(bottom); width: 10px; height: 10px; }
#t2 { position: absolute; position-anchor: --a1; width: anchor-size(width); height: calc(anchor-size(height) / 4); left: anchor(left); bottom: anchor(top); }
#t3 { position: absolute; position-anchor: --a1; position-area: bottom right; width: 8px; height: 8px; }
#t4 { position: absolute; left: anchor(--nope right, 7px); top: anchor(--nope top); width: 5px; height: 5px; }
#t5 { position: absolute; position-anchor: --a1; position-area: right; width: 300px; height: 5px; position-try-fallbacks: flip-x; }
</style>
<div id=m style="position:absolute;left:0;top:0;width:800px"></div>`}}, "https://a.test/")
	got := eval(t, z, `var m = document.getElementById('m');
		var rel = function (x, p) { var a = x.getBoundingClientRect(), b = p.getBoundingClientRect(); return [a.left - b.left, a.top - b.top, a.width, a.height].map(Math.round).join(); };
		m.innerHTML = '<div class=box><div id=anc></div><div id=t1></div><div id=t2></div><div id=t3></div><div id=t4></div><div id=t5></div>' +
			'<button id=btn style="position:absolute;left:30px;top:130px;width:20px;height:20px;padding:0;border:0">x</button>' +
			'<div popover id=pop style="margin:0;padding:0;border:0;width:10px;height:10px;top:anchor(bottom);left:anchor(right);position-anchor:auto"></div></div>';
		var b = m.firstChild, r = [];
		['t1', 't2', 't3', 't4', 't5'].forEach(function (id) { r.push(rel(document.getElementById(id), b)); });
		var p = document.getElementById('pop'); p.showPopover({source: document.getElementById('btn')}); r.push(rel(p, b)); p.hidePopover();
		var cs = getComputedStyle(document.getElementById('t4'));
		r.push(cs.left, getComputedStyle(document.getElementById('t3')).positionArea);
		var e = document.createElement('div');
		e.style.positionArea = 'top left'; e.style.positionTryFallbacks = 'flip-inline --foo';
		r.push(e.style.positionArea + '/' + e.style.positionTryFallbacks);
		r.join(' | ')`)
	want := "140,70,10,10 | 100,45,40,5 | 140,70,8,8 | 7,0,5,5 | 100,58,300,5 | 50,150,10,10 | 7px | right bottom | left top/--foo flip-inline"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
