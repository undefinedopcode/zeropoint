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
