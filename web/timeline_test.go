package web

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// A NetFetcher with a timeline records each request: asked, sent, its
// headers, done, its size; the report counts it.
func TestTimelineRequests(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, strings.Repeat("x", 1000))
	}))
	defer srv.Close()
	tl := NewTimeline()
	f := &NetFetcher{Timeline: tl}
	u, _ := url.Parse(srv.URL + "/a.js")
	r, err := f.Fetch(context.Background(), &Request{URL: u, Dest: "script"})
	if err != nil {
		t.Fatal(err)
	}
	io.ReadAll(r.Body)
	r.Body.Close()
	if len(tl.requests) != 1 {
		t.Fatalf("%d requests", len(tl.requests))
	}
	rt := tl.requests[0]
	if rt.Dest != "script" || rt.Bytes != 1000 || rt.Status != 200 || rt.Proto != "HTTP/1.1" ||
		rt.Slot.Before(rt.Start) || rt.Head.Before(rt.Slot) || rt.End.Before(rt.Head) {
		t.Errorf("recorded %+v", rt)
	}
	var b strings.Builder
	tl.Report(&b)
	if !strings.Contains(b.String(), "1 requests (0 cached, 0 failed, 0 unfinished)") || !strings.Contains(b.String(), "script 1 (1 KB)") {
		t.Errorf("report:\n%s", b.String())
	}
}
