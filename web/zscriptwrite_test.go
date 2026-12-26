package web

import (
	"strings"
	"testing"
	"time"
)

// What Chrome makes of documents scripts write in: a late write empties
// the page it's in, and scripts that are written run where they are, and
// write in after themselves. (Recorded from Chrome.)
func TestDocumentWrite(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/w.js":   `document.write('<u>w.js</u>'); parent.log.push('w ran');`,
		"https://a.com/cb.js":  `setTimeout(() => { document.write('<u>cb</u>'); document.close() }, 20)`,
		"https://a.com/late":   `<!doctype html><p>late<script>setTimeout(()=>{document.write('<b>replaced</b>');document.close()},50)</script>`,
		"https://a.com/nested": `x`,
		"https://a.com/": `<!doctype html><body><script>
var log = [], out = {}, all = [];
var fr = (a) => { const f = document.createElement("iframe"); Object.assign(f, a || {}); document.body.append(f); return f };
var T = ms => new Promise(r => setTimeout(r, ms));
var U = async c => { for (let i = 0; i < 500 && !c(); i++) await T(10) };
var has = (f, sel) => () => f.contentDocument.querySelector(sel);
var done = f => U(() => f.contentDocument.readyState == "complete");
var show = f => f.contentDocument.body.innerHTML + "|" + f.contentDocument.readyState + "|" + log.splice(0);
var S = "script>";
var tests = {
 own: async f => { f.contentWindow.eval("setTimeout(()=>{document.write('<p>own</p>')},10)"); await U(has(f, 'p')); f.contentDocument.write("<i>more</i>"); },
 again: async f => { f.contentDocument.write("<b>1</b>"); f.contentDocument.close(); f.contentDocument.write("<b>2</b>"); f.contentDocument.close(); await T(60); },
 inline: async f => { const d = f.contentDocument; d.open(); d.write("<div>a</div><" + S + "document.write('<u>in</u>');parent.log.push(document.querySelectorAll('div').length)</" + S + "<div>b</div>"); d.close(); await T(60); },
 split: async f => { const d = f.contentDocument; d.write("<" + S + "parent.log.push('r"); d.write("an')</scr"); d.write("ipt><b>b</b>"); d.close(); await T(60); },
 external: async f => { const d = f.contentDocument; d.write("<div>a</div><script src=/w.js></" + S + "<div>b</div>"); log.push(d.querySelectorAll("div").length); d.close(); await done(f); },
 nested: async f => { const d = f.contentDocument; d.write("<" + S + "document.write('<script src=/w.js></scr'+'ipt><i>1</i>');document.write('<i>2</i>');document.close()</" + S + "<div>b</div>"); d.close(); await done(f); },
 domext: async f => { const s = f.contentDocument.createElement("script"); s.src = "/w.js"; f.contentDocument.body.append(s); await U(() => log.length); await T(20); },
 dominline: async f => { const s = f.contentDocument.createElement("script"); s.textContent = "document.write('<u>x</u>')"; f.contentDocument.body.append(s); await T(20); },
 timer: async f => { const s = f.contentDocument.createElement("script"); s.src = "/cb.js"; f.contentDocument.body.append(s); await U(has(f, 'u')); await done(f); },
 load: async f => { f.onload = () => log.push("frame"); f.contentWindow.eval("setTimeout(()=>{document.write('<p>x</p>');onload=()=>parent.log.push('window');document.addEventListener('DOMContentLoaded',()=>parent.log.push('dcl'));document.close()},10)"); await U(() => log.length == 3); },
 printed: async f => { f.contentWindow.eval("addEventListener('load',()=>parent.log.push('old'))"); f.contentDocument.write("<!doctype html>"); log.push(f.contentDocument.childNodes.length); f.contentDocument.write("<body onload='parent.log.push(document.compatMode)'>hi"); f.contentDocument.close(); await done(f); await T(20); },
 unended: async f => { f.contentDocument.write("<p>x</p><" + S + "parent.log.push('no')"); f.contentDocument.close(); await T(60); },
};
(async () => {
 await T(50);
 for (const k in tests) { const f = fr(); await tests[k](f); out[k] = show(f); }
 let f = fr({ srcdoc: "<" + S + "var g=5;addEventListener('message',()=>parent.log.push('msg'));setTimeout(()=>{document.write('<b>'+g+'</b>')},50)</" + S });
 await U(has(f, "b")); f.contentWindow.postMessage("a", "*"); await T(50); out.globals = show(f) + "|" + f.contentWindow.g + "|" + f.contentDocument.URL;
 f = fr({ src: "/late" }); await U(has(f, "b")); await done(f); out.page = show(f) + "|" + f.contentDocument.URL;
 out.done = 1;
})();
</script>`,
	})
	for end := time.Now().Add(20 * time.Second); eval(t, z, `String(out.done)`) != "1" && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
	}
	for k, want := range map[string]string{
		"own":       "<p>own</p><i>more</i>|loading|",
		"again":     "<b>2</b>|complete|",
		"inline":    "<div>a</div><script>document.write('<u>in</u>');parent.log.push(document.querySelectorAll('div').length)</script><u>in</u><div>b</div>|complete|1",
		"split":     "<b>b</b>|complete|ran",
		"external":  `<div>a</div><script src="/w.js"></script><u>w.js</u><div>b</div>|complete|1,w ran`,
		"nested":    `<u>w.js</u><i>1</i><i>2</i><div>b</div>|complete|w ran`,
		"domext":    `<script src="/w.js"></script>|complete|w ran`,
		"dominline": "<u>x</u>|loading|",
		"timer":     "<u>cb</u>|complete|",
		"load":      "<p>x</p>|complete|dcl,window,frame",
		"printed":   "hi|complete|1,CSS1Compat",
		"unended":   "<p>x</p><script>parent.log.push('no')</script>|complete|",
		"globals":   "<b>5</b>|loading||5|about:srcdoc",
		"page":      "<b>replaced</b>|complete||https://a.com/late",
	} {
		if got := eval(t, z, `String(out.`+k+`)`); got != want {
			t.Errorf("%s:\n got %s\nwant %s", k, got, want)
		}
	}
}

// A popup its opener writes in (a page to print) shows it, its scripts
// running; and a page writing in itself late is replaced.
func TestPopupWrite(t *testing.T) {
	s := &site{pages: map[string]string{"https://p.test/": `<!doctype html><p>opener`}}
	z := scripted(t, s, "https://p.test/")
	eval(t, z, `var ran = []; var w = open("", "pop"); w.document.write("<title>Print</title><p id=x>hello<script>opener.ran.push(document.title); document.write('<b>in</b>')</`+`script>"); w.document.close();`)
	for i := 0; i < 10; i++ {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
	}
	if got := eval(t, z, `ran + "|" + w.document.getElementById("x").textContent.slice(0, 5) + "|" + w.document.querySelectorAll("b").length + w.document.readyState`); got != "Print|hello|1complete" {
		t.Errorf("popup: %s", got)
	}
	if len(z.popups) != 1 || z.popups[0].page == nil || !strings.Contains(z.popups[0].Status().Title, "Print") {
		t.Errorf("the popup doesn't show it: %d, %+v", len(z.popups), z.popups[0].Status())
	}
	eval(t, z, `setTimeout(() => { document.write("<title>New</title><p id=n>new"); document.close() }, 1)`)
	for i := 0; i < 5; i++ {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
	}
	if got := eval(t, z, `document.body.textContent + document.title + document.readyState`); got != "newNewcomplete" {
		t.Errorf("the page itself: %s", got)
	}
}
