package web

import "testing"

const vtPageSrc = `<!doctype html><style>
body { margin: 0 } #a { width: 100px; height: 50px; position: absolute; left: 10px; top: 20px; view-transition-name: card; view-transition-class: big item }
#gone { width: 10px; height: 10px; view-transition-name: gone }
::view-transition-group(*) { animation-duration: 0.2s }
::view-transition-group(card.big) { color: rgb(1, 2, 3) }
::view-transition-old(*):only-child { color: rgb(4, 5, 6) }
</style><div id=a></div><div id=gone></div>`

// A transition's pseudo-elements: their computed styles with the page's
// rules over the UA's, each group placed at its element, animations by
// which images there are, events, script animations on them, and the end
// when nothing animates.
func TestViewTransitionPseudos(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://v.test/": vtPageSrc + `<script>
var log = [], done = false, evs = {};
addEventListener('animationstart', function (e) { evs[e.pseudoElement + ' ' + e.animationName] = e.target.tagName; });
function cs(p, prop) { return getComputedStyle(document.documentElement, '::view-transition' + p)[prop]; }
addEventListener('load', async function () {
  var vt = document.startViewTransition(function () { a.style.left = '110px'; a.style.width = '200px'; gone.remove(); });
  await vt.ready;
  log.push(cs('', 'position'), cs('-group(card)', 'animationName'), cs('-old(card)', 'animationName'), cs('-new(card)', 'animationName'));
  log.push(cs('-group(gone)', 'animationName'), cs('-old(gone)', 'animationName'));
  log.push(cs('-group(card)', 'color'), cs('-group(gone)', 'color'), cs('-old(gone)', 'color'), cs('-old(card)', 'color'));
  log.push(cs('-image-pair(card)', 'isolation'), cs('-new(card)', 'animationDuration'));
  var an = document.documentElement.animate({ opacity: [0.5, 0.5] }, { duration: 100, pseudoElement: '::view-transition-image-pair(card)' });
  log.push(an.effect.pseudoElement, cs('-image-pair(card)', 'opacity'));
  log.push(document.elementFromPoint(120, 30).tagName);
  await vt.finished;
  log.push(evs['::view-transition-group(card) -ua-view-transition-group-anim-card'], evs['::view-transition-old(gone) -ua-view-transition-fade-out']);
  log.push(document.elementFromPoint(120, 30).id);
  done = true;
});
</script>`}}, "https://v.test/")
	waitJS(t, z, `done`)
	got := eval(t, z, `log.join(' | ')`)
	want := "absolute | -ua-view-transition-group-anim-card | -ua-view-transition-fade-out, -ua-mix-blend-mode-plus-lighter | " +
		"-ua-view-transition-fade-in, -ua-mix-blend-mode-plus-lighter | none | -ua-view-transition-fade-out | " +
		"rgb(1, 2, 3) | rgb(0, 0, 0) | rgb(4, 5, 6) | rgb(1, 2, 3) | isolate | 0.2s | " +
		"::view-transition-image-pair(card) | 0.5 | HTML | HTML | HTML | a"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// With no animations, a group is where the new element is, turned as it
// is; and a duplicate name skips the transition.
func TestViewTransitionPlace(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://v.test/": vtPageSrc + `
<style>::view-transition-group(*), ::view-transition-old(*), ::view-transition-new(*) { animation: none !important } ::view-transition { animation: hold 60s } @keyframes hold { from { top: 0 } }</style><script>
var log = [], done = false;
addEventListener('load', async function () {
  var vt = document.startViewTransition(function () { a.style.left = '110.5px'; a.style.width = '200px'; });
  await vt.ready;
  var s = getComputedStyle(document.documentElement, '::view-transition-group(card)');
  log.push(s.width, s.height, s.transform);
  a.style.transform = 'rotate(90deg)';
  await new Promise(requestAnimationFrame); await new Promise(requestAnimationFrame); await new Promise(requestAnimationFrame);
  vt.skipTransition();
  gone.style.viewTransitionName = 'card';
  vt = document.startViewTransition(function () {});
  await vt.ready.catch(function (e) { log.push(e.name); });
  done = true;
});
</script>`}}, "https://v.test/")
	waitJS(t, z, `done`)
	if got, want := eval(t, z, `log.join(' | ')`), "200px | 50px | matrix(1, 0, 0, 1, 110.5, 20) | InvalidStateError"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// getComputedStyle takes a pseudo-element.
func TestComputedPseudo(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://v.test/": `<!doctype html><style>
#a { color: red; width: 80px } #a::before { content: "x"; color: blue; display: block; width: 50% } #a::first-line { color: green }</style><div id=a>text</div>`}}, "https://v.test/")
	for _, c := range [][2]string{
		{`'::before'`, "rgb(0, 0, 255) 40px"}, {`':before'`, "rgb(0, 0, 255) 40px"}, {`'::after'`, "rgb(255, 0, 0) auto"},
		{`null`, "rgb(255, 0, 0) 80px"}, {`'before'`, "rgb(255, 0, 0) 80px"}, {`'::nonsense'`, " "}, {`'::view-transition-group(*)'`, " "},
	} {
		if got := eval(t, z, `var s = getComputedStyle(document.getElementById('a'), `+c[0]+`); s.color + ' ' + s.width`); got != c[1] {
			t.Errorf("%s: %q, want %q", c[0], got, c[1])
		}
	}
}
