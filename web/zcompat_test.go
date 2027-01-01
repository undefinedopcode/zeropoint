package web

import (
	"testing"
	"time"
)

// Compression streams both ways in each format; fetchPriority; the
// performance timeline's observers and entry types; paint entries once
// the page is laid out; and DataTransfer as pages make and fill one.
func TestCompatAPIs(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0"><h1 id=h style="height:200px">Hello</h1><script>
var log = [], done = 0;
async function round(f) {
  var cs = new CompressionStream(f), w = cs.writable.getWriter();
  w.write(new TextEncoder().encode("hello hello hello")); w.close();
  var z = new Uint8Array(await new Response(cs.readable).arrayBuffer());
  var ds = new DecompressionStream(f), w2 = ds.writable.getWriter();
  w2.write(z.slice(0, 3)); w2.write(z.slice(3)); w2.close();
  return f + ":" + await new Response(ds.readable).text();
}
Promise.all(["gzip", "deflate", "deflate-raw", "brotli"].map(round)).then(function (r) { log.push(r.join(",")); done++; });
var bad = new DecompressionStream("gzip"), bw = bad.writable.getWriter();
bw.write(new Uint8Array([1, 2, 3])).catch(function () {}); bw.close().catch(function () {});
new Response(bad.readable).arrayBuffer().catch(function (e) { log.push("bad:" + e.name); done++; });
var po = new PerformanceObserver(function (list, o, opts) { log.push("po:" + list.getEntries().map(function (e) { return e.entryType + "/" + e.name; }).join(";")); done++; });
po.observe({type: "mark", buffered: true});
var paints = [];
new PerformanceObserver(function (list) { list.getEntries().forEach(function (e) { paints.push(e.name); }); }).observe({type: "paint"});
var lcp = [];
new PerformanceObserver(function (list) { list.getEntries().forEach(function (e) { lcp.push(e.element && e.element.id); }); }).observe({type: "largest-contentful-paint", buffered: true});
performance.mark("m1");
</script>`), "https://e.com/")
	for i := 0; i < 10; i++ {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
	}
	waitJS(t, z, `done === 3`)
	got := eval(t, z, `function threw(f) { try { f(); return "none"; } catch (e) { return e.name; } }
var s = document.createElement("script"), out = [log.sort().join(" | ")];
out.push(s.fetchPriority); s.fetchPriority = "HIGH"; out.push(s.fetchPriority, s.getAttribute("fetchpriority")); s.setAttribute("fetchpriority", "x"); out.push(s.fetchPriority);
out.push(threw(function () { new CompressionStream("zip"); }), threw(function () { new DecompressionStream(); }));
out.push(PerformanceObserver.supportedEntryTypes.filter(function (t) { return /^(l.*paint|mark|measure|navigation|paint)$/.test(t); }).join(","), threw(function () { po.observe({}); }), threw(function () { po.observe({entryTypes: ["mark"]}); }));
performance.mark("m2"); out.push(po.takeRecords().map(function (e) { return e.name; }).join(","));
out.push(paints.join(","), performance.getEntriesByType("paint").length, lcp.join(","));
var dt = new DataTransfer(); dt.setData("text", "a"); dt.setData("URL", "# c\nhttps://x.test/\nhttps://y.test/"); dt.items.add(new File(["f"], "f.txt", {type: "text/plain"}));
out.push(dt.types.join(","), dt.getData("text/plain"), dt.getData("url"), dt.items.length, dt.files.length, dt.files[0].name, dt.items[2].kind);
dt.clearData(); out.push(dt.types.join(","), dt.files.length, threw(function () { dt.items.add("x", "a/b"); dt.items.add("y", "A/B"); }));
dt.dropEffect = "bogus"; dt.effectAllowed = "copyMove"; out.push(dt.dropEffect, dt.effectAllowed);
JSON.stringify(out)`)
	want := `["bad:TypeError | gzip:hello hello hello,deflate:hello hello hello,deflate-raw:hello hello hello,brotli:hello hello hello | po:mark/m1",` +
		`"auto","high","HIGH","auto","TypeError","TypeError",` +
		`"largest-contentful-paint,mark,measure,navigation,paint","TypeError","InvalidModificationError","m2",` +
		`"first-paint,first-contentful-paint",2,"h",` +
		`"text/plain,text/uri-list,Files","a","https://x.test/",3,1,"f.txt","file",` +
		`"Files",1,"NotSupportedError","none","copyMove"]`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Paint Timing's look at the page is the engine's: a page that has
// replaced what it might go by isn't asked, and the biggest thing in view
// is found among the hidden, the clear and what's out of view.
func TestContentful(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0"><script>
Element.prototype.getBoundingClientRect = function () { window.asked = 1; return {}; };
window.getComputedStyle = function () { window.asked = 1; return {}; };
var lcp = [];
new PerformanceObserver(function (l) { l.getEntries().forEach(function (e) { lcp.push(e.element.id + ":" + e.size); }); }).observe({type: "largest-contentful-paint", buffered: true});
</script>
<div style="opacity:0"><p id=clear style="height:300px">clear</p></div>
<p id=hidden style="visibility:hidden;height:300px">hidden</p>
<div style="height:90px;width:400px;margin:0" id=empty></div>
<p id=small style="margin:0;width:100px;height:20px">small</p>
<p id=big style="margin:0;width:200px;height:30px">bigger than the rest</p>
<p id=below style="margin-top:900px;height:400px">below</p>`), "https://e.com/")
	for i := 0; i < 6; i++ {
		z.Settle(testText, 800, 1000, 50*time.Millisecond)
	}
	waitJS(t, z, `lcp.length > 0`)
	if got := eval(t, z, `lcp.join().split(":")[0] + " " + performance.getEntriesByName("first-contentful-paint").length + " " + window.asked`); got != "big 1 undefined" {
		t.Errorf("got %s", got)
	}
}
