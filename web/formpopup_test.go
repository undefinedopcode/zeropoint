package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A form sent into a window just opened takes the place of the window's
// own first load, begun or not.
func TestFormIntoNewWindow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/echo" {
			w.Write([]byte(`<script>opener.postMessage("` + r.Method + `", "*")</script>`))
		}
	}))
	defer srv.Close()
	for _, how := range []string{`f.submit()`, `fetch("/c").then(() => f.submit())`, `setTimeout(() => f.submit(), 100)`} {
		z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}, Scripts: true})
		z.Load(srv.URL + "/")
		z.WaitLoaded(3 * time.Second)
		z.Settle(testText, 800, 600, 500*time.Millisecond)
		eval(t, z, `var log = []; onmessage = e => log.push(e.data); var f = document.createElement("form");
			f.method = "post"; f.action = "/echo"; f.target = "p1"; document.body.append(f); open("/blank", "p1"); `+how+`; 1`)
		waitJS(t, z, `log.length > 0`)
		if g := eval(t, z, `log.join()`); g != "POST" {
			t.Errorf("%s: %s", how, g)
		}
		z.Close()
	}
}
