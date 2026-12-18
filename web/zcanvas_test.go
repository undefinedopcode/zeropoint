package web

import (
	"testing"
	"time"
)

// The 2D context, from script: drawing, reading back, text, paths,
// gradients, the errors the spec gives.
func TestCanvas2D(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><canvas id=c width=40 height=20></canvas><script>
function fresh() { var c = document.createElement("canvas"); c.width = 40; c.height = 20; return c; }
</script>`), "https://e.com/")
	for js, want := range map[string]string{
		`var c = fresh(), x = c.getContext("2d"); [x instanceof CanvasRenderingContext2D, x === c.getContext("2d"), x.canvas === c, c.getContext("webgl"), String(x), Object.keys(x).length].join()`:                                                                                                                  "true,true,true,,[object CanvasRenderingContext2D],0",
		`var x = fresh().getContext("2d"); x.fillStyle = "red"; x.fillRect(0, 0, 10, 10); Array.from(x.getImageData(5, 5, 1, 1).data).join()`:                                                                                                                                                                         "255,0,0,255",
		`var x = fresh().getContext("2d"); x.clearRect(0, 0, 40, 20); x.fillStyle = "rgba(0, 0, 255, 0.5)"; x.fillRect(20, 0, 10, 10); [x.fillStyle, Array.from(x.getImageData(25, 5, 1, 1).data).join(" ")].join()`:                                                                                                  "rgba(0, 0, 255, 0.5),0 0 255 128",
		`var x = fresh().getContext("2d"); x.fillStyle = "#123"; x.fillStyle = "nonsense"; [x.fillStyle, x.lineWidth, (x.lineWidth = -1, x.lineWidth), (x.lineCap = "round", x.lineCap), (x.lineCap = "bad", x.lineCap), x.font, (x.font = "bold 12px Arial", x.font), (x.font = "nope", x.font)].join("|")`:          "#112233|1|1|round|round|10px sans-serif|bold 12px Arial|bold 12px Arial",
		`var x = fresh().getContext("2d"); x.fillStyle = "#123"; x.save(); x.fillStyle = "red"; x.translate(5, 5); x.restore(); [x.fillStyle, x.getTransform().e].join()`:                                                                                                                                             "#112233,0",
		`var x = fresh().getContext("2d"); x.setLineDash([1, 2, 3]); x.getLineDash().join()`:                                                                                                                                                                                                                          "1,2,3,1,2,3",
		`var x = fresh().getContext("2d"); x.clearRect(0, 0, 40, 20); var p = new Path2D("M0 0 H10 V10 H0 Z"); x.fillStyle = "lime"; x.fill(p); [p instanceof Path2D, x.getImageData(5, 5, 1, 1).data[1], x.isPointInPath(p, 5, 5), x.isPointInPath(p, 15, 5)].join()`:                                                "true,255,true,false",
		`var x = fresh().getContext("2d"); x.clearRect(0, 0, 40, 20); x.beginPath(); x.arc(20, 10, 8, 0, Math.PI * 2); x.fill(); [x.getImageData(20, 10, 1, 1).data[3], x.getImageData(20, 1, 1, 1).data[3]].join()`:                                                                                                  "255,0",
		`var x = fresh().getContext("2d"); var g = x.createLinearGradient(0, 0, 40, 0); g.addColorStop(0, "black"); g.addColorStop(1, "white"); x.fillStyle = g; x.fillRect(0, 0, 40, 20); [x.fillStyle === g, String(g), x.getImageData(0, 0, 1, 1).data[0] < 10, x.getImageData(39, 0, 1, 1).data[0] > 245].join()`: "true,[object CanvasGradient],true,true",
		`var x = fresh().getContext("2d"); var out = []; try { x.arc(0, 0, -1, 0, 1) } catch (e) { out.push(e.name) } try { x.getImageData(0, 0, 0, 1) } catch (e) { out.push(e.name) } try { x.createLinearGradient(0, 0, 1, 1).addColorStop(2, "red") } catch (e) { out.push(e.name) } try { x.createLinearGradient(0, 0, 1, 1).addColorStop(0, "nope") } catch (e) { out.push(e.name) } try { x.drawImage({}, 0, 0) } catch (e) { out.push(e.name) } try { x.fillRect(0) } catch (e) { out.push(e.name) } out.join()`: "IndexSizeError,IndexSizeError,IndexSizeError,SyntaxError,TypeError,TypeError",
		`var x = fresh().getContext("2d"); var d = x.createImageData(2, 1); d.data[0] = 255; d.data[3] = 255; x.putImageData(d, 0, 0); var e = new ImageData(new Uint8ClampedArray(8), 2); [d instanceof ImageData, d.width, d.height, d.data.length, Array.from(x.getImageData(0, 0, 1, 1).data).join(" "), e.height].join()`:                                                                                                                                                                                           "true,2,1,8,255 0 0 255,1",
		`var x = fresh().getContext("2d"); x.font = "20px sans-serif"; var m = x.measureText("Hello"); [m instanceof TextMetrics, m.width > 20, m.width < 80, m.actualBoundingBoxAscent > 5, m.fontBoundingBoxAscent > 10].join()`:                                                                                                                                                                                                                                                                                       "true,true,true,true,true",
		`var x = fresh().getContext("2d"); x.clearRect(0, 0, 40, 20); x.fillStyle = "black"; x.font = "16px sans-serif"; x.textBaseline = "top"; x.fillText("WW", 0, 0); var d = x.getImageData(0, 0, 40, 20).data, ink = 0; for (var i = 3; i < d.length; i += 4) if (d[i] > 0) ink++; ink > 30`:                                                                                                                                                                                                                        "true",
		`var c = document.createElement("canvas"); c.getContext("2d").fillRect(0, 0, 40, 20); c.width = 30; [c.width, c.getContext("2d").getImageData(0, 0, 1, 1).data[3], c.getContext("2d").fillStyle].join()`:                                                                                                                                                                                                                                                                                                         "30,0,#000000",
		`var c = document.createElement("canvas"); c.width = 2; c.height = 2; var x = c.getContext("2d"); x.fillStyle = "blue"; x.fillRect(0, 0, 2, 2); var u = c.toDataURL(); [u.slice(0, 22), u.length > 50, c.toDataURL("image/jpeg").slice(0, 23), document.createElement("canvas").getContext("2d").getImageData(0, 0, 1, 1).data.length].join()`:                                                                                                                                                                   "data:image/png;base64,,true,data:image/jpeg;base64,,4",
		`var a = document.createElement("canvas"); a.width = a.height = 4; a.getContext("2d").fillStyle = "lime"; a.getContext("2d").fillRect(0, 0, 4, 4); var x = fresh().getContext("2d"); x.clearRect(0, 0, 40, 20); x.drawImage(a, 10, 10); x.drawImage(a, 0, 0, 4, 4, 20, 0, 8, 8); [x.getImageData(11, 11, 1, 1).data[1], x.getImageData(26, 6, 1, 1).data[1], x.getImageData(5, 5, 1, 1).data[3]].join()`:                                                                                                         "255,255,0",
		`var a = fresh(), z = document.createElement("canvas"); z.width = 0; var x = z.getContext("2d"); x.drawImage(a, 0, 0); x.drawImage(a, 0, 0, 5, 5); [z.width, x.getImageData(0, 0, 1, 1).data.length].join()`:                                                                                                                                                                                                                                                                                                     "0,4",
	} {
		if got := eval(t, z, js); got != want {
			t.Errorf("%s:\n got %s\nwant %s", js, got, want)
		}
	}
}

// A canvas drawn on is painted, at its attributes' size, and toBlob
// calls back with a PNG.
func TestCanvasShown(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0"><canvas id=c width=50 height=30></canvas><script>
var c = document.getElementById("c"), x = c.getContext("2d"), log = [];
x.fillStyle = "red"; x.fillRect(0, 0, 50, 30);
c.toBlob(function (b) { log.push(b instanceof Blob, b.type, b.size > 0); });
var r = c.getBoundingClientRect(); log.push(r.width, r.height);
</script>`), "https://e.com/")
	for range 5 {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
	}
	if got := eval(t, z, `log.join()`); got != "50,30,true,image/png,true" {
		t.Errorf("got %s", got)
	}
	if z.page == nil {
		t.Fatal("no page")
	}
	var shown bool
	for u, c := range z.js.canvasURLs {
		if c.n.ID() == "c" {
			d := zeroPaint{z}.Pixels(u, 50, 30)
			if d != nil {
				w, h, pix := d.Pixels()
				shown = w == 50 && h == 30 && pix[0] == 255 && pix[3] == 255
			}
		}
	}
	if !shown {
		t.Error("the canvas's pixels aren't served for painting")
	}
}

