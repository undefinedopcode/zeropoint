package web

import (
	"bytes"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// Shadows, blend modes, filters, letterSpacing and createImageBitmap
// draw as Chrome does: testdata/canvasfx/page.html's probes, against
// what Chrome gave for them (chrome.txt). Pixels may differ a little
// (more where blurred: Chrome blurs with Skia).
func TestCanvasEffectsMatchChrome(t *testing.T) {
	page, err := os.ReadFile("testdata/canvasfx/page.html")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/canvasfx/chrome.txt")
	if err != nil {
		t.Fatal(err)
	}
	z := scripted(t, onePage(string(page)), "https://e.com/")
	eval(t, z, `var log = []`) // for waitJS
	waitJS(t, z, `document.title === "done"`)
	got := map[string]string{}
	for _, l := range strings.Split(eval(t, z, `document.getElementById("out").textContent`), "\n") {
		k, v := probeKey(l)
		got[k] = v
	}
	for _, l := range strings.Split(strings.TrimSpace(string(want)), "\n") {
		k, w := probeKey(l)
		g, ok := got[k]
		switch {
		case !ok:
			t.Errorf("no %s (Chrome: %s)", k, w)
		case strings.Count(w, ",") == 3 && strings.Count(g, ",") == 3:
			tol := 4
			if strings.Contains(k, "blur") || strings.Contains(k, "shadow-stroke") {
				tol = 8
			}
			if d := rgbaDiff(w, g); d > tol {
				t.Errorf("%s: Chrome %s, got %s (off by %d)", k, w, g, d)
			}
		case g != w:
			t.Errorf("%s: Chrome %q, got %q", k, w, g)
		}
	}
}

// probeKey splits a probe's line into what it is and what it gave: a
// pixel's name and place, and its RGBA; or the whole line.
func probeKey(l string) (string, string) {
	f := strings.Fields(l)
	if len(f) == 3 && strings.Count(f[2], ",") == 3 && strings.Count(f[1], ",") == 1 {
		return f[0] + " " + f[1], f[2]
	}
	return l, l
}

func rgbaDiff(a, b string) int {
	as, bs := strings.Split(a, ","), strings.Split(b, ",")
	d := 0
	for i := range as {
		x, _ := strconv.Atoi(as[i])
		y, _ := strconv.Atoi(bs[i])
		d = max(d, x-y, y-x)
	}
	return d
}

// An image from another origin taints a canvas unless <img crossorigin>
// asked for it and the server allowed the page; one it didn't allow
// doesn't load.
func TestCanvasCORSImages(t *testing.T) {
	pngData := func() []byte {
		var b bytes.Buffer
		m := image.NewRGBA(image.Rect(0, 0, 2, 2))
		for i := range m.Pix {
			m.Pix[i] = 255
		}
		png.Encode(&b, m)
		return b.Bytes()
	}()
	var origins []string
	var mu sync.Mutex
	imgs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		origins = append(origins, r.URL.Path+" "+r.Header.Get("Origin"))
		mu.Unlock()
		if r.URL.Path == "/open.png" {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(pngData)
	}))
	defer imgs.Close()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<!doctype html><title>c</title>`)
	}))
	defer page.Close()
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}, Scripts: true})
	z.Load(page.URL + "/")
	if !z.WaitLoaded(5e9) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, 1e9)
	t.Cleanup(z.closeScripts)
	eval(t, z, `var log = [];
		function tryDraw(name, src, co) {
			var i = new Image();
			if (co !== undefined) i.crossOrigin = co;
			i.onload = function () {
				var x = document.createElement("canvas").getContext("2d");
				x.drawImage(i, 0, 0);
				var r = "readable";
				try { x.getImageData(0, 0, 1, 1); } catch (e) { r = e.name; }
				log.push(name + " " + r);
			};
			i.onerror = function () { log.push(name + " error"); };
			i.src = src;
		}
		tryDraw("plain", "`+imgs.URL+`/open.png");
		tryDraw("anon", "`+imgs.URL+`/open.png", "anonymous");
		tryDraw("closed", "`+imgs.URL+`/closed.png", "anonymous");
		tryDraw("cred", "`+imgs.URL+`/open.png", "use-credentials");`)
	waitJS(t, z, `log.length >= 4`)
	if v := eval(t, z, `log.sort().join(", ")`); v != "anon readable, closed error, cred error, plain SecurityError" {
		t.Errorf("got %s", v)
	}
	mu.Lock()
	defer mu.Unlock()
	pageOrigin := strings.TrimSuffix(page.URL, "/")
	sawCORS := false
	for _, o := range origins {
		if o == "/open.png "+pageOrigin {
			sawCORS = true
		}
	}
	if !sawCORS {
		t.Errorf("no request with Origin %s: %q", pageOrigin, origins)
	}
}
