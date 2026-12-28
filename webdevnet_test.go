package zeropoint_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web"
)

// Devtools' Network panel: the page's requests, the one picked's parts,
// and the save menu's choices.
func TestWebDevToolsNetwork(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<!doctype html><script src=/app.js></script><img src=/gone.png>`)
		case "/app.js":
			w.Header().Set("Content-Type", "text/javascript")
			io.WriteString(w, `window.ran = "scripted"`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	th := zp.DarkTheme
	z := web.NewZero(web.ZeroOptions{Scripts: true, Fetcher: &web.NetFetcher{}})
	d := web.NewDevTools("dev")
	copied, saved := "", ""
	d.Copy = func(s string) { copied = s }
	d.Save = func(_ *web.Zero, har, secrets bool) {
		saved += map[bool]string{true: "har", false: "trace"}[har] + map[bool]string{true: "+secrets", false: ""}[secrets] + " "
	}
	d.Toggle()
	view := func() *zp.El { return d.View(&th, z, zp.WebView(&th, "page", z).Grow(1)) }
	h := zp.NewHarness(t, view())
	pump := func() {
		for range 3 {
			h.Frame()
			for _, ev := range h.Events() {
				d.Event(z, ev)
			}
			h.Show(view())
		}
	}
	z.Load(srv.URL + "/")
	for end := time.Now().Add(5 * time.Second); len(z.Requests()) < 3 && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
		pump()
	}
	if !d.Changed(z) && len(z.Requests()) == 0 {
		t.Fatal("nothing recorded")
	}
	time.Sleep(50 * time.Millisecond)
	d.Event(z, zp.Selected{ID: "dev.tab", Value: web.DevNetwork})
	pump()
	if d.Changed(z) {
		t.Error("changed since it was drawn")
	}
	pick := func(part string) {
		t.Helper()
		for _, e := range z.Requests() {
			if strings.Contains(e.URL, part) {
				k := string(rune('0' + e.ID))
				d.Event(z, zp.TableEvent{ID: "dev.net", Kind: zp.TableSelect, Cursor: k, Anchor: k, Selected: []string{k}})
				pump()
				return
			}
		}
		t.Fatalf("no %s", part)
	}
	pick("app.js")
	for _, part := range []string{"headers", "times", "body"} {
		d.Event(z, zp.Selected{ID: "dev.net.part", Value: part})
		pump()
	}
	h.Click("dev.net.copybody")
	pump()
	if copied != `window.ran = "scripted"` {
		t.Errorf("copied %q", copied)
	}
	h.Click("dev.net.copycurl")
	pump()
	if !strings.HasPrefix(copied, "curl '"+srv.URL+"/app.js'") || !strings.Contains(copied, "User-Agent") {
		t.Errorf("copied %q", copied)
	}
	d.Event(z, zp.Selected{ID: "dev.net.kind", Value: "bad"})
	pump()
	h.Click("dev.save")
	pump()
	h.Click("dev.save.menu")
	pump()
	h.Click("dev.save.har")
	pump()
	if saved != "trace har " {
		t.Errorf("saved %q", saved)
	}
	h.Click("dev.net.clear")
	pump()
	if n := len(z.Requests()); n != 0 {
		t.Errorf("%d requests once cleared", n)
	}
}
