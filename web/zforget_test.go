package web

import (
	"context"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
	"time"
	"weak"
)

// Pages left are let go, with all their scripts have: whatever timers,
// frames and iframes they had, one after another of the same site.
func TestPagesForgotten(t *testing.T) {
	page := `<body><iframe srcdoc="<p>in<script>var up=parent.document</script>"></iframe><iframe src="/f"></iframe><video></video><a href="/x">x</a>
<script>setTimeout(function(){}, 1e7); setInterval(function(){}, 1e6); addEventListener("scroll", function(){}); var big = new Array(1000).fill(document);
navigator.permissions.query({name: "notifications"}); requestAnimationFrame(function f(){ requestAnimationFrame(f) })</script>`
	s := &site{pages: map[string]string{"https://e.com/f": "<p>f<script>setTimeout(function(){}, 1e7)</script>", "https://e.com/end": "<p>end<script>1</script>"}}
	urls := []string{"https://e.com/1", "https://e.com/2", "https://e.com/3", "https://e.com/end"}
	for _, u := range urls[:3] {
		s.pages[u] = page
	}
	z := scripted(t, s, urls[0])
	var was []weak.Pointer[scriptEnv]
	note := func() {
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
			n := 0
			for _, f := range z.frames {
				if f.child != nil && f.child.js != nil {
					n++
				}
			}
			if n == 2 {
				break
			}
			z.Settle(testText, 800, 600, 50*time.Millisecond)
		}
		was = append(was, weak.Make(z.js))
		for _, f := range z.frames {
			if f.child != nil && f.child.js != nil {
				was = append(was, weak.Make(f.child.js))
			}
		}
	}
	for _, u := range urls[1:] {
		z.Settle(testText, 800, 600, 200*time.Millisecond)
		note()
		z.Load(u)
		if !z.WaitLoaded(2 * time.Second) {
			t.Fatal("not loaded")
		}
	}
	z.Settle(testText, 800, 600, 200*time.Millisecond)
	if len(was) < 9 {
		t.Fatalf("%d windows, not 9", len(was))
	}
	s.mu.Lock()
	s.asked = nil // (requests know their pages)
	s.mu.Unlock()
	left := 0
	for range 20 {
		runtime.GC()
		left = 0
		for _, w := range was {
			if w.Value() != nil {
				left++
			}
		}
		if left == 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if left > 0 {
		t.Errorf("%d of %d windows left are still there", left, len(was))
	}
	runtime.KeepAlive(z)
}

// Memory's collected once pages have stopped coming.
func TestTidiedAfterPages(t *testing.T) {
	defer func(d time.Duration) { tidyQuiet = d }(tidyQuiet)
	tidyQuiet = 20 * time.Millisecond
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	was := m.NumForcedGC
	z := scripted(t, onePage("<p>x"), "https://e.com/")
	z.Settle(testText, 800, 600, 0)
	for range 100 {
		if runtime.ReadMemStats(&m); m.NumForcedGC > was {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("never collected")
}

// A tab that's closed is let go, all of it.
func TestClosedForgotten(t *testing.T) {
	s := onePage(`<title>x</title><p>x<iframe srcdoc="<p>in"></iframe><script>setInterval(function(){}, 1e6); document.fonts.ready.then(function(){})</script>`)
	var was []weak.Pointer[scriptEnv]
	func() {
		for range 3 {
			z := NewZero(ZeroOptions{Fetcher: s, Scripts: true}) // (scripted would keep it till the test's end)
			z.Load("https://e.com/")
			z.WaitLoaded(2 * time.Second)
			z.Settle(testText, 800, 600, 100*time.Millisecond)
			was = append(was, weak.Make(z.js))
			z.Close()
		}
	}()
	s.mu.Lock()
	s.asked = nil
	s.mu.Unlock()
	left := 0
	for range 20 {
		runtime.GC()
		left = 0
		for _, w := range was {
			if w.Value() != nil {
				left++
			}
		}
		if left == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Errorf("%d of %d closed tabs are still there", left, len(was))
}

// A popup that's closed as its opener goes, to another page or for good,
// is closed all the same, and forgotten.
func TestClosingPopupsForgotten(t *testing.T) {
	for _, how := range []string{"closed", "navigated"} {
		s := &site{pages: map[string]string{"https://e.com/": `<p>o`, "https://e.com/p": `<p>x`, "https://e.com/next": `<p>n<script>1</script>`}}
		z := NewZero(ZeroOptions{Fetcher: s, Scripts: true})
		z.Load("https://e.com/")
		z.WaitLoaded(2 * time.Second)
		z.Settle(testText, 400, 300, 100*time.Millisecond)
		eval(t, z, `var w = open("/p"); 0`)
		z.Settle(testText, 400, 300, 200*time.Millisecond)
		if len(z.popups) != 1 {
			t.Fatalf("%s: %d popups", how, len(z.popups))
		}
		p := z.popups[0]
		e := z.js
		z.EvalScript(`w.close()`)
		if how == "closed" {
			z.Close()
		} else {
			e.queue = nil // (as when it's left before its next task)
			z.Load("https://e.com/next")
			z.WaitLoaded(2 * time.Second)
			z.Settle(testText, 400, 300, 200*time.Millisecond)
			defer z.Close()
		}
		if !p.gone {
			t.Errorf("%s: its popup wasn't closed", how)
		}
	}
}

// A connection that's kept open doesn't keep what the request it was made
// for knew: a page, mostly.
func TestConnectionsForgetPages(t *testing.T) {
	for _, h2 := range []bool{false, true} {
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "x") }))
		srv.EnableHTTP2 = h2
		srv.StartTLS()
		roots := x509.NewCertPool()
		roots.AddCert(srv.Certificate())
		for name, fresh := range map[string]func() http.RoundTripper{
			"go":     func() http.RoundTripper { return goTransport(roots) },
			"chrome": func() http.RoundTripper { return newChromeTransport(roots) }} {
			// (one may be kept a while by chance, by a stale word on some
			// goroutine's stack; a leak keeps every one)
			kept := 0
			for ; kept < 3 && keepsPage(t, name, fresh(), srv.URL); kept++ {
			}
			if kept == 3 {
				t.Errorf("%s transport (HTTP/2 %v): an open connection keeps its first request's page", name, h2)
			}
		}
		srv.Close()
	}
}

// keepsPage says whether a connection of tr's to addr keeps what the request
// it was made for knew.
func keepsPage(t *testing.T, name string, tr http.RoundTripper, addr string) bool {
	type page struct{ big [1 << 16]byte }
	type key struct{}
	defer tr.(interface{ CloseIdleConnections() }).CloseIdleConnections()
	was := func() weak.Pointer[page] {
		p := &page{}
		ctx, cancel := context.WithCancel(context.WithValue(t.Context(), key{}, p))
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, "GET", addr, nil)
		r, err := tr.RoundTrip(req)
		if err != nil {
			t.Fatal(name, err)
		}
		io.Copy(io.Discard, r.Body)
		r.Body.Close()
		return weak.Make(p)
	}()
	for range 40 {
		if runtime.GC(); was.Value() == nil {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
	return true
}
