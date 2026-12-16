package web

import (
	"fmt"
	"testing"
)

// A bitmaprenderer context shows an ImageBitmap handed to it (and
// detaches it); it's the canvas's only context.
func TestBitmapRenderer(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><canvas id=c width=4 height=4></canvas>
<script>
var src = document.createElement("canvas"); src.width = 4; src.height = 4;
var sx = src.getContext("2d"); sx.fillStyle = "rgb(0, 0, 255)"; sx.fillRect(0, 0, 4, 4);
var out = "?";
createImageBitmap(src).then(function (b) {
  var c = document.getElementById("c"), r = c.getContext("bitmaprenderer");
  var res = [r instanceof ImageBitmapRenderingContext, r.canvas === c, c.getContext("2d") === null, c.getContext("bitmaprenderer") === r];
  r.transferFromImageBitmap(b);
  res.push(b.width);
  var d = document.createElement("canvas"); d.width = 4; d.height = 4;
  var dx = d.getContext("2d"); dx.drawImage(c, 0, 0);
  res.push(Array.prototype.join.call(dx.getImageData(1, 1, 1, 1).data));
  try { r.transferFromImageBitmap(b); res.push("no throw"); } catch (e) { res.push(e.name); }
  out = res.join(" ");
});
</script>`), "https://e.com/")
	if got := eval(t, z, "out"); got != "true true true true 0 0,0,255,255 InvalidStateError" {
		t.Errorf("got %s", got)
	}
}

// A canvas exports WebP (lossy, at a quality), and the engine reads it
// back as it was (WebP's colours as studio range).
func TestCanvasWebP(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><script>
var c = document.createElement("canvas"); c.width = 16; c.height = 16;
var x = c.getContext("2d"); x.fillStyle = "rgb(200, 40, 30)"; x.fillRect(0, 0, 16, 16);
var url = c.toDataURL("image/webp", 0.95), out = "?";
var img = new Image();
img.onload = function () {
  var d = document.createElement("canvas"); d.width = 16; d.height = 16;
  var dx = d.getContext("2d"); dx.drawImage(img, 0, 0);
  out = Array.prototype.join.call(dx.getImageData(8, 8, 1, 1).data);
};
img.onerror = function () { out = "error"; };
img.src = url;
</script>`), "https://e.com/")
	if got := eval(t, z, "url.slice(0, 15)"); got != "data:image/webp" {
		t.Fatalf("toDataURL: %s", got)
	}
	got := eval(t, z, "out")
	var r, g, b, a int
	if _, err := fmt.Sscanf(got, "%d,%d,%d,%d", &r, &g, &b, &a); err != nil || abs(r-200) > 6 || abs(g-40) > 6 || abs(b-30) > 6 || a != 255 {
		t.Errorf("read back %s", got)
	}
}

func abs(v int) int { return max(v, -v) }
