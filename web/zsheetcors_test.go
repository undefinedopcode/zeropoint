package web

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A link's sheet of another origin's, asked for with crossorigin, is
// refused unless its server lets the page have it; its entry tells of it.
func TestSheetCORS(t *testing.T) {
	s := onePage(`<!DOCTYPE html><link rel=stylesheet crossorigin href="https://cdn.test/yes.css"><link rel=stylesheet crossorigin href="https://cdn.test/no.css">
<link rel=stylesheet href="https://cdn.test/plain.css"><p id=a>x<p id=b>x<p id=c>x`)
	s.pages["https://cdn.test/yes.css"] = "#a { color: red }"
	s.pages["https://cdn.test/no.css"] = "#b { color: red }"
	s.pages["https://cdn.test/plain.css"] = "#c { color: red }"
	css := http.Header{"Content-Type": {"text/css"}}
	allowed := css.Clone()
	allowed.Set("Access-Control-Allow-Origin", "https://e.com")
	s.heads = map[string]http.Header{"https://cdn.test/yes.css": allowed, "https://cdn.test/no.css": css, "https://cdn.test/plain.css": css}
	z := scripted(t, s, "https://e.com/")
	till(t, z, `performance.getEntriesByType("resource").length >= 3 ? "yes" : ""`)
	if got, want := eval(t, z, `[a, b, c].map(e => getComputedStyle(e).color).join("|")`), "rgb(255, 0, 0)|rgb(0, 0, 0)|rgb(255, 0, 0)"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	if got, want := eval(t, z, `performance.getEntriesByType("resource").map(e => e.name.slice(17) + " " + e.responseStatus + " " + e.contentType).sort().join("|")`),
		"no.css 0 |plain.css 0 |yes.css 200 text/css"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// A shared worker's script is no one page's resource; what a worker
// imports is its own.
func TestWorkerResources(t *testing.T) {
	s := onePage(`<!DOCTYPE html><script>
var got = "", w = new SharedWorker("shared.js"); w.port.onmessage = function (e) { got = e.data; };
</script>`)
	s.pages["https://e.com/shared.js"] = `importScripts("lib.js"); onconnect = function (e) {
		e.ports[0].postMessage(performance.getEntriesByType("resource").map(function (e) { return e.name + " " + e.initiatorType; }).join()); };`
	s.pages["https://e.com/lib.js"] = "var x = 1;"
	z := scripted(t, s, "https://e.com/")
	till(t, z, `got`)
	if got, want := eval(t, z, `got + "|" + performance.getEntriesByType("resource").map(e => e.name).join()`), "https://e.com/lib.js other|"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// A frame's page that came by way of another origin's redirect: when is
// that origin's to tell of, and it didn't.
func TestFrameRedirectTiming(t *testing.T) {
	far := httptest.NewServer(nil)
	defer far.Close()
	near := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<!DOCTYPE html><iframe src="/away"></iframe><iframe src="/round"></iframe>`)
		case "/away":
			http.Redirect(w, r, far.URL+"/back", 302)
		case "/round":
			http.Redirect(w, r, "/end", 302)
		default:
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<p>end")
		}
	}))
	defer near.Close()
	far.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, near.URL+"/round", 302)
	})
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}, Scripts: true})
	defer z.Close()
	z.Load(near.URL + "/")
	z.WaitLoaded(5 * time.Second)
	z.Settle(testText, 400, 300, 5*time.Second)
	till(t, z, `performance.getEntriesByType("resource").length >= 2 ? "yes" : ""`)
	if got, want := eval(t, z, `performance.getEntriesByType("resource").map(e => new URL(e.name).pathname + " " + (e.redirectStart > 0) + " " + (e.connectStart > 0) + " " + e.responseStatus).sort().join("|")`),
		"/away false false 0|/round true true 200"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// Another origin's page in a frame is told of when it's loaded, however
// soon its answer came; its address with its fragment; a worker's too.
func TestFrameLoadTiming(t *testing.T) {
	s := onePage(`<!DOCTYPE html><iframe src="https://far.test/#f"></iframe><script>var w = new Worker("w.js#frag"), said = ""; w.onmessage = function () { said = "yes"; };</script>`)
	s.pages["https://far.test/"] = `<!DOCTYPE html><img src="slow.png">`
	s.pages["https://far.test/slow.png"] = pngOfSize(3, 3)
	s.pages["https://e.com/w.js"] = "postMessage(1);"
	z := scripted(t, s, "https://e.com/", func(o *ZeroOptions) {
		f := o.Fetcher
		o.Fetcher = FetcherFunc(func(ctx context.Context, r *Request) (*Response, error) {
			if r.URL.Path == "/slow.png" {
				time.Sleep(400 * time.Millisecond)
			}
			asked := r.URL
			at := *r.URL
			at.Fragment = ""
			r.URL = &at
			resp, err := f.Fetch(ctx, r)
			if err == nil {
				resp.URL = asked
			}
			return resp, err
		})
	})
	till(t, z, `said && performance.getEntriesByType("resource").length >= 2 ? "yes" : ""`)
	if got, want := eval(t, z, `performance.getEntriesByType("resource").map(e => e.name + " " + (e.duration > 350)).sort().join("|")`),
		"https://e.com/w.js#frag false|https://far.test/#f true"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
