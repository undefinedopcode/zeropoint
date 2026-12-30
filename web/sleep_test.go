package web

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

func TestAskSleep(t *testing.T) {
	why := func(z *Zero) (s string) { z.AskSleep(func(w string) { s = w }); return s }
	typed := func(z *Zero, s string) {
		for _, c := range s {
			z.Key(zp.WebKey{Key: zp.Key(c), Text: string(c), Pressed: true})
			z.Key(zp.WebKey{Key: zp.Key(c)})
		}
	}
	load := func(body string) *Zero {
		return scripted(t, &site{all: `<!doctype html><body>` + body}, "https://e.com/")
	}
	is := func(z *Zero, what, want string) {
		t.Helper()
		if got := why(z); got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	z := load(`<input id=i value=x><div id=d contenteditable></div>`)
	is(z, "at rest", "")
	eval(t, z, `i.value = "the page's"`)
	is(z, "filled by the page", "")
	eval(t, z, `d.focus()`)
	typed(z, "hi")
	is(z, "written "+eval(t, z, `d.textContent`), "typed")
	eval(t, z, `d.textContent = ""`)
	is(z, "sent", "")

	z = load(`<iframe srcdoc="<div id=d contenteditable></div>"></iframe>`)
	z.Settle(testText, 400, 300, 200*time.Millisecond)
	eval(t, z, `frames[0].focus(); frames[0].document.getElementById("d").focus()`)
	typed(z, "hi")
	is(z, "written in a frame", "typed")

	z = load(`<script>onbeforeunload = e => { told = true; if (window.unsaved) e.preventDefault() }</script>`)
	z.userActivated()
	is(z, "with nothing unsaved", "")
	eval(t, z, `unsaved = true`)
	is(z, "with something unsaved", "asks")

	z = load(`<canvas id=c></canvas>`)
	eval(t, z, `s = c.captureStream(); 1`)
	is(z, "capturing", "capture")
	eval(t, z, `s.getTracks()[0].stop()`)
	is(z, "captured", "")

	z = load(`<form id=f method=post action="/done"><input name=a value=b></form>`)
	eval(t, z, `f.submit()`)
	till(t, z, `location.pathname == "/done" && document.readyState == "complete" ? "yes" : ""`)
	for end := time.Now().Add(5 * time.Second); z.Status().Loading && time.Now().Before(end); {
		z.Settle(testText, 400, 300, 50*time.Millisecond)
	}
	is(z, "sent to "+eval(t, z, `location.pathname`), "posted")
}

func TestTabStorage(t *testing.T) {
	s := &site{all: `<!doctype html><title>x</title><p>x<script>1</script>`}
	z := scripted(t, s, "https://e.com/")
	if z.TabStorage() != nil {
		t.Error("storage of nothing")
	}
	eval(t, z, `sessionStorage.a = "1"; sessionStorage.b = "2"`)
	kept := z.TabStorage()
	eval(t, z, `sessionStorage.a = "3"`)
	y := unloaded(t, s)
	y.SetTabStorage(kept)
	y.RestoreHistory([]SavedPage{{URL: "https://e.com/"}}, 0)
	for end := time.Now().Add(5 * time.Second); (y.js == nil || y.Status().Loading) && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		y.Settle(testText, 400, 300, 50*time.Millisecond)
	}
	if got := eval(t, y, `JSON.stringify(sessionStorage)`); got != `{"a":"1","b":"2"}` {
		t.Error(got)
	}
	if x := scripted(t, s, "https://e.com/"); eval(t, x, `sessionStorage.length`) != "0" {
		t.Error("another tab has it")
	}
}
