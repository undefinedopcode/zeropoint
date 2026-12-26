package web

import (
	"testing"
	"time"
)

// Iframes in shadow trees load and stay (they aren't among the window's
// frames), and those with no size run.
func TestShadowFrames(t *testing.T) {
	const in = `<!doctype html><script>addEventListener("message", e => e.source.postMessage("back " + e.data, "*")); parent.postMessage("hi " + location.search + innerWidth, "*")</script>`
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/in?closed": in,
		"https://e.com/in?later":  in,
		"https://e.com/in?empty":  in,
		"https://e.com/": `<!doctype html><body><div id=a></div><div id=b></div><div id=c></div><script>
var log = [], fs = {};
addEventListener("message", e => { log.push(e.data); if (/^hi/.test(e.data)) for (var k in fs) if (fs[k].contentWindow === e.source) e.source.postMessage(k, "*"); });
function frame(k, to, css) { var f = fs[k] = document.createElement("iframe"); f.style.cssText = css; f.onload = () => log.push("load " + k); f.src = "/in?" + k; to.append(f); }
frame("closed", a.attachShadow({ mode: "closed" }), "width:0;height:0;border:0;position:absolute;visibility:hidden");
var h = document.createElement("div"); frame("later", h.attachShadow({ mode: "open" }), "width:50px"); b.append(h);
frame("empty", c, "width:0;height:0");
</script>`,
	}}, "https://e.com/")
	const want = "back closed,back empty,back later,hi ?closed0,hi ?empty0,hi ?later50,load closed,load empty,load later"
	got := ""
	for i := 0; i < 80 && got != want; i++ {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		got = eval(t, z, `log.slice().sort().join()`)
	}
	for i := 0; i < 5; i++ { // (and no more: they aren't made again)
		eval(t, z, `document.body.append("x")`)
		z.Settle(testText, 800, 600, 20*time.Millisecond)
	}
	if got = eval(t, z, `log.sort().join()`); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got := eval(t, z, `length + " " + (window[0] === fs.empty.contentWindow)`); got != "1 true" {
		t.Error("window's frames:", got)
	}
}

// Events the engine's own scripts dispatch are the browser's (trusted);
// those a page dispatches aren't.
func TestEngineEventsTrusted(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><details id=d></details><script>
var log = {}, note = k => e => { log[k] = e.isTrusted; };
addEventListener("message", note("message")); postMessage(1, "*");
var m = new MessageChannel; m.port1.onmessage = note("port"); m.port2.postMessage(1);
d.ontoggle = note("toggle"); d.open = true;
document.body.animate([], 5).onfinish = note("finish");
var r = new FileReader; r.onload = note("reader"); r.readAsText(new Blob(["a"]));
var x = new EventTarget; x.addEventListener("own", note("own")); x.dispatchEvent(new Event("own"));
x.addEventListener("each", note("each")); [new Event("each")].forEach(x.dispatchEvent, x);
x.addEventListener("again", note("again")); r.addEventListener("load", e => setTimeout(() => { x.addEventListener("load", note("again")); x.dispatchEvent(e); }));
</script>`), "https://e.com/")
	const want = `again:false,each:false,finish:true,message:true,own:false,port:true,reader:true,toggle:true`
	got := ""
	for i := 0; i < 80 && got != want; i++ {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		got = eval(t, z, `Object.keys(log).sort().map(k => k + ":" + log[k]).join()`)
	}
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A script in a shadow tree runs when its host's inserted, and isn't
// document.currentScript.
func TestShadowScriptInserted(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><script>
var got = "", h = document.createElement("div"), s = document.createElement("script");
s.textContent = "got += document.currentScript";
h.attachShadow({ mode: "closed" }).append(s);
var before = got; document.body.append(h);
</script>`), "https://e.com/")
	waitJS(t, z, `got !== ""`)
	if got := eval(t, z, `before + "|" + got`); got != "|null" {
		t.Error(got)
	}
}
