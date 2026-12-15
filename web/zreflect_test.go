package web

import "testing"

// Reflected attributes as HTML has them, a kind at a time: strings (null
// as "null", or as "" for the legacy colors), nullable ARIA strings, URLs,
// booleans, enumerations (ASCII case only, aliases, missing and invalid
// defaults, nullable), the integer kinds with their ranges and errors,
// clamped spans, doubles, a meter's ordered numbers, token lists, a
// document's colors and dir, and a form button's URL (the document's).
func TestReflection(t *testing.T) {
	s := &site{pages: map[string]string{"https://i.test/d/": `<!doctype html><body text=red><p>x`}}
	z := scripted(t, s, "https://i.test/d/")
	got := eval(t, z, `var out = [];
function threw(f) { try { f(); return "none"; } catch (e) { return e.name; } }
function at(tag, prop, attr, v) { var x = document.createElement(tag); if (v !== undefined) x.setAttribute(attr, v); return x[prop]; }
function set(tag, prop, attr, v) { var x = document.createElement(tag); x[prop] = v; return x.getAttribute(attr); }
out.push(set("a", "rel", "rel", null), set("td", "bgColor", "bgcolor", null));
var d = document.createElement("div"); out.push(d.ariaLabel, d.role); d.ariaLabel = "L"; out.push(d.getAttribute("aria-label")); d.ariaLabel = undefined; out.push(d.hasAttribute("aria-label"));
out.push(at("q", "cite", "cite", "c"), at("q", "cite", "cite"), at("track", "default", "default", ""));
out.push(at("div", "dir", "dir", "RTL"), at("div", "dir", "dir", "x"), at("track", "kind", "kind"), at("track", "kind", "kind", "x"),
  at("track", "kind", "kind", "Kaptions"), at("img", "crossOrigin", "crossorigin"), at("img", "crossOrigin", "crossorigin", ""),
  at("img", "crossOrigin", "crossorigin", "x"), at("input", "type", "type", "DATE"), at("a", "referrerPolicy", "referrerpolicy", "x"));
var i = document.createElement("img"); i.crossOrigin = "x"; i.crossOrigin = null; out.push(i.hasAttribute("crossorigin"));
out.push(at("li", "value", "value", " +12x"), at("li", "value", "value", "3000000000"), at("ol", "start", "start"),
  at("input", "maxLength", "maxlength", "-1"), threw(function () { document.createElement("input").maxLength = -1; }),
  at("img", "hspace", "hspace", "-0"), set("img", "hspace", "hspace", 2147483648), set("img", "hspace", "hspace", -1),
  at("input", "size", "size", "0"), threw(function () { document.createElement("input").size = 0; }),
  set("textarea", "cols", "cols", 0), at("textarea", "rows", "rows", "x"),
  at("td", "colSpan", "colspan", "0"), at("td", "colSpan", "colspan", "5000"), at("td", "rowSpan", "rowspan", "0"));
out.push(at("progress", "max", "max", "-1"), at("progress", "max", "max", " 2.5e1x"), set("progress", "max", "max", 0),
  set("progress", "max", "max", 0.1 + 0.2), threw(function () { document.createElement("progress").max = NaN; }));
var m = document.createElement("meter"); m.setAttribute("min", "5"); m.setAttribute("max", "1"); m.setAttribute("value", "9");
out.push(m.min, m.max, m.value, m.optimum);
var o = document.createElement("output"); o.htmlFor.add("a"); out.push(o.getAttribute("for"), o.htmlFor === o.htmlFor);
document.fgColor = "blue"; out.push(document.body.getAttribute("text"), document.dir); document.dir = "rtl"; out.push(document.documentElement.dir);
out.push(document.createElement("marquee") instanceof HTMLMarqueeElement, at("marquee", "scrollAmount", "scrollamount"));
out.push(at("progress", "max", "max", "1.e2"), at("button", "formAction", "formaction"), set("button", "value", "value", null), set("img", "width", "width", "-0"));
JSON.stringify(out)`)
	want := `["null","",null,null,"L",false,"https://i.test/d/c","",true,` +
		`"rtl","","subtitles","metadata","metadata",null,"anonymous","anonymous","date","",false,` +
		`12,0,1,-1,"IndexSizeError",0,"0","0",20,"IndexSizeError","20",2,1,1000,0,` +
		`1,25,null,"0.30000000000000004","TypeError",5,5,5,5,"a",true,"blue","","rtl",true,6,` +
		`100,"https://i.test/d/","null","0"]`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Reflected attributes are their interfaces' own, not every element's: a
// div or a custom element has no src, data or disabled (template
// sanitizers ask `"data" in el` of an uncustomized element to decide
// whether a custom element's data binding is a URL).
func TestReflectionNotOnHTMLElement(t *testing.T) {
	s := &site{pages: map[string]string{"https://r.test/": `<!doctype html><p>x`}}
	z := scripted(t, s, "https://r.test/")
	got := eval(t, z, `customElements.define("x-y", class extends HTMLElement {});
var out = [], div = document.createElement("div"), xy = document.createElement("x-y"), u = document.createElement("polyunknown");
["data", "src", "href", "name", "disabled", "open", "label", "action", "method", "defaultChecked", "async", "poster",
  "value", "type", "checked", "form", "submit", "text", "content", "width", "close", "protocol", "rows", "assignedNodes", "msMatchesSelector"].forEach(function (k) {
  if (k in div || k in xy || k in u) out.push(k);
});
var o = document.createElement("object"); o.setAttribute("data", "/d");
var s = document.createElement("script"), f = document.createElement("form"), i = document.createElement("input");
f.setAttribute("action", "/go"); f.setAttribute("method", "POST"); i.setAttribute("checked", "");
out.push("|", o.data, "async" in s && s.async, f.action, f.method, i.defaultChecked, "src" in document.createElement("video"),
  i.type, "value" in i && "form" in i, typeof f.submit, document.createElement("video").currentSrc === "", "close" in document.createElement("dialog"));
out.join(" ")`)
	if got != "| https://r.test/d true https://r.test/go post true true text true function true true" {
		t.Errorf("got %s", got)
	}
}
