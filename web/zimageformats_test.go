package web

import (
	"encoding/base64"
	"fmt"
	"os"
	"testing"
)

// AVIF, HEIC and JPEG XL images load (as html5test checks: their
// natural size), and their pixels draw.
func TestImageFormats(t *testing.T) {
	for _, f := range []string{"avif/testdata/opaque.avif", "avif/testdata/opaque.heic", "jxl/testdata/lossy.jxl"} {
		t.Run(f, func(t *testing.T) { testImageFormat(t, f) })
	}
}

func testImageFormat(t *testing.T, file string) {
	data, err := os.ReadFile("internal/" + file)
	if err != nil {
		t.Fatal(err)
	}
	z := scripted(t, onePage(`<!doctype html><script>
var out = "?", img = new Image();
img.onload = function () {
  var c = document.createElement("canvas"); c.width = 64; c.height = 48;
  var x = c.getContext("2d"); x.drawImage(img, 0, 0);
  out = img.naturalWidth + "x" + img.naturalHeight + " " + Array.prototype.join.call(x.getImageData(50, 5, 1, 1).data);
};
img.onerror = function () { out = "error"; };
img.src = "data:image/`+file[len(file)-4:]+`;base64,`+base64.StdEncoding.EncodeToString(data)+`";
</script>`), "https://e.com/")
	waitFor(t, z, "out != '?'")
	got := eval(t, z, "out")
	var w, h, r, g, b, a int
	if n, _ := fmt.Sscanf(got, "%dx%d %d,%d,%d,%d", &w, &h, &r, &g, &b, &a); n != 6 || w != 64 || h != 48 || abs(r-20) > 10 || abs(g-90) > 10 || abs(b-220) > 10 || a != 255 {
		t.Errorf("got %s", got)
	}
}
