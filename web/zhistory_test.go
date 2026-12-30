package web

import "testing"

// Session history within a document, as HTML has it: a fragment set on
// location changes the URL at once (popstate, then hashchange a task
// later); pushState and replaceState keep their state, take URLs the
// document's URL can be rewritten to, and an empty URL keeps the
// fragment; traversing back to one of the document's own entries stays
// in it and gives the entry's state. Location is unforgeable, the Origin
// interface compares origins and sites, and the window has its bars.
func TestSessionHistoryAndOrigin(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><p>x`), "https://e.com/")
	got := eval(t, z, `function threw(f) { try { f(); return "none"; } catch (e) { return e.name; } }
var out = [], ev = [];
addEventListener("popstate", function (e) { ev.push("pop:" + JSON.stringify(e.state) + ":" + location.href); });
addEventListener("hashchange", function (e) { ev.push("hash:" + e.oldURL + ">" + e.newURL); });
location.hash = "test"; out.push(location.hash, history.length, ev.length);
history.pushState({a: 1}, "", ""); out.push(location.href, history.length, JSON.stringify(history.state));
history.pushState({b: 2}, "", "/b?q"); out.push(location.href, history.length);
out.push(threw(function () { history.pushState(null, "", "https://x.test/"); }), threw(function () { history.pushState(null, "", "http://a b/"); }));
history.scrollRestoration = "bogus"; out.push(history.scrollRestoration);
out.push(threw(function () { location.toString.call(5); }), Object.getOwnPropertyDescriptor(location, "href").configurable,
  location.valueOf === Object.prototype.valueOf, threw(function () { Object.preventExtensions(location); }),
  threw(function () { Object.setPrototypeOf(location, {}); }), Reflect.setPrototypeOf(location, Location.prototype),
  document.location === location, location.ancestorOrigins.length, location.ancestorOrigins instanceof DOMStringList);
var a = Origin.from("https://a.example"), aa = Origin.from("https://a.a.example"), o = new Origin();
out.push(a.opaque, a.isSameSite(aa), a.isSameOrigin(aa), a.isSameSite(Origin.from("http://a.example")), o.opaque, o.isSameOrigin(o),
  o.isSameOrigin(new Origin()), Origin.from("data:text/plain,x").opaque, threw(function () { Origin.from(""); }), threw(function () { Origin.from(location); }),
  Origin.from(window).isSameOrigin(Origin.from("https://e.com")), threw(function () { Origin.from(new MessageEvent("message", {origin: "https://e.com"})); }));
out.push(locationbar !== menubar, toolbar.visible, Object.prototype.toString.call(statusbar));
history.back();
JSON.stringify(out)`)
	want := `["#test",2,1,"https://e.com/#test",3,"{\"a\":1}","https://e.com/b?q",4,"SecurityError","SecurityError","auto",` +
		`"TypeError",false,true,"TypeError","TypeError",true,true,0,true,` +
		`false,true,false,false,true,true,false,true,"TypeError","TypeError",true,"TypeError",` +
		`true,true,"[object BarProp]"]`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	waitJS(t, z, `ev.length >= 3`)
	if got := eval(t, z, `JSON.stringify([ev, location.href, history.state])`); got != `[["pop:null:https://e.com/#test","hash:https://e.com/>https://e.com/#test",`+
		`"pop:{\"a\":1}:https://e.com/#test","hash:https://e.com/b?q>https://e.com/#test"],"https://e.com/#test",{"a":1}]` {
		t.Errorf("after back: %s", got)
	}
}
