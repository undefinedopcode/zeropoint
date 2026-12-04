package zeropoint_test

import (
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web"
)

// A search box whose suggestions empty as each key is typed and fill
// again a moment later (as Google's do), typed into faster than they
// fill: the field keeps the focus and every letter.
func TestWebTypingDuringRerender(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	z := web.NewZero(web.ZeroOptions{Scripts: true})
	z.LoadHTML(`<!doctype html><body style="margin:0">
<form action="/search"><div id=box style="border:1px solid #ccc;border-radius:24px;padding:8px">
<textarea id=q name=q rows=1 style="width:400px"></textarea>
<ul id=sug style="margin:0;padding:0"></ul></div></form>
<script>
var q = document.getElementById("q"), sug = document.getElementById("sug"), box = document.getElementById("box"), n = 0;
q.addEventListener("input", function () {
  var v = q.value, mine = ++n;
  sug.innerHTML = "";
  box.style.borderRadius = "24px";
  setTimeout(function () {
    if (mine !== n) return;
    var h = "";
    for (var i = 0; i < 8; i++) h += "<li>" + v + " suggestion " + i + "</li>";
    sug.innerHTML = h;
    box.style.borderRadius = "24px 24px 0 0";
  }, 40);
});
</script>`, "https://e.com/")
	if !z.WaitLoaded(2 * time.Second) {
		t.Fatal("not loaded")
	}
	th := zp.LightTheme
	h := zp.NewHarness(t, zp.Col(zp.WebView(&th, "page", z).W(zp.Px(800)).H(zp.Px(600))))
	for range 3 {
		h.Frame()
	}
	kids := h.Kids("page")
	if len(kids) != 1 {
		t.Fatalf("controls: %q", kids)
	}
	id := kids[0]
	h.Click(id)
	if h.Focused() != id || z.FocusedField() != id {
		t.Fatalf("clicked: focus %q, page's %q", h.Focused(), z.FocusedField())
	}
	typed := ""
	for i, r := range "weather in paris" {
		typed += string(r)
		h.Key(zp.Key(r), string(r))
		if i%3 == 2 {
			time.Sleep(60 * time.Millisecond) // the suggestions come back
			h.Frame()
		}
		if h.Focused() != id {
			t.Fatalf("after %q the focus went to %q", typed, h.Focused())
		}
		if got := h.Text(id); got != typed {
			t.Fatalf("after %q the field has %q", typed, got)
		}
	}
	time.Sleep(60 * time.Millisecond)
	h.Frame()
	h.Frame()
	if got := h.Text(id); got != typed {
		t.Fatalf("settled: the field has %q", got)
	}
}

// A field that upper-cases what's typed and puts the caret back where it
// was (as input masks do): typing in the middle stays in the middle,
// because the page reads the user's caret and its setSelectionRange
// moves it.
func TestWebTypingMaskKeepsCaret(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	z := web.NewZero(web.ZeroOptions{Scripts: true})
	z.LoadHTML(`<!doctype html><body style="margin:0"><input id=q value="ABEF" style="width:300px">
<script>
var q = document.getElementById("q");
q.addEventListener("input", function () {
  var at = q.selectionStart;
  q.value = q.value.toUpperCase();
  q.setSelectionRange(at, at);
});
</script>`, "https://e.com/")
	if !z.WaitLoaded(2 * time.Second) {
		t.Fatal("not loaded")
	}
	th := zp.LightTheme
	h := zp.NewHarness(t, zp.Col(zp.WebView(&th, "page", z).W(zp.Px(800)).H(zp.Px(600))))
	for range 3 {
		h.Frame()
	}
	id := h.Kids("page")[0]
	h.Click(id)
	h.KeyMods(zp.KeyEnd, "", 0)
	h.KeyMods(zp.KeyLeft, "", 0)
	h.KeyMods(zp.KeyLeft, "", 0)
	for _, r := range "cd" {
		h.Key(zp.Key(r), string(r))
		// The page's input handler runs in a task: a frame or two, or
		// more on a busy machine.
		for i := 0; i < 50 && strings.ContainsAny(h.Text(id), "cd"); i++ {
			h.Frame()
			time.Sleep(5 * time.Millisecond)
		}
	}
	if got := h.Text(id); got != "ABCDEF" {
		t.Fatalf("the field has %q", got)
	}
	if a, c := h.Caret(id); a != 4 || c != 4 {
		t.Fatalf("the caret is at %d-%d, want 4", a, c)
	}
}