// TestCanvasColorEmoji checks that colour (bitmap) emoji glyphs are drawn
// by fillText and strokeText, as images, and count in measureText.
func TestCanvasColorEmoji(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><canvas id=c width=50 height=50></canvas>`), "https://e.com/")
	got := eval(t, z, `var x = c.getContext("2d"), out = [];
for (const op of ["fillText", "strokeText"]) {
  x.clearRect(0, 0, 50, 50); x.font = "35px sans-serif"; x[op]("👾", 0, 37);
  var d = x.getImageData(0, 0, 50, 50).data, n = 0;
  for (let i = 0; i < d.length; i += 4) if (d[i+3] && (d[i] != d[i+1] || d[i+1] != d[i+2])) n++;
  out.push(n > 200);
}
var m = x.measureText("👾");
out.push(m.actualBoundingBoxAscent > 20, m.actualBoundingBoxRight > 20);
out.join()`)
	if got == "false,false,false,false" {
		t.Skip("no colour emoji font")
	}
	if got != "true,true,true,true" {
		t.Errorf("emoji drawn, stroked, ascent, right = %s", got)
	}
}

// TestRectsBehindEye checks that a box transformed behind the viewer
// still has a finite rect (its corners projected through the eye, as
// browsers do).
func TestRectsBehindEye(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><div style="perspective: 100px">
<div id=d style="transform: perspective(12890px) translateZ(101.5px); padding: 12px; border: 2px solid; height: 1000%"></div></div>`), "https://e.com/")
	got := eval(t, z, `var r = d.getBoundingClientRect(), q = d.getClientRects()[0];
[r.left, r.top, r.width, r.height, q.width].every(Number.isFinite) + "," + (r.height > 1000)`)
	if got != "true,true" {
		t.Errorf("finite, projected = %s", got)
	}
}
