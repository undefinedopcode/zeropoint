package web

import "testing"

// An OffscreenCanvas's context reads its settings once, and a frame is
// copied in display-p3 as a canvas of that gives it.
func TestOffscreenSettings(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><script>var log = [];</script>`), "https://e.com/")
	for src, want := range map[string]string{
		`(() => { let n = 0, c = new OffscreenCanvas(4, 4), x = c.getContext("2d", {get alpha() { n++; return false }, willReadFrequently: true}), a = x.getContextAttributes(); return [n, a.alpha, a.willReadFrequently, a.colorSpace].join() })()`: "1,false,true,srgb",
		`(() => { let c = new OffscreenCanvas(4, 4), inner, outer = c.getContext("2d", {get alpha() { inner = c.getContext("2d"); return false }}); return [inner === outer, outer.getContextAttributes().alpha].join() })()`:                         "true,true",
		`(() => { let c = new OffscreenCanvas(4, 4), inner, outer = c.getContext("2d", {get alpha() { inner = c.getContext("bitmaprenderer"); return false }}); return [outer === null, inner instanceof ImageBitmapRenderingContext].join() })()`:    "true,true",
		`(() => { let c = new OffscreenCanvas(4, 4); try { c.getContext("2d", {get alpha() { structuredClone(c, {transfer: [c]}) }}); return "made" } catch (e) { return e.name } })()`:                                                               "InvalidStateError",
		`(() => { let f = new VideoFrame(new Uint8Array([255, 0, 0, 255]), {format: "RGBA", codedWidth: 1, codedHeight: 1, timestamp: 0}), d = new Uint8Array(4); f.copyTo(d, {format: "BGRA", colorSpace: "display-p3"}); return d.join() })()`:      "35,51,234,255",
		`(() => { let f = new VideoFrame(new Uint8Array([255, 0, 0, 255]), {format: "RGBA", codedWidth: 1, codedHeight: 1, timestamp: 0}), d = new Uint8Array(4); f.copyTo(d, {colorSpace: "display-p3"}); return d.join() })()`:                      "234,51,35,255",
	} {
		if g := eval(t, z, src); g != want {
			t.Errorf("%s\ngot %s, want %s", src, g, want)
		}
	}
}

// Small things of 2D contexts as Chrome 159 has them (recorded).
func TestCanvasDetails(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><script>
		var c = document.createElement("canvas"), x = c.getContext("2d"); c.width = 100; c.height = 50;
		function px(f) { x.reset(); f(); return [...x.getImageData(50, 25, 1, 1).data].join() }
		function err(f) { try { f(); return "ok" } catch (e) { return "" + e } }
	</script>`), "https://e.com/")
	for _, c := range [][2]string{
		{`px(() => { x.lineWidth = 250; x.lineCap = "round"; x.strokeRect(100, 25, 100, 0) })`, "0,0,0,0"},
		{`px(() => { x.lineWidth = 250; x.lineJoin = "round"; x.strokeRect(100, 25, 100, 0) })`, "0,0,0,255"},
		{`px(() => { x.arc(50, 25, 10, 0, 2 * Math.PI, true); x.fill() })`, "0,0,0,255"},
		{`px(() => { x.arc(50, 25, 10, 2 * Math.PI, 0, false); x.fill() })`, "0,0,0,255"},
		{`px(() => { x.arc(50, 25, 10, 1, 1, true); x.fill() })`, "0,0,0,0"},
		{`px(() => { x.fillRect(0, 0, 99, 49); x.globalCompositeOperation = "clear"; x.globalAlpha = .5; x.fillRect(45, 20, 10, 10) })`, "0,0,0,0"},
		{`px(() => { x.fillRect(0, 0, 99, 49); x.globalCompositeOperation = "clear"; x.fillRect(5, 5, 10, 10) })`, "0,0,0,255"},
		{`x.reset(), x.rect(0, 0, 20, 20), [[0, 0], [20, 10], [20, 20], [20.01, 10]].map(p => x.isPointInPath(...p)).join()`, "true,true,true,false"},
		{`err(() => x.roundRect(0, 0, 9, 9, [-Infinity, -1]))`, "ok"},
		{`err(() => x.roundRect(0, 0, 9, 9, -1))`, "RangeError: Failed to execute 'roundRect' on 'CanvasRenderingContext2D': Radius value -1 is negative."},
		{`err(() => x.getImageData(Infinity, 1, 1, 1))`, "TypeError: Failed to execute 'getImageData' on 'CanvasRenderingContext2D': Value is infinite and not of type 'long'."},
		{`err(() => x.putImageData(new ImageData(1, 1), NaN, 0))`, "TypeError: Failed to execute 'putImageData' on 'CanvasRenderingContext2D': Value is not of type 'long'."},
		{`err(() => x.createImageData(4e9, 1))`, "TypeError: Failed to execute 'createImageData' on 'CanvasRenderingContext2D': Value is outside the 'long' value range."},
		{`err(() => x.createPattern(c, "repeat").setTransform({a: 1, m11: 2}))`, "TypeError: Failed to execute 'setTransform' on 'CanvasPattern': Property mismatch on matrix initialization."},
		{`(() => { let o = new OffscreenCanvas(9, 9), y = o.getContext("2d"); y.lineWidth = 7; y.translate(1, 1); y.fillRect(0, 0, 9, 9);
			let b = o.transferToImageBitmap(), kept = [y.lineWidth, y.getTransform().e, y.getImageData(2, 2, 1, 1).data[3]];
			y.fillRect(0, 0, 9, 9); y.clearRect(0, 0, 9, 9); x.reset(); x.drawImage(b, 0, 0); kept.push(x.getImageData(2, 2, 1, 1).data[3]); return kept.join() })()`, "7,1,0,255"},
	} {
		if g := eval(t, z, c[0]); g != c[1] {
			t.Errorf("%s\ngot %s, want %s", c[0], g, c[1])
		}
	}
}
