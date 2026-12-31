package web

import (
	"testing"
	"time"
)

// An iframe sized by what's in it (frame-sizing), where its document lets
// it be: when it's loaded, and when it asks. As Chrome 159 has it.
func TestFrameSizing(t *testing.T) {
	const meta = `<!doctype html><meta name=responsive-embedded-sizing content="allow-origins=*"><style>*{margin:0}</style>`
	const box = `<div id=x style="width:100px;height:400px"></div>`
	s := onePage(`<!doctype html><style>iframe{border:0;display:block;frame-sizing:content-height}</style>
<iframe id=a src=in.html></iframe><iframe id=no src=no.html></iframe><iframe id=late src=late.html></iframe><iframe id=w src=wide.html style="frame-sizing:content-width"></iframe><iframe id=ar src=in.html style="aspect-ratio:2/1"></iframe>
<iframe id=gone src=gone.html></iframe><iframe id=else src=else.html></iframe><iframe id=vh src=vh.html></iframe><iframe id=abs src=abs.html></iframe>`)
	s.pages["https://e.com/in.html"] = meta + box
	s.pages["https://e.com/no.html"] = `<!doctype html>` + box
	s.pages["https://e.com/late.html"] = `<!doctype html><body>` + meta[len(`<!doctype html>`):] + box
	s.pages["https://e.com/wide.html"] = meta + `<div style="width:370px;height:9px"></div>`
	s.pages["https://e.com/else.html"] = `<!doctype html><meta name=responsive-embedded-sizing content="allow-origins=https://f.com">` + box
	s.pages["https://e.com/gone.html"] = meta + `<script>document.querySelector("meta").remove()</script>` + box
	s.pages["https://e.com/vh.html"] = meta + `<div style="height:200vh"></div>`
	s.pages["https://e.com/abs.html"] = meta + `<div style="position:absolute;height:500px;width:5px"></div>`
	z := scripted(t, s, "https://e.com/")
	eval(t, z, `window.sizes = () => [...document.querySelectorAll("iframe")].map(f => f.id + " " + f.offsetWidth + "x" + f.offsetHeight).join()`)
	const want = "a 300x400,no 300x150,late 300x150,w 370x150,ar 800x400,gone 300x400,else 300x150,vh 300x300,abs 300x500"
	settles := func(what, js, want string) {
		t.Helper()
		var got string
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
			if got = eval(t, z, js); got == want {
				return
			}
			z.Settle(testText, 800, 600, 50*time.Millisecond)
		}
		t.Errorf("%s: %s; want %s", what, got, want)
	}
	settles("loaded", `sizes()`, want)
	if got := eval(t, z, `a.contentDocument.getElementById("x").style.height = "250px"; a.offsetHeight`); got != "400" {
		t.Errorf("changed: %s high; want what it was, 400", got)
	}
	eval(t, z, `a.contentWindow.requestResize()`)
	settles("asked", `String(a.offsetHeight + " " + a.contentWindow.innerHeight)`, "250 250")
	eval(t, z, `vh.contentWindow.requestResize()`)
	settles("asked, by the viewport it had", `String(vh.offsetHeight)`, "300")
	for _, js := range []string{`requestResize()`, `no.contentWindow.requestResize()`} {
		if got := eval(t, z, `try { `+js+`; "none" } catch (e) { e.name }`); got != "NotAllowedError" {
			t.Errorf("%s: %s", js, got)
		}
	}
	if got := eval(t, z, `a.style.frameSizing = "auto"; var h = a.offsetHeight; a.style.frameSizing = ""; h + " " + a.offsetHeight`); got != "150 250" {
		t.Errorf("not sized, and again: %s; want 150 250", got)
	}
	eval(t, z, `a.src = "no.html"`)
	settles("another that doesn't", `String(a.offsetHeight)`, "150")
}
