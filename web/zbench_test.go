package web

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// A big page, from files: ZP_BENCH_DIR holds World_War_II.html (a 2 MB
// Wikipedia article) and its sheets, css1.css and css2.css (not in the
// repository).
type benchSite string

func (b benchSite) Fetch(_ context.Context, r *Request) (*Response, error) {
	name := ""
	switch {
	case strings.HasPrefix(r.URL.Path, "/wiki/"):
		name = strings.TrimPrefix(r.URL.Path, "/wiki/") + ".html"
	case strings.Contains(r.URL.RawQuery, "site.styles"):
		name = "css2.css"
	case strings.HasSuffix(r.URL.Path, "load.php") && strings.Contains(r.URL.RawQuery, "only=styles"):
		name = "css1.css"
	}
	f, err := os.Open(filepath.Join(string(b), name))
	if name == "" || err != nil {
		return &Response{URL: r.URL, Status: 404, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
	}
	ct := "text/html"
	if strings.HasSuffix(name, ".css") {
		ct = "text/css"
	}
	return &Response{URL: r.URL, Status: 200, ContentType: ct, Header: http.Header{}, Body: f}, nil
}

func bigPage(t testing.TB) *Zero {
	dir := os.Getenv("ZP_BENCH_DIR")
	if dir == "" {
		t.Skip("ZP_BENCH_DIR isn't set")
	}
	z := NewZero(ZeroOptions{Fetcher: benchSite(dir)})
	z.Load("https://en.wikipedia.org/wiki/World_War_II")
	if !z.WaitLoaded(20 * time.Second) {
		t.Fatal("not loaded")
	}
	z.layoutIn(testText, 1200, 800)
	return z
}

// TestBigPageTimes lays the page out from scratch (a new width each time)
// and reports how long styling, building boxes and laying them out take.
func TestBigPageTimes(t *testing.T) {
	z := bigPage(t)
	d := z.cur
	var st, bu, lo time.Duration
	const n = 5
	for i := range n {
		w := float32(1200 + i)
		t0 := time.Now()
		d.styler.SetEnv(z.env(w, 800, false))
		d.styler.Compute(d.dom)
		t1 := time.Now()
		root := layout.Build(d.dom, func(s string) string { return s })
		t2 := time.Now()
		l := &layout.Layout{Text: testText, Images: z.image, Quirks: d.dom.Quirks, WebFont: d.fonts.webFont}
		l.Run(root, w, 800)
		t3 := time.Now()
		st, bu, lo = st+t1.Sub(t0), bu+t2.Sub(t1), lo+t3.Sub(t2)
	}
	k := time.Duration(n)
	t.Logf("style %v, build %v, layout %v; total %v (per layout)", st/k, bu/k, lo/k, (st+bu+lo)/k)
}
