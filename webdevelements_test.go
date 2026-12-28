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

// Devtools' Elements panel: an element picked in the page, the rules
// that style it copied, $0 in the console, and a new page after.
func TestWebDevToolsElements(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/two" {
			io.WriteString(w, `<!doctype html><p id=other>two`)
			return
		}
		io.WriteString(w, `<!doctype html><style>
* { margin: 0 } body { letter-spacing: 1px } div { color: red } #box { color: blue; made-up: 1 }
</style><div id=box style="height: 100px"><p id=in>hello <b>there</b></p></div>
<script>document.getElementById("box").addEventListener("click", function pressed() {})</script>`)
	}))
	defer srv.Close()
	th := zp.DarkTheme
	z := web.NewZero(web.ZeroOptions{Scripts: true, Fetcher: &web.NetFetcher{}})
	defer z.Close()
	d := web.NewDevTools("dev")
	copied := ""
	d.Copy = func(s string) { copied = s }
	d.Toggle()
	d.Tab = web.DevElements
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
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !ok(); {
			if time.Now().After(end) {
				t.Fatalf("never %s", what)
			}
			time.Sleep(10 * time.Millisecond)
			d.Changed(z) // (an app asks now and then)
			pump()
		}
	}
	z.Load(srv.URL + "/")
	// pick picks what's at a point, till it's id.
	pick := func(id string, x, y float32) {
		t.Helper()
		until("picked "+id, func() bool {
			h.Click("dev.el.pick")
			pump()
			z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y})
			pump()
			z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: x, Y: y})
			pump()
			if h.Has("dev.el.copypath") {
				h.Click("dev.el.copypath")
				pump()
			}
			return copied == id
		})
	}
	pick("#box", 300, 60)
	h.Click("dev.el.copystyles")
	pump()
	for _, want := range []string{"height: 100px;", "color: blue;", "refused: made-up: 1", "overridden: color: red", "Inherited from", "letter-spacing: 1px;"} {
		if !strings.Contains(copied, want) {
			t.Errorf("no %q in\n%s", want, copied)
		}
	}
	h.Click("dev.el.copyhtml")
	pump()
	if !strings.HasPrefix(copied, `<div id="box"`) {
		t.Errorf("copied %q", copied)
	}
	for _, part := range []string{"computed", "box", "events", "html"} {
		d.Event(z, zp.Selected{ID: "dev.el.part", Value: part})
		pump()
	}

	d.Event(z, zp.Selected{ID: "dev.tab", Value: web.DevConsole})
	pump()
	z.ConsoleEval(`$0.id + "!"`)
	said := func(s string) func() bool {
		return func() bool {
			for _, l := range z.ConsoleSince(0) {
				if l.Level != "input" && strings.Contains(l.Text, s) {
					return true
				}
			}
			return false
		}
	}
	until("said $0", said("box!"))
	z.ConsoleEval(`"it is " + typeof $0x + typeof window.$0`)
	until("cleaned up", said("it is undefinedobject"))

	d.Event(z, zp.Selected{ID: "dev.tab", Value: web.DevElements})
	pump()
	z.Load(srv.URL + "/two")
	pick("#other", 20, 25)
	d.Toggle()
	pump()
}
