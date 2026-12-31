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
	for end := time.Now().Add(60 * time.Second); eval(t, z, `String(out.done)`) != "1" && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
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

// What a page's scripts write while it's parsed goes in as if it were in
// its source: half a tag goes on in the next write, or in the page.
func TestWriteWhileParsing(t *testing.T) {
	const S = "<script>"
	for _, c := range []struct{ name, page, want string }{
		{"half a tag, then half", S + `document.write("<i id="); document.write("'test'>Fil"); log.push(document.getElementById('test').textContent)</script>ler`, `<i id="test">Filler</i>|Fil`},
		{"half a tag, then the page", `<p>a</p>` + S + `document.write("<i")</script> title=x>b</i><b>c</b>`, `<p>a</p><i title="x">b</i><b>c</b>|`},
		{"an element left open", `<p>a</p>` + S + `document.write("<div class=w>")</script><p>b</p>` + S + `log.push(document.querySelector('.w').children.length); document.write("</div>")</script><p>c</p>`, `<p>a</p><div class="w"><p>b</p></div><p>c</p>|2`},
		{"half a reference", `<p>` + S + `document.write("x&not")</script>in;y`, `<p>x∉y</p>|`},
		{"a character at a time", `<p>a</p>` + S + `for (const c of "<textarea><b>") document.write(c)</script></b></textarea>d`, `<p>a</p><textarea>&lt;b&gt;&lt;/b&gt;</textarea>d|`},
		{"files, in order", `<p>a</p>` + S + `document.write("<script src=/1.js></scr" + "ipt><i>i</i><script>log.push('in ' + document.querySelectorAll('i,u').length)</scr" + "ipt>"); log.push(document.querySelectorAll('i').length)</script>` + S + `log.push('next')</script><script src=/2.js></script><p>z</p>`,
			`<p>a</p><u>1</u><i>i</i><p>z</p>|0,one,in 2,next,two`},
		{"a file after half a tag", `<p>a</p>` + S + `document.write("<b")</script>><script src=/2.js></script>x</b><script src=/2.js></script>`, `<p>a</p><b>x</b>|two,two`},
		{"a script gone from the page", S + `document.currentScript.remove(); document.write("<b>w</b>")</script><i>i</i>`, `<b>w</b><i>i</i>|`},
		{"at the end", `<p>a</p>` + S + `document.write("<b>w")</script>`, `<p>a</p><b>w</b>|`},
		{"nested", S + `document.write("<script>document.write('<i>1</i><script src=/1.js></scr'+'ipt><i>2</i>'); document.write('<i>3</i>')</scr" + "ipt><i>4</i>"); document.write("<i>5</i>")</script><i>6</i>`,
			`<i>1</i><u>1</u><i>2</i><i>3</i><i>4</i><i>5</i><i>6</i>|one`},
	} {
		s := &site{pages: map[string]string{"https://e.com/": `<!doctype html><script>var log = []</script><body>` + c.page,
			"https://e.com/1.js": `log.push('one'); document.write('<u>1</u>')`, "https://e.com/2.js": `log.push('two')`}}
		z := scripted(t, s, "https://e.com/")
		waitJS(t, z, `document.readyState == 'complete'`)
		if got := eval(t, z, `document.querySelectorAll('script').forEach(x => x.remove()); document.body.innerHTML + '|' + log`); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
		s.mu.Lock()
		n := 0
		for _, r := range s.asked {
			if r.URL.Path == "/2.js" {
				n++
			}
		}
		s.mu.Unlock()
		if n > strings.Count(c.page, "/2.js") {
			t.Errorf("%s: asked for 2.js %d times", c.name, n)
		}
	}
}

// A document another window's script opens has that one's URL, and isn't
// left for where it was going.
func TestDocumentOpenStays(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/late":    `<!doctype html><p>late`,
		"https://a.com/x/other": `<!doctype html><p>other<script>function own() { document.write("<b>o</b>"); document.close() }</script>`,
		"https://a.com/refresh": `<!doctype html><meta http-equiv=refresh content="0.2;url=/late"><p>r`,
		"https://a.com/": `<!doctype html><body><script>
var out = {};
var T = ms => new Promise(r => setTimeout(r, ms));
var fr = a => { const f = document.createElement("iframe"); Object.assign(f, a || {}); document.body.append(f); return f };
var load = f => new Promise(r => f.onload = () => { f.onload = null; r() });
var at = u => u.replace(location.origin, "");
var put = f => { f.contentDocument.open(); f.contentDocument.write("<a href=rel>w</a>"); f.contentDocument.close() };
var show = f => { const d = f.contentDocument, a = d.querySelector("a"); return d.body.textContent.trim().slice(0, 5) + "|" + at(d.URL) + "|" + at(f.contentWindow.location.href) + "|" + (a ? at(a.href) : "") };
(async () => {
 location.hash = "h";
 let f = fr(); put(f); out.blank = show(f);
 f = fr({ src: "/x/other" }); await load(f); put(f); out.page = show(f);
 f = fr({ src: "/x/other" }); await load(f); f.contentWindow.eval("setTimeout(own, 1)"); await T(100); out.own = show(f);
 f = fr({ src: "/late" }); put(f); await T(400); out.coming = show(f);
 f = fr({ src: "/x/other" }); await load(f); f.contentWindow.location.href = "/late"; put(f); await T(400); out.going = show(f);
 f.src = "/late"; await load(f); await T(50); out.after = show(f);
 f = fr({ src: "/refresh" }); await load(f); put(f); await T(600); out.refresh = show(f);
 f = fr({ src: "/late" }); put(f); f.src = "/late"; await load(f); out.again = show(f);
 f.src = "/late"; let n = 0; f.onload = () => n++; for (let i = 0; i < 100 && !n; i++) await T(50); await T(100); out.same = String(n);
 f = fr({ src: "javascript:'FAIL'" }); put(f); await T(100); out.js = show(f) + f.contentDocument.readyState;
 f = fr(); let d = f.contentDocument; f.remove(); d.open(); out.gone = d.URL;
 out.done = 1;
})();
</script>`,
	})
	for end := time.Now().Add(60 * time.Second); eval(t, z, `String(out.done)`) != "1" && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
	}
	for k, want := range map[string]string{
		"again":   "late|/late|/late|",
		"same":    "1",
		"js":      "w|/|/|/relcomplete",
		"gone":    "about:blank",
		"blank":   "w|/|/|/rel",
		"page":    "w|/|/|/rel",
		"own":     "o|/x/other|/x/other|",
		"coming":  "w|/|/|/rel",
		"going":   "w|/|/|/rel",
		"after":   "late|/late|/late|",
		"refresh": "w|/|/|/rel",
	} {
		if got := eval(t, z, `String(out.`+k+`)`); got != want {
			t.Errorf("%s: got %s, want %s", k, got, want)
		}
	}
}
