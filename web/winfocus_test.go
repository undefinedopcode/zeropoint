package web

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// Windows and elements hear of the focus moving between a page and its
// frame, and out of the page, in Chrome's order.
func TestWindowFocus(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0} input,iframe{display:block;border:0;margin:0;width:200px;height:30px} iframe{height:100px}</style><body><input id=q><input id=r><iframe id=f srcdoc="<body style='margin:0'><input id=i style='display:block'><p>text</p><script>for (const t of ['focus','blur']) addEventListener(t, e => parent.L.push('in:' + (e.target === window ? 'window' : e.target.id) + ' ' + t), true)</script>"></iframe><script>var L = [];
for (const t of ["focus", "blur", "focusin", "focusout", "change", "mousedown"]) addEventListener(t, e => L.push((e.target === window ? "window" : e.target.id || e.target.nodeName) + " " + t), true);
document.addEventListener("visibilitychange", () => L.push(document.visibilityState + " " + document.hasFocus() + " " + document.activeElement.id + " " + q.matches(":focus")));
function said() { var d = f.contentDocument, s = L.join("~"); L = []; return s + "|" + (document.activeElement.id || document.activeElement.nodeName) + " " + (d.activeElement.id || d.activeElement.nodeName) + " " + document.hasFocus() + d.hasFocus(); }
</script>`), "https://e.com/")
	till(t, z, `f.contentDocument && !!f.contentDocument.getElementById("i")`)
	z.Settle(testText, 800, 600, 50*time.Millisecond)
	press := func(x, y float32) func() {
		return func() {
			for _, a := range []zp.WebPointerAction{zp.WebMove, zp.WebPress, zp.WebRelease} {
				z.Pointer(zp.WebPointer{Action: a, Button: zp.ButtonLeft, X: x, Y: y})
			}
		}
	}
	js := func(s string) func() { return func() { eval(t, z, s) } }
	for _, c := range []struct {
		name string
		do   func()
		want string
	}{
		{"at first", func() {}, "|BODY BODY truefalse"},
		{"a field", js("q.focus()"), "q focus~q focusin|q BODY truefalse"},
		{"one in the frame", js("f.contentDocument.getElementById('i').focus()"), "q blur~q focusout~window blur~in:window focus~in:i focus|f i truetrue"},
		{"back", js("r.focus()"), "in:i blur~in:window blur~window focus~r focus~r focusin|r BODY truefalse"},
		{"the frame", js("f.focus()"), "r blur~r focusout~window blur~in:window focus~f focus~f focusin|f BODY truetrue"},
		{"a press in the page", press(300, 300), "HTML mousedown~in:window blur~window focus~f blur~f focusout|BODY BODY truefalse"},
		{"a press in the frame", press(50, 140), "window blur~in:window focus|f BODY truetrue"},
		{"window.focus()", js("window.focus()"), "in:window blur~window focus|BODY BODY truefalse"},
		{"iframe.blur()", js("f.contentDocument.getElementById('i').focus(); L = []; f.blur()"), "in:i blur~in:window blur~window focus|BODY BODY truefalse"},
		{"typed", func() { eval(t, z, "q.focus(); L = []"); z.TypeKey(zp.WebKey{Key: 'x', Text: "x", Pressed: true}) }, "|q BODY truefalse"},
		{"another tab", func() { z.SetVisible(false) }, "q change~q blur~q focusout~window blur~hidden false q false|q BODY falsefalse"},
		{"this one", func() { z.SetVisible(true) }, "visible false q false~window focus~q focus~q focusin|q BODY truefalse"},
		{"the browser's own", func() { z.SetActive(false); z.SetActive(false) }, "q blur~q focusout~window blur|q BODY falsefalse"},
		{"moved meanwhile", js("r.focus()"), "|r BODY falsefalse"},
		{"back in the page", func() { z.SetActive(true) }, "window focus~r focus~r focusin|r BODY truefalse"},
	} {
		c.do()
		if got := eval(t, z, "said()"); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

// What gets the focus is scrolled to where :focus has it, before it's told.
func TestFocusScrollsAsFocused(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;height:9000px}#b{position:absolute;top:0}#b:focus{top:5000px}#a{position:absolute;top:0}</style><body><input id=a><div id=b tabindex=0>b</div><script>var L=[];
for (const t of ["focus", "blur", "scroll"]) addEventListener(t, e => L.push(t + " " + (e.target.id || "doc") + (scrollY > 4000)), true)</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, 50*time.Millisecond)
	const want = "focus afalse,blur afalse,focus btrue,scroll doctrue"
	eval(t, z, "a.focus(); b.focus()")
	z.Settle(testText, 800, 600, 100*time.Millisecond)
	if got := eval(t, z, "L.join()"); got != want {
		t.Errorf("focus(): %s, want %s", got, want)
	}
	eval(t, z, "b.blur(); scrollTo(0, 0)")
	z.Settle(testText, 800, 600, 100*time.Millisecond)
	eval(t, z, "a.focus(); L = ['focus afalse']")
	z.tab(false)
	z.Settle(testText, 800, 600, 100*time.Millisecond)
	if got := eval(t, z, "L.join()"); got != want {
		t.Errorf("Tab: %s, want %s", got, want)
	}
}
