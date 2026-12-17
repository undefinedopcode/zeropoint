package zeropoint_test

import (
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web"
)

// Devtools' console beside a page: what the page logs (with where), its
// uncaught errors, and the prompt, which runs JavaScript in the page and
// recalls what was run with Up; the kinds of line can be hidden.
func TestWebDevToolsConsole(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	z := web.NewZero(web.ZeroOptions{Scripts: true})
	z.LoadHTML(`<!doctype html><title>Ducks</title><body><p id=p class="a b">hi</p><script>
console.log("hello", {a: 1, b: [1, 2]}, document.getElementById("p"));
console.warn("careful");
console.count(); console.count();
setTimeout(function () { null.x; }, 0);
</script>`, "https://e.com/page.html")
	if !z.WaitLoaded(2 * time.Second) {
		t.Fatal("not loaded")
	}
	th := zp.DarkTheme
	d := web.NewDevTools("dev")
	d.Toggle()
	view := func() *zp.El { return d.View(&th, z, zp.WebView(&th, "page", z).Grow(1)) }
	h := zp.NewHarness(t, view())
	pump := func() {
		for range 3 {
			h.Frame()
			for _, ev := range h.Events() {
				d.Event(z, ev)
			}
			d.Event(z, zp.FocusMoved{ID: h.Focused()})
			h.Show(view())
		}
	}
	time.Sleep(50 * time.Millisecond)
	pump()
	if h.Focused() != "dev.prompt" {
		t.Fatalf("opening devtools: the focus is on %q", h.Focused())
	}
	for _, r := range "document.title + 1" {
		h.Key(zp.Key(r), string(r))
		pump()
	}
	h.Key(zp.KeyEnter, "")
	pump()
	var got []string
	for _, l := range z.ConsoleSince(0) {
		got = append(got, l.Level+"|"+l.Text+"|"+l.Source)
	}
	// Each line as either engine has it: a call where its ( is (sobek's)
	// or its method's name (V8's, the js package's).
	want := [][]string{
		{"nav|Navigated to https://e.com/page.html|"},
		// (an inline script's source: the page, as V8 names it, or "(inline)"
		// with its lines counted from its start, as sobek)
		{`log|hello {a: 1, b: (2) [1, 2]} <p id="p" class="a b">|page.html (inline):2:12`, `log|hello {a: 1, b: (2) [1, 2]} <p id="p" class="a b">|page.html (inline):2:9`, `log|hello {a: 1, b: (2) [1, 2]} <p id="p" class="a b">|page.html:2:12`, `log|hello {a: 1, b: (2) [1, 2]} <p id="p" class="a b">|page.html:2:9`},
		{"warn|careful|page.html (inline):3:13", "warn|careful|page.html (inline):3:9", "warn|careful|page.html:3:13", "warn|careful|page.html:3:9"},
		{"info|default: 1|page.html (inline):4:14", "info|default: 1|page.html (inline):4:9", "info|default: 1|page.html:4:14", "info|default: 1|page.html:4:9"},
		{"info|default: 2|page.html (inline):4:31", "info|default: 2|page.html (inline):4:26", "info|default: 2|page.html:4:31", "info|default: 2|page.html:4:26"},
		{"input|document.title + 1|"},
		{`result|"Ducks1"|`},
		{"error|Uncaught TypeError: Cannot read property 'x' of null", "error|Uncaught TypeError: Cannot read properties of null (reading 'x')"},
		{"|page.html (inline):5:31", "|page.html:5:31"},
	}
	all := strings.Join(got, "\n")
	for _, ws := range want {
		found := false
		for _, w := range ws {
			found = found || strings.Contains(all, w)
		}
		if !found {
			t.Errorf("the console lacks %q; it has:\n%s", ws[0], all)
		}
	}
	if h.Text("dev.prompt") != "" {
		t.Errorf("the prompt kept %q", h.Text("dev.prompt"))
	}
	h.Key(zp.KeyUp, "")
	pump()
	if got := h.Text("dev.prompt"); got != "document.title + 1" {
		t.Errorf("Up recalled %q", got)
	}
	h.Click("dev.kind.warnings")
	pump()
	if d.Shown["warnings"] {
		t.Error("the Warnings chip didn't hide warnings")
	}
	h.Click("dev.close")
	pump()
	if d.Open {
		t.Error("still open")
	}
}
