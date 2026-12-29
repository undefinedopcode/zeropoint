package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFetchLater(t *testing.T) {
	got := make(chan string, 20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/page":
			io.WriteString(w, `<body><iframe src="/frame"></iframe><script>
var log = [], a = new AbortController();
function t(f) { try { log.push(String(f())); } catch (e) { log.push(e.name + " " + e.message.replace(/^.*: /, "")); } }
fetchLater("/late?soon", { activateAfter: 0 });
fetchLater("/late?gone", { method: "POST", body: "kept" });
fetchLater("/late?dropped", { signal: a.signal }); a.abort();
t(() => fetchLater("/late", { method: "POST", body: "a".repeat(66000) }));
t(() => fetchLater("http://example.com/"));
t(() => fetchLater("/late", { activateAfter: -1 }));
</script>`)
		case "/frame":
			io.WriteString(w, `<script>fetchLater("/late?frame")</script>`)
		case "/late":
			b, _ := io.ReadAll(r.Body)
			ref := r.Header.Get("Referer")
			got <- r.URL.RawQuery + " " + string(b) + " " + ref[strings.LastIndex(ref, "/"):]
		}
	}))
	defer srv.Close()
	next := func(n int) string {
		var l []string
		for range n {
			select {
			case s := <-got:
				l = append(l, s)
			case <-time.After(5 * time.Second):
				t.Fatalf("not sent; came: %q", l)
			}
		}
		slices.Sort(l)
		return strings.Join(l, ", ")
	}
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}, Scripts: true})
	z.Load(srv.URL + "/page")
	z.WaitLoaded(5 * time.Second)
	z.Settle(testText, 800, 600, 2*time.Second)
	if s := next(1); s != "soon  /page" {
		t.Errorf("first came %q", s)
	}
	if s := eval(t, z, `log.join("; ")`); !strings.Contains(s, "QuotaExceededError got 66") || !strings.Contains(s, "SecurityError fetchLater was passed an insecure URL.; RangeError") {
		t.Errorf("refused: %s", s)
	}
	select {
	case s := <-got:
		t.Errorf("sent too soon: %s", s)
	case <-time.After(100 * time.Millisecond):
	}
	z.Close()
	if s := next(2); s != "frame  /frame, gone kept /page" {
		t.Errorf("when it went: %q", s)
	}
}

// What a page and its frames may have waiting.
func TestLateBook(t *testing.T) {
	z := NewZero(ZeroOptions{})
	defer z.Close()
	b := &z.lates
	if had, ok := b.take(z, "https://a", 60<<10); !ok {
		t.Fatalf("60 KB refused: %d left", had)
	}
	if had, ok := b.take(z, "https://a", 5<<10); ok || had != 4<<10 {
		t.Errorf("another 5 KB to it: %d, %v", had, ok)
	}
	for _, o := range []string{"b", "c", "d", "e", "f", "g", "h"} {
		if _, ok := b.take(z, o, lateOrigin); !ok {
			t.Errorf("%s: refused", o)
		}
	}
	if had, ok := b.take(z, "i", 5<<10); ok || had != 4<<10 {
		t.Errorf("past 512 KB: %d, %v", had, ok)
	}
	b.take(z, "b", -lateOrigin)
	if _, ok := b.take(z, "i", 5<<10); !ok {
		t.Error("room made, and still refused")
	}
}
