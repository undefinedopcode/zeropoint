package web

import "testing"

// ResizeObservers are told in the frame a size changed in: after its
// animation frame callbacks, and before it's painted, the changes they make
// laid out too, each time of those deeper in. What's left over is an error,
// and the next frame's.
func TestResizeObserverOrder(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><div id=a><div id=b><div id=c style="height:5px"></div></div></div><script>
var log = [], n = 0, done = false;
onerror = (m) => { log.push(m) };
var ro = new ResizeObserver(es => {
  log.push(es.map(e => e.target.id + e.contentRect.width).join("+"));
  if (n && n < 4) { n++; for (var x of [a, b, c]) x.style.width = 100 + n + "px" }
  else if (n == 4) { n++; done = true }
});
requestAnimationFrame(() => log.push("raf"));
for (var x of [a, b, c]) { x.style.width = "100px"; ro.observe(x) }
document.body.offsetWidth;
setTimeout(() => { log.push("go"); n = 1; a.style.width = b.style.width = c.style.width = "101px" }, 100);
</script>`), "https://e.com/")
	waitJS(t, z, `done`)
	const want = "raf|a100+b100+c100|go|a101+b101+c101|b102+c102|c103|ResizeObserver loop completed with undelivered notifications.|a104+b104+c104"
	if got := eval(t, z, `log.join("|")`); got != want {
		t.Errorf("%s\nwant %s", got, want)
	}
}

// Sizes by a ratio or a keyword, as Chrome has them.
func TestSizesByRatio(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0} .r{aspect-ratio:1/1} .r>p{width:200px;height:200px;margin:0} canvas{display:block} .f{display:flex;width:60px;font:20px/20px monospace} .f>*{flex:none;height:0}</style>
<div class=r id=a style="width:100px;overflow-x:hidden;overflow-y:clip"><p></p></div>
<div class=r id=b style="width:100px;overflow-x:clip;overflow-y:hidden"><p></p></div>
<div class=r id=c style="display:inline-block;height:100px;overflow-x:clip;overflow-y:hidden"><p></p></div>
<canvas id=d width=100 height=100 style="height:500px;max-width:50px;max-height:fit-content"></canvas>
<canvas id=e width=100 height=100 style="height:0;min-width:150px;min-height:min-content"></canvas>
<div style="width:min-content" id=f><canvas width=100 height=100 style="min-height:200px;max-width:min-content"></canvas></div>
<div class=f><div id=g style="min-height:fit-content">XXXXX XXXXX</div></div>
<div style="display:flex;width:60px;height:9px"><div id=i style="overflow-x:clip;overflow-y:auto"><p style="width:90px;margin:0"></div></div>
<div style="display:grid;width:90px"><canvas id=h width=50 height=50 style="height:0;min-height:max-content"></canvas></div>`), "https://e.com/")
	for _, c := range [][2]string{{"a", "100x200"}, {"b", "100x100"}, {"c", "200x100"}, {"d", "50x50"}, {"e", "150x150"}, {"f", "200x200"}, {"h", "50x50"}, {"i", "90x9"}} {
		if got := eval(t, z, `var s = document.getElementById("`+c[0]+`"); s.offsetWidth + "x" + s.offsetHeight`); got != c[1] {
			t.Errorf("%s: %s; want %s", c[0], got, c[1])
		}
	}
	if got := eval(t, z, `String(g.offsetHeight)`); got != "20" {
		t.Errorf("g: %s high; want a line's, 20", got)
	}
	if got := eval(t, z, `a.style.aspectRatio = "2 / 1"; var x = a.animate([{aspectRatio: "0.5 / 1", composite: "replace"}, {aspectRatio: "1 / 1", composite: "add"}], 100); x.pause(); x.currentTime = 50; getComputedStyle(a).aspectRatio`); got != "1 / 1" {
		t.Errorf("half way to a ratio added: %s; want 1 / 1", got)
	}
}
