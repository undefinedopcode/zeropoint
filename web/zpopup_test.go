package web

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// window.open makes a window the opener's script has: same origin, it
// shares the opener's engine (its document and globals are the
// opener's to use), its opener is the opener, it's found again by
// name, and it closes for a script; noopener gives no window back. The
// app is given the window to show.
func TestPopups(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://p.test/":  `<!doctype html><p>opener`,
		"https://p.test/b": `<!doctype html><title>B</title><script>var fromB = opener.marker; opener.postMessage("hi " + name, "*");</script><p id=x>popup`,
	}}
	z := scripted(t, s, "https://p.test/")
	eval(t, z, `var marker = "m1", msgs = [];
addEventListener("message", function (e) { msgs.push(e.data + ":" + (e.source === w)); });
var w = open("/b", "pop");
var early = [w.location.href, w.opener === window, w.name];`)
	for i := 0; i < 20; i++ {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
	}
	waitJS(t, z, `msgs.length === 1`)
	got := eval(t, z, `JSON.stringify([early, w.document.title, w.document.getElementById("x").textContent, w.fromB, msgs,
  open("", "pop") === w, w.closed,
  (function () { var x = open("/b", "_blank", "noopener"); return x; })()])`)
	want := `[["about:blank",true,"pop"],"B","popup","m1",["hi pop:true"],true,false,null]`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	var pages []any
	var st zp.WebState
	z.Update(&st)
	for _, ef := range st.Effects {
		if o, ok := ef.(zp.WebOpenRequested); ok && o.NewWindow {
			pages = append(pages, o.Page)
		}
	}
	if len(pages) != 2 || pages[0] == nil {
		t.Errorf("open requests: %v", pages)
	}
	eval(t, z, `w.close()`)
	if got := eval(t, z, `String(w.closed)`); got != "true" {
		t.Errorf("closed after close(): %s", got)
	}
}

// A frame isn't navigated to a page it's in: a link that targets the
// page's frame with the page's own URL (href="#", a form's action) would
// nest the page in itself without end.
func TestFrameNotNavigatedToAncestor(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://n.test/":  `<!doctype html><iframe name=f src="/c"></iframe><a id=a target=f href="/">self</a><a id=b target=f href="/d">d</a>`,
		"https://n.test/c": `<!doctype html><p>c`,
		"https://n.test/d": `<!doctype html><p>d`,
	}}
	z := scripted(t, s, "https://n.test/")
	for i := 0; i < 5; i++ {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
	}
	eval(t, z, `document.getElementById("a").click()`)
	for i := 0; i < 5; i++ {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
	}
	if got := eval(t, z, `frames[0].location.pathname`); got != "/c" {
		t.Errorf("after a link to the page itself: %s", got)
	}
	eval(t, z, `document.getElementById("b").click()`)
	for i := 0; i < 5; i++ {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
	}
	if got := eval(t, z, `frames[0].location.pathname`); got != "/d" {
		t.Errorf("after a link elsewhere: %s", got)
	}
}

// A window sent to about:srcdoc (a frame's only) shows an error page of
// no origin: its opener can't read its properties (a SecurityError), but
// what HTML lets any window reach still works.
func TestPopupSrcdocCrossOrigin(t *testing.T) {
	s := &site{pages: map[string]string{"https://s.test/": `<!doctype html><p>x`}}
	z := scripted(t, s, "https://s.test/")
	eval(t, z, `var w = open(); w.location = "about:srcdoc";`)
	for i := 0; i < 10; i++ {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
	}
	got := eval(t, z, `function threw(f) { try { f(); return "none"; } catch (e) { return e.name; } }
JSON.stringify([threw(function () { return w.origin; }), threw(function () { return w.document; }), w.closed, w.length, typeof w.postMessage, w.then === undefined])`)
	if want := `["SecurityError","SecurityError",false,0,"function",true]`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A window opened at a javascript: address runs it there, a task later,
// and shows the string it gives.
func TestPopupJSURL(t *testing.T) {
	z := scripted(t, onePage(`<p>opener`), "https://p.test/")
	eval(t, z, `var log = [], w = open("javascript:opener.log.push(location.href + ' ' + isSecureContext + ' ' + typeof fetchLater); '<p id=x>made'", "", "popup");
log.push("opened"); w.addEventListener("load", function () { log.push("load " + w.document.getElementById("x").textContent); });`)
	waitJS(t, z, `log.length === 3`)
	if got := eval(t, z, `log.join("; ")`); got != "opened; about:blank true function; load made" {
		t.Error(got)
	}
}
