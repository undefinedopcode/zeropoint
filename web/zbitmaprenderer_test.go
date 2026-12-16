package web

import "testing"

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
