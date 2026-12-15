package web

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// esServer serves a page at a.test and event streams at a.test and
// b.test (over one listener), noting what each stream request said.
func esServer(t *testing.T) (*NetFetcher, func() []string) {
	var mu sync.Mutex
	var heard []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, _ := r.Cookie("n")
		n := "0"
		if c != nil {
			n = c.Value
		}
		if r.URL.Path != "/" {
			mu.Lock()
			heard = append(heard, fmt.Sprintf("%s%s n=%s last=%q accept=%q origin=%q", r.Host, r.URL.Path, n, r.Header.Get("Last-Event-ID"), r.Header.Get("Accept"), r.Header.Get("Origin")))
			mu.Unlock()
		}
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<!doctype html><script>var log = [];</script>`)
		case "/stream":
			// first: two events (one named, ids), then the end; again:
			// one more; the third time, 204 (stop).
			w.Header().Set("Content-Type", "text/event-stream")
			switch n {
			case "0":
				http.SetCookie(w, &http.Cookie{Name: "n", Value: "1", Path: "/"})
				fmt.Fprint(w, "\xef\xbb\xbfretry: 20\r\n: a comment\r\nid: 7\ndata: a\ndata:  b\n\nevent: ping\nid: 8\rdata: c\r\r")
			case "1":
				http.SetCookie(w, &http.Cookie{Name: "n", Value: "2", Path: "/"})
				fmt.Fprint(w, "data: d\n\ndata: lost (no blank line)")
			default:
				w.WriteHeader(http.StatusNoContent)
			}
		case "/cors":
			w.Header().Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			fmt.Fprint(w, "data: x\n\n")
		case "/nocors", "/html":
			w.Header().Set("Content-Type", "text/html")
			if r.URL.Path == "/nocors" {
				w.Header().Set("Content-Type", "text/event-stream")
			}
			fmt.Fprint(w, "data: x\n\n")
		}
	}))
	t.Cleanup(srv.Close)
	tr := srv.Client().Transport.(*http.Transport).Clone()
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	f := &NetFetcher{Client: &http.Client{Transport: tr}, Cookies: NewCookieJar("")}
	return f, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), heard...)
	}
}

// EventSource: a stream's events (fields, line ends, a BOM, comments,
// names, ids), connecting again after the end with the last ID (and the
// cookies the last response set), stopping at a 204; CORS; a stream
// that isn't text/event-stream fails.
func TestEventSource(t *testing.T) {
	f, heard := esServer(t)
	z := NewZero(ZeroOptions{Fetcher: f, Scripts: true})
	t.Cleanup(z.Close)
	z.Load("http://a.test/")
	if !z.WaitLoaded(2e9) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, 2e9)
	eval(t, z, `var es = new EventSource("/stream"), done = false;
log.push("state " + es.readyState + " " + es.url);
function say(e) { log.push(e.type + " " + JSON.stringify(e.data) + " " + e.lastEventId + " " + e.origin + " " + e.isTrusted); }
es.onopen = function (e) { log.push("open " + es.readyState + " " + e.isTrusted); };
es.onmessage = say; es.addEventListener("ping", say);
es.onerror = function () { log.push("error " + es.readyState); if (es.readyState === 2) done = true; };`)
	waitJS(t, z, "done")
	got := eval(t, z, `log.join("\n")`)
	want := `state 0 http://a.test/stream
open 1 true
message "a\n b" 7 http://a.test true
ping "c" 8 http://a.test true
error 0
open 1 true
message "d" 8 http://a.test true
error 0
error 2`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	h := heard()
	if len(h) != 3 || !strings.Contains(h[0], `n=0 last="" accept="text/event-stream"`) || !strings.Contains(h[1], `n=1 last="8"`) || !strings.Contains(h[2], `n=2 last="8"`) {
		t.Errorf("requests: %q", h)
	}

	eval(t, z, `log = []; var n = 0;
[["http://b.test/cors", false], ["http://b.test/nocors", false], ["/html", false], ["ftp://a.test/", false]].forEach(function (c) {
  var s = new EventSource(c[0], {withCredentials: c[1]});
  s.onmessage = function (e) { log.push(c[0] + " message " + e.data + " " + e.origin); s.close(); n++; };
  s.onerror = function () { log.push(c[0] + " error " + s.readyState); s.close(); n++; };
});`)
	waitJS(t, z, "n === 4")
	got = eval(t, z, `log.sort().join("\n")`)
	want = `/html error 2
ftp://a.test/ error 2
http://b.test/cors message x http://b.test
http://b.test/nocors error 2`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
