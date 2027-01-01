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
