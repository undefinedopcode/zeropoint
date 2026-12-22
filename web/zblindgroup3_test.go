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

// View transitions: the update callback, then updateCallbackDone, ready
// and finished; :active-view-transition and its types while it runs;
// one transition skipping another; a skipped one's callback still
// called; a throwing callback rejecting all three; CSSOM rules.
func TestBlindViewTransitions(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://v.test/": `<!doctype html>
<style id=s>html:active-view-transition-type(slide) #b { width: 33px } #b { width: 10px; height: 10px }
@view-transition { navigation: auto; } @position-try --p { top: anchor(bottom); }</style><div id=b></div>
<script>
var log = [], done = false;
addEventListener('load', function () { setTimeout(async function () {
  var b = document.getElementById('b');
  var vt = document.startViewTransition({update: function () { log.push('cb:' + document.documentElement.matches(':active-view-transition') + ':' + getComputedStyle(b).width); }, types: ['slide']});
  log.push('sync:' + (document.activeViewTransition === vt) + ':' + vt.transitionRoot.tagName + ':' + Array.from(vt.types));
  vt.updateCallbackDone.then(function () { log.push('done'); });
  vt.ready.then(function () { log.push('ready'); }, function (e) { log.push('ready:' + e.name); });
  await vt.finished;
  log.push('fin:' + document.documentElement.matches(':active-view-transition') + ':' + getComputedStyle(b).width + ':' + document.activeViewTransition);
  var v2 = document.startViewTransition(function () { log.push('cb2'); });
  var v3 = document.startViewTransition(function () { log.push('cb3'); });
  await v2.ready.catch(function (e) { log.push('v2ready:' + e.name); });
  await v3.finished; log.push('fin3');
  var v4 = document.startViewTransition(function () { throw new Error('boom'); });
  await v4.updateCallbackDone.catch(function (e) { log.push('v4done:' + e.message); });
  await v4.finished.catch(function (e) { log.push('v4fin:' + e.message); });
  var rs = document.getElementById('s').sheet.cssRules;
  log.push(rs[2].constructor.name + ':' + rs[2].navigation, rs[3].constructor.name + ':' + rs[3].name + ':' + rs[3].style.top);
  done = true;
}, 0); });
</script>`}}, "https://v.test/")
	waitJS(t, z, `done`)
	got := eval(t, z, `log.join(' | ')`)
	want := "sync:true:HTML:slide | cb:true:33px | done | ready | fin:false:10px:null | v2ready:AbortError | cb2 | cb3 | fin3 | " +
		"v4done:boom | v4fin:boom | CSSViewTransitionRule:auto | CSSPositionTryRule:--p:anchor(bottom)"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Newer CSS: properties kept as computed (field-sizing, the timelines,
// container, text-box), text-wrap: balance, overflow: clip beside auto,
// contrast-color(), if(), typed attr(), sibling-index(),
// background positions with no image; and the Typed OM over them.
func TestBlindNewerCSS(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://c.test/": `<!doctype html>
<style>
#a { field-sizing: content; container: foo / inline-size; scroll-timeline: --s x; view-timeline: --v block; text-box: trim-both cap alphabetic;
  text-wrap: balance; overflow: clip auto; width: calc-size(auto, size + 10px); color: contrast-color(red); background-position: right 10px top; }
#b { --x: 1; color: if(style(--x: 1): rgb(1, 2, 3); else: blue); width: attr(data-w type(<length>), 7px); height: calc(2px * sibling-index()); }
</style><div><p id=a>a</p><p id=b data-w="33px">b</p></div>
<script>
var done = false, out = [];
addEventListener('load', function () {
  var a = getComputedStyle(document.getElementById('a')), b = getComputedStyle(document.getElementById('b'));
  ['field-sizing', 'container', 'scroll-timeline', 'view-timeline', 'text-box', 'text-wrap', 'overflow', 'color', 'background-position']
    .forEach(function (p) { out.push(p + '=' + a.getPropertyValue(p)); });
  out.push(b.color, b.width, b.height);
  var e = document.getElementById('a');
  e.attributeStyleMap.set('opacity', 0.5);
  out.push(e.style.opacity, CSS.px(5).add(CSS.percent(10)).toString(), CSS.in(1).to('px').toString(),
    CSSStyleValue.parse('transform', 'translate(10px, 20px) scale(2)').toMatrix().e,
    document.getElementById('b').computedStyleMap().get('height').toString());
  done = true;
});
</script>`}}, "https://c.test/")
	waitJS(t, z, `done`)
	got := eval(t, z, `out.join(' | ')`)
	want := "field-sizing=content | container=foo / inline-size | scroll-timeline=--s x | view-timeline=--v | text-box=cap alphabetic | " +
		"text-wrap=balance | overflow=clip auto | color=rgb(0, 0, 0) | background-position=calc(100% - 10px) 0% | " +
		"rgb(1, 2, 3) | 33px | 4px | 0.5 | calc(5px + 10%) | 96px | 10 | 4px"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
