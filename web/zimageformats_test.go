package web

import (
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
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

// An animated JPEG XL image plays.
func TestJXLAnimation(t *testing.T) {
	data, err := os.ReadFile("internal/jxl/testdata/animation.jxl")
	if err != nil {
		t.Fatal(err)
	}
	frames, delays, plays := animation(data)
	if len(frames) != 3 || len(delays) != 3 || delays[1] != 120*time.Millisecond || plays != 0 {
		t.Errorf("%d frames, %v, %d times", len(frames), delays, plays)
	}
}

// A JPEG XL image we can't read is asked for again as something else.
func TestJXLAgain(t *testing.T) {
	const cut = "/wpBBhAwgQSIAAAIMAABBRhwQALTT/ISxmZ7" // (its end's missing)
	var asked []string
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path != "/i":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<!doctype html><img id=i src=/i>`)
			return
		case strings.Contains(r.Header.Get("Accept"), "image/jxl"):
			b, _ := base64.StdEncoding.DecodeString(cut)
			w.Header().Set("Content-Type", "image/jxl")
			w.Write(b)
		default:
			w.Header().Set("Content-Type", "image/png")
			png.Encode(w, image.NewRGBA(image.Rect(0, 0, 9, 7)))
		}
		mu.Lock()
		asked = append(asked, r.Header.Get("Accept"))
		mu.Unlock()
	}))
	defer srv.Close()
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}, Scripts: true})
	t.Cleanup(z.Close)
	z.Load(srv.URL + "/")
	if !z.WaitLoaded(2 * time.Second) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, time.Second)
	if got := eval(t, z, `document.getElementById('i').naturalWidth`); got != "9" {
		t.Errorf("its width: %s", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(asked) != 2 {
		t.Errorf("asked %d times: %q", len(asked), asked)
	}
}
