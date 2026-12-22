package web

import "testing"

// getAnimations gives CSS animations and transitions as objects: their
// names, timing and keyframes, transitions first; paused, seeked and
// cancelled through them; following the page's styles till then; and
// their finished promises.
func TestCSSAnimationObjects(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://v.test/": `<!doctype html><style>
@keyframes k { from { opacity: 0; animation-timing-function: steps(2) } to { opacity: 1 } }
@keyframes short { to { margin-left: 10px } }
#a { animation: k 10s linear infinite alternate; width: 10px } #b { animation: short 50ms forwards } #a::before { content: "" }
</style><div id=a></div><div id=b></div><script>
var log = [], done = false;
addEventListener('load', async function () {
  getComputedStyle(a).width;
  a.style.transition = 'width 10s'; a.style.width = '110px';
  var l = document.getAnimations().filter(function (x) { return x.effect.target === a; });
  log.push(l.map(function (x) { return x.constructor.name + ':' + (x.animationName || x.transitionProperty); }).join());
  var tr = l[0], an = l[1], t = an.effect.getTiming(), ks = an.effect.getKeyframes();
  log.push(a.getAnimations()[1] === an, t.duration, t.iterations, t.direction, t.fill, ks.length, ks[0].easing, ks[1].easing, ks[1].opacity);
  log.push(tr.effect.getKeyframes()[1].width, an.playState);
  a.style.animationPlayState = 'paused'; log.push(an.playState);
  a.style.animationPlayState = 'running'; log.push(an.playState);
  an.pause(); an.currentTime = 6000; log.push(an.playState, getComputedStyle(a).opacity);
  tr.pause(); tr.currentTime = 10000 * 0.999999; log.push(Math.round(parseFloat(getComputedStyle(a).width)));
  tr.cancel(); log.push(getComputedStyle(a).width, a.getAnimations().length);
  an.finished.catch(function (e) { log.push('fin:' + e.name); });
  a.style.animationName = 'none'; log.push(an.playState);
  var s = b.getAnimations()[0] ; if (s) await s.finished;
  log.push(getComputedStyle(b).marginLeft);
  done = true;
});
</script>`}}, "https://v.test/")
	waitJS(t, z, `done`)
	got := eval(t, z, `log.join(' | ')`)
	want := "CSSTransition:width,CSSAnimation:k | true | 10000 | Infinity | alternate | none | 2 | steps(2) | linear | 1 | 110px | running | " +
		"paused | running | paused | 0.5 | 110 | 110px | 1 | idle | fin:AbortError | 10px"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// An animation's or transition's event has the object it's of: the one
// getAnimations gave, over or not.
func TestAnimationEventObject(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://v.test/": `<!doctype html><style>
@keyframes k { to { opacity: 0 } } #a { width: 10px } #a.on { animation: k 60ms; width: 50px; transition: width 60ms }
</style><div id=a></div><script>
var log = [], done = 0, an, tr;
['animationstart', 'animationend', 'transitionend'].forEach(function (k) {
  a.addEventListener(k, function (e) {
    log.push(k + ':' + e.animation.constructor.name + ':' + (e.animation === (k[0] === 't' ? tr : an)) + ':' + (e.animation === e.animation) + (k.slice(-3) === 'end' ? ':' + e.animation.playState : ''));
    done++;
  });
});
addEventListener('load', function () {
  getComputedStyle(a).width; a.className = 'on';
  var l = a.getAnimations(); tr = l[0]; an = l[1];
});
</script>`}}, "https://v.test/")
	waitJS(t, z, `done === 3`)
	got := eval(t, z, `log.sort().join(' | ') + ' | ' + new AnimationEvent('x', {animation: an}).animation.animationName + new TransitionEvent('x').animation`)
	want := "animationend:CSSAnimation:true:true:finished | animationstart:CSSAnimation:true:true | transitionend:CSSTransition:true:true:finished | knull"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// An on… attribute's handler is one function however often it's read (a
// page checks it, taking another for tampering), till the attribute
// changes.
func TestAttrHandlerSame(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://v.test/": `<!doctype html><div id=a onclick="window.n = 1"></div>`}}, "https://v.test/")
	got := eval(t, z, `(function () {
  var a = document.getElementById('a'), d = Object.getOwnPropertyDescriptor(HTMLElement.prototype, 'onclick'), out = [], f = a.onclick;
  out.push(a.onclick === f, d.get.call(a) === f);
  a.setAttribute('onclick', 'window.n = 2'); out.push(a.onclick === f); a.click(); out.push(window.n);
  a.removeAttribute('onclick'); out.push(a.onclick);
  a.setAttribute('onerror', '1'); Object.defineProperty(a, 'onerror', { get() { return HTMLElement.prototype.__lookupGetter__('onerror').call(this); }, configurable: true });
  f = a.onerror; a.onerror = function () {}; out.push(a.onerror === f);
  return out.join();
})()`)
	if want := "true,true,false,2,,true"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// revert-layer goes back to the layer below, not to the browser's own
// styles; for custom properties too.
func TestRevertLayer(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://v.test/": `<!doctype html><style>
@layer a, b;
@layer a { p { color: rgb(1, 1, 1); display: inline; --x: a } }
@layer b { p { color: rgb(2, 2, 2); --x: b } #two { color: revert-layer; --x: revert-layer } #three { color: revert; display: revert; --x: revert } }
#one { color: rgb(3, 3, 3) } #one { color: revert-layer; --x: revert-layer }
#four { color: rgb(4, 4, 4) }
@layer a { #five { color: revert-layer !important } }
</style><div style="--x: up; color: rgb(9, 9, 9)"><p id=one></p><p id=two></p><p id=three></p><p id=four style="color: revert-layer"></p><p id=five></p></div>`}}, "https://v.test/")
	got := eval(t, z, `['one', 'two', 'three', 'four', 'five'].map(function (i) {
  var s = getComputedStyle(document.getElementById(i)); return s.color.replace(/[^0-9,]/g, '') + s.getPropertyValue('--x') + (i === 'three' ? s.display : '');
}).join(' ')`)
	if want := "2,2,2b 1,1,1a 9,9,9upblock 4,4,4b 2,2,2b"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
