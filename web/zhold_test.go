package web

import "testing"

// What blocking scripts hold is as it'd be without them once it's back:
// sheets scripts then edit, and containers.
func TestHeldBack(t *testing.T) {
	for _, c := range []struct{ name, page, js, want string }{
		{"edited sheet", `<!doctype html><script src="/a.js"></script><body><div id=a></div><div id=b></div>
<style id=s>#b { width: 15px }</style>
<script>
var a = document.getElementById('a'); a.style.width = '10px'; a.style.width = ''; getComputedStyle(a).width;
var r = document.getElementById('s').sheet.cssRules[0].style; r.width = '25px';
out = getComputedStyle(document.getElementById('b')).width;
</script>`, `out`, "25px"},
		{"container", `<!doctype html><script src="/a.js"></script><body>
<div id=h><template shadowrootmode=open><style>div { width: 300px; container-type: inline-size }</style><div><slot></slot></div></template>
<div><div id=t></div></div>
<style>#t { color: red } @container (width = 300px) { #t { color: green } }</style></div>
<script>out = getComputedStyle(document.getElementById('t')).color</script>`, `out + ' ' + getComputedStyle(document.getElementById('t')).color`, "rgb(0, 128, 0) rgb(0, 128, 0)"},
		{"container units", `<!doctype html><script src="/a.js"></script><style>#c { container-type: size; width: 200px; height: 200px }</style><body>
<div id=c><div id=t></div></div>
<script>
var t = document.getElementById('t'), a = t.animate({top: ['20cqw', '40cqw']}, 10000); a.currentTime = 5000; a.pause();
out = getComputedStyle(t).top;
</script>`, `out`, "60px"},
	} {
		z := scripted(t, &site{pages: map[string]string{"https://v.test/": c.page, "https://v.test/a.js": "var out;"}}, "https://v.test/")
		if got := eval(t, z, c.js); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}
