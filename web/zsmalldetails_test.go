package web

import (
	"testing"
	"time"
)

// Small things checked against Chrome 159's answers.
func TestSmallDetails(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0"><div id=h style="font:10px/20px monospace;width:200px"></div>
<script>
function rects(t) { h.innerHTML = t; var y = h.getBoundingClientRect().y;
  return [...h.firstChild.getClientRects()].map(r => [Math.round(r.x / 6), Math.round((r.y - y) / 20), Math.round(r.width / 6)].join()).join(" "); }
function css(p, v) { h.style.cssText = ""; h.style.setProperty(p, v); var r = h.style.getPropertyValue(p) + "|" + getComputedStyle(h).getPropertyValue(p); h.style.cssText = "font:10px/20px monospace;width:200px"; return r; }
</script>`), "https://e.com/")
	for _, c := range [][2]string{
		// (x, line, width in characters: a <br> is a box of its own, an
		// inline box with nothing of its own to show is what's in it)
		{`rects("<span>a<br>b<br>c</span>")`, "0,0,1 1,0,0 0,1,1 1,1,0 0,2,1"},
		{`rects("<span>a<br></span>")`, "0,0,1 1,0,0"},
		{`rects("<span><br></span>")`, "0,0,0"},
		{`rects("<span>a<b>b<br>c</b>d</span>")`, "0,0,1 1,0,1 2,0,0 0,1,1 1,1,1"},
		{`rects("<span style='background:red'>a<b>b</b><br>c</span>")`, "0,0,2 0,1,1"},
		{`rects("<span>a<b style='font-size:20px'>B</b></span>").split(" ").length`, "1"},
		{`rects("<span style='border:1px solid'>a<br></span>b").split(" ").length`, "1"},

		{`css("position-visibility", "anchors-visible")`, "anchor-visible|anchor-visible"},
		{`css("position-visibility", "anchors-valid")`, "|anchor-visible"},
		{`css("container-type", "anchored size scroll-state")`, "size scroll-state anchored|size scroll-state anchored"},
		{`css("line-clamp", "3")`, "|"},

		{`var m = new WebAssembly.Memory({ initial: 1, maximum: 3 }), b0 = m.buffer, b = m.toResizableBuffer(), u = new Uint8Array(b); m.grow(1);
		  [b0.detached, b.resizable, b.maxByteLength, m.buffer === b, b.byteLength, u.length].join()`, "true,true,196608,true,131072,131072"},
		{`b.resize(196608); [m.grow(0), u.length, m.buffer === b].join()`, "3,196608,true"},
		{`try { b.resize(65536) } catch (e) { e.name }`, "RangeError"},
		{`try { b.transfer() } catch (e) { e.name }`, "TypeError"},
		{`var f = m.toFixedLengthBuffer(); [b.detached, f.resizable, f.byteLength].join()`, "true,false,196608"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s\n got  %s\n want %s", c[0], got, c[1])
		}
	}
}

// @container anchored() goes by the position fallback a box is shown with.
func TestAnchoredContainer(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>
#w { position: relative; height: 200px } #a { anchor-name: --a; position: absolute; left: 100px; top: 100px; width: 50px; height: 20px }
#t { position: absolute; position-anchor: --a; position-area: top; width: 40px; height: 50px; container-type: anchored; position-try-fallbacks: flip-block }
@container anchored(fallback: flip-block) { #c { color: red } #t::before { content: "v" } }
@container anchored(fallback: none) { #c { color: blue } }
</style><body style="margin:0"><div id=w><div id=a></div><div id=t><b id=c>.</b></div></div>`), "https://e.com/")
	const look = `[t.offsetTop, getComputedStyle(c).color, getComputedStyle(t, "::before").content == '"v"'].join()`
	for _, x := range [][2]string{{"100", "50,rgb(0, 0, 255),false"}, {"0", "20,rgb(255, 0, 0),true"}, {"100", "50,rgb(0, 0, 255),false"}} {
		if got := eval(t, z, `a.style.top = "`+x[0]+`px"; `+look); got != x[1] {
			t.Errorf("anchor at %s: %s, want %s", x[0], got, x[1])
		}
	}
}

// Long animation frames: observers are told of one, and the script it was.
func TestLongAnimationFrames(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><p id=p>x</p><script>
var got = [];
new PerformanceObserver(l => got.push(...l.getEntries())).observe({ type: "long-animation-frame" });
function busy(n) { for (var t = performance.now(); performance.now() - t < n;); }
setTimeout(function slow() { busy(70); p.textContent = "y"; }, 50);
</script>`), "https://e.com/")
	const find = `(s => s && [s.invoker, s.invokerType, s.sourceURL, s.sourceFunctionName, s.duration >= 70].join())(got.flatMap(e => e.scripts).find(s => s.sourceFunctionName))`
	want, is := "TimerHandler:setTimeout,user-callback,https://e.com/,slow,true", ""
	for i := 0; i < 50 && is != want; i++ {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		is = eval(t, z, find)
	}
	if is != want {
		t.Errorf("got %s, want %s", is, want)
	}
	if got := eval(t, z, `(e => [e.duration >= 70, e.blockingDuration >= 20, e.toJSON().scripts.length, e.name].join())(got.find(e => e.scripts.length))`); got != "true,true,1,long-animation-frame" {
		t.Error(got)
	}
}
