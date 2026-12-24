package web

import (
	"testing"
	"time"
)

// MutationObserver: what it records, how it merges a call's changes,
// its options, and when it delivers.
func TestMutationObserver(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><div id=root></div><script>
// fresh is a new subtree to observe: <div><p id=a>x</p><p id=b>y</p></div>
function fresh() {
  var d = document.createElement("div");
  d.innerHTML = "<p id=a>x</p><p id=b>y</p>";
  document.getElementById("root").appendChild(d);
  return d;
}
// rec summarises a record.
function rec(r) {
  var s = r.type + ":" + (r.target.id || r.target.nodeName);
  if (r.type == "childList") s += " +" + Array.from(r.addedNodes).map(function (n) { return n.id || n.nodeName; }).join("") +
    " -" + Array.from(r.removedNodes).map(function (n) { return n.id || n.nodeName; }).join("") +
    " " + (r.previousSibling ? r.previousSibling.id || r.previousSibling.nodeName : "null") +
    "/" + (r.nextSibling ? r.nextSibling.id || r.nextSibling.nodeName : "null");
  if (r.type == "attributes") s += " " + r.attributeName;
  return s + (r.oldValue === null ? "" : " old=" + r.oldValue);
}
var out = [];
function watch(n, opts) {
  var mo = new MutationObserver(function (rs, o) { out.push(rs.map(rec).join(" | ") + (o === mo && this === mo ? "" : " BAD")); });
  mo.observe(n, opts);
  return mo;
}
</script>`), "https://e.com/")
	for _, c := range []struct{ setup, want string }{
		// Delivered after the script, as a microtask, not as it happens.
		{`var d = fresh(); watch(d, {childList: true}); var e = document.createElement("i"); e.id = "c"; d.appendChild(e); out.push("sync:" + out.length);`,
			"sync:0;childList:DIV +c - b/null"},
		{`var d = fresh(); watch(d, {childList: true}); d.insertBefore(document.createElement("i"), d.firstChild); d.lastChild.remove();`,
			"childList:DIV +I - null/a | childList:DIV + -b a/null"},
		// One call, one record: innerHTML, textContent, a fragment.
		{`var d = fresh(); watch(d, {childList: true}); d.innerHTML = "<b id=x></b><b id=y></b>";`, "childList:DIV +xy -ab null/null"},
		{`var d = fresh(); watch(d, {childList: true}); d.textContent = "";`, "childList:DIV + -ab null/null"},
		{`var d = fresh(); watch(d, {childList: true}); var f = document.createDocumentFragment(); f.appendChild(document.createElement("i")); f.appendChild(document.createElement("u")); d.appendChild(f);`,
			"childList:DIV +IU - b/null"},
		// Two calls, two records.
		{`var d = fresh(); watch(d, {childList: true}); d.appendChild(document.createElement("i")); d.appendChild(document.createElement("u"));`,
			"childList:DIV +I - b/null | childList:DIV +U - I/null"},
		// Attributes: old values, filters, subtree.
		{`var d = fresh(); watch(d, {attributes: true, attributeOldValue: true}); d.setAttribute("x", "1"); d.setAttribute("x", "2"); d.removeAttribute("x"); d.className = "k";`,
			"attributes:DIV x | attributes:DIV x old=1 | attributes:DIV x old=2 | attributes:DIV class"},
		{`var d = fresh(); watch(d, {attributeFilter: ["y"], subtree: true}); d.setAttribute("x", "1"); d.firstChild.setAttribute("y", "1");`, "attributes:a y"},
		{`var d = fresh(); watch(d, {attributes: true}); d.firstChild.setAttribute("y", "1"); out.push("none");`, "none"},
		// Character data.
		{`var d = fresh(); watch(d, {characterData: true, characterDataOldValue: true, subtree: true}); d.firstChild.firstChild.data = "z"; d.firstChild.firstChild.appendData("!");`,
			"characterData:#text old=x | characterData:#text old=z"},
		// Two observers: in the order they were made.
		{`var d = fresh(); watch(d, {attributes: true}); var m2 = new MutationObserver(function (rs) { out.push("second") }); m2.observe(d, {attributes: true}); d.id = "q";`,
			"attributes:q id;second"},
		// takeRecords and disconnect.
		{`var d = fresh(); var m = watch(d, {attributes: true}); d.id = "t"; out.push(m.takeRecords().map(rec).join()); d.id = "u"; m.disconnect(); d.id = "v";`,
			"attributes:t id"},
		// A node taken out of a watched subtree is watched until delivery.
		{`var d = fresh(); watch(d, {attributes: true, subtree: true}); var a = d.firstChild; a.remove(); a.setAttribute("late", "1");`, "attributes:a late"},
		{`var d = fresh(); var m = watch(d, {attributes: true, subtree: true}); var a = d.firstChild; a.remove(); Promise.resolve().then(function () { a.setAttribute("later", "1"); Promise.resolve().then(function () { out.push(String(m.takeRecords().length)); }); });`,
			"0"},
		// Observing again replaces the options.
		{`var d = fresh(); var m = watch(d, {attributes: true}); m.observe(d, {childList: true}); d.id = "r"; d.appendChild(document.createElement("i"));`,
			"childList:r +I - b/null"},
	} {
		eval(t, z, `out = []; document.getElementById("root").textContent = "";`)
		eval(t, z, c.setup)
		if got := eval(t, z, `out.join(";")`); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.setup, got, c.want)
		}
	}
	for js, want := range map[string]string{
		`var m = new MutationObserver(function () {}); [String(m), typeof MutationRecord, Object.keys(m).length, WebKitMutationObserver === MutationObserver].join()`:                                                                                                                                                                                                                                                                                               "[object MutationObserver],function,0,true",
		`var r = []; var m = new MutationObserver(function () {}); m.observe(document.body, {childList: true}); document.body.appendChild(document.createElement("i")); var x = m.takeRecords()[0]; document.body.lastChild.remove(); [x instanceof MutationRecord, x.addedNodes === x.addedNodes, x.addedNodes instanceof NodeList, x.attributeName, x.oldValue, x.attributeNamespace].join()`:                                                                     "true,true,true,,,",
		`var m = new MutationObserver(function () {}), e = []; [undefined, {}, {attributes: false, attributeOldValue: true}, {characterData: false, characterDataOldValue: true}, {attributes: false, attributeFilter: []}].forEach(function (o) { try { m.observe(document.body, o) } catch (x) { e.push(x.name) } }); try { m.observe({}, {childList: true}) } catch (x) { e.push(x.name) } try { new MutationObserver() } catch (x) { e.push(x.name) } e.join()`: "TypeError,TypeError,TypeError,TypeError,TypeError,TypeError,TypeError",
	} {
		if got := eval(t, z, js); got != want {
			t.Errorf("%s\n got %s\nwant %s", js, got, want)
		}
	}
	// A change from the engine's side, outside any script, is delivered
	// too (as a task).
	eval(t, z, `out = []; watch(document.getElementById("root"), {attributes: true});`)
	z.cur.dom.ByID("root").SetAttr("data-engine", "1")
	for range 3 {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
	}
	if got := eval(t, z, `out.join(";")`); got != "attributes:root data-engine" {
		t.Errorf("engine change: got %q", got)
	}
}

// A message (MessageChannel, postMessage) or a setTimeout(0) is a task
// queued at once: a chain of them runs within one frame's budget, as
// React's scheduler needs (each step had waited for a frame); timers till
// they're five deep, when each waits 4 ms.
func TestScriptMessageTasksSameFrame(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	for _, c := range []struct{ name, want, js string }{
		{"MessageChannel", "20", `var ch = new MessageChannel(); ch.port1.onmessage = function () { if (++n < 20) ch.port2.postMessage(0); }; ch.port2.postMessage(0);`},
		{"postMessage", "20", `window.onmessage = function () { if (++n < 20) window.postMessage(0, "*"); }; window.postMessage(0, "*");`},
		{"setTimeout", "5", `(function f() { setTimeout(function () { if (++n < 20) f(); }, 0); })();`},
	} {
		eval(t, z, `var n = 0; window.onmessage = null; `+c.js)
		z.js.pump(false)
		if got := eval(t, z, `n`); got != c.want {
			t.Errorf("%s: %s of 20 ran in one pump, not %s", c.name, got, c.want)
		}
	}
}
