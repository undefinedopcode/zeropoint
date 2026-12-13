package web

import (
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

func TestCustomElements(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>
x-greet:not(:defined) { display: none }
x-greet { display: block; color: rgb(0, 128, 0) }
</style><body>
<x-greet id=early name=Ann>early</x-greet>
<x-later id=later></x-later>
<button is=x-button id=btn>b</button>
<script>
var log = [];
class Greet extends HTMLElement {
  static get observedAttributes() { return ["name"]; }
  constructor() { super(); this.made = true; log.push("ctor:" + (this.id || "new")); }
  connectedCallback() { log.push("connected:" + this.id); this.textContent = "Hello " + this.getAttribute("name"); }
  disconnectedCallback() { log.push("disconnected:" + this.id); }
  attributeChangedCallback(n, o, v) { log.push("attr:" + this.id + ":" + n + ":" + o + ">" + v); }
  greet() { return "hi " + this.getAttribute("name"); }
}
customElements.define("x-greet", Greet);
class XButton extends HTMLButtonElement { constructor() { super(); this.fancy = true; } }
customElements.define("x-button", XButton, {extends: "button"});
var whenLater = "waiting";
customElements.whenDefined("x-later").then(c => { whenLater = c.name; });
</script>`), "https://e.com/")
	cases := []struct{ src, want string }{
		{`log.join(",")`, "ctor:early,attr:early:name:null>Ann,connected:early"},
		{`document.getElementById("early").greet()`, "hi Ann"},
		{`document.getElementById("early") instanceof Greet && document.getElementById("early") instanceof HTMLElement`, "true"},
		{`document.getElementById("early").textContent`, "Hello Ann"},
		{`document.getElementById("btn").fancy && document.getElementById("btn") instanceof HTMLButtonElement`, "true"},
		{`customElements.get("x-greet") === Greet && customElements.getName(Greet)`, "x-greet"},
		{`customElements.get("x-nope")`, "undefined"},
		{`document.querySelectorAll(":defined").length > 5 && document.querySelector("x-later:not(:defined)").id`, "later"},
		// Attributes: observed ones only.
		{`log = []; var g = document.getElementById("early"); g.setAttribute("name", "Bo"); g.setAttribute("other", "1"); g.removeAttribute("name"); log.join(",")`,
			"attr:early:name:Ann>Bo,attr:early:name:Bo>null"},
		// Moving: disconnected, connected.
		{`log = []; document.body.appendChild(g); log.join(",")`, "disconnected:early,connected:early"},
		{`log = []; g.remove(); log.join(",")`, "disconnected:early"},
		// createElement and new: constructed at once, connected when put in.
		{`log = []; var n = document.createElement("x-greet"); n.id = "made"; var m = new Greet(); log.join(",") + ":" + n.made + ":" + m.tagName`, "ctor:new,ctor:new:true:X-GREET"},
		{`log = []; document.body.append(n); log.join(",")`, "connected:made"},
		// innerHTML: upgraded when in the document.
		{`log = []; var d = document.createElement("div"); d.innerHTML = "<x-greet id=inner name=Cy></x-greet>"; var before = log.length; document.body.appendChild(d); before + ":" + log.join(",")`,
			"0:ctor:inner,attr:inner:name:null>Cy,connected:inner"},
		{`try { customElements.define("x-greet", class extends HTMLElement {}); "no" } catch (e) { String(e).includes("NotSupportedError") }`, "true"},
		{`try { customElements.define("nodash", class extends HTMLElement {}); "no" } catch (e) { String(e).includes("SyntaxError") }`, "true"},
		// As catalyst checks, to let a second define go.
		{`try { customElements.define("x-greet", class extends HTMLElement {}) } catch (e) { e instanceof DOMException && e.name === "NotSupportedError" }`, "true"},
		{`try { document.querySelector("[[") } catch (e) { e instanceof DOMException && e.name }`, "SyntaxError"},
		{`try { new HTMLElement(); "no" } catch (e) { e instanceof TypeError }`, "true"},
		// A constructor that throws: the element stays undefined.
		{`customElements.define("x-bad", class extends HTMLElement { constructor() { super(); throw new Error("boom"); } }); var b = document.createElement("div"); b.innerHTML = "<x-bad></x-bad>"; document.body.appendChild(b); b.firstChild.matches(":defined")`, "false"},
	}
	for _, c := range cases {
		if got := eval(t, z, c.src); got != c.want {
			t.Errorf("%s\n got %q\nwant %q", c.src, got, c.want)
		}
	}
	eval(t, z, `customElements.define("x-later", class XLater extends HTMLElement {})`)
	waitFor(t, z, `whenLater == "XLater"`)
	if c := strings.Join(z.Console(), "\n"); !strings.Contains(c, "boom") {
		t.Errorf("the throwing constructor isn't logged: %s", c)
	}
	// :defined restyles: the hidden-until-defined rule lets go.
	z.relayout()
	if s := style.Of(z.cur.dom.ByID("made")); s == nil || s.Display.Kind == style.DisplayNone {
		t.Errorf("x-greet still hidden: %v", s)
	}
}

// Without scripts, custom elements stay undefined (as in a browser with
// them off).
func TestUndefinedWithoutScripts(t *testing.T) {
	z := laidOut(t, `<!doctype html><style>x-a:not(:defined) { display: none }</style><x-a id=a>x</x-a><p id=p>p</p>`)
	if s := style.Of(z.cur.dom.ByID("a")); s == nil || s.Display.Kind != style.DisplayNone {
		t.Errorf("x-a shown: %v", s)
	}
}

func TestShadowAndSheets(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><x-host id=h>light</x-host><script>
var log = [];
customElements.define("x-inner", class extends HTMLElement { connectedCallback() { log.push("inner connected"); } });
customElements.define("x-host", class extends HTMLElement {
  connectedCallback() {
    if (!this.shadowRoot) {
      const r = this.attachShadow({mode: "open"});
      r.innerHTML = "<style>b{}</style><slot></slot><x-inner id=in></x-inner>";
      const s = new CSSStyleSheet(); s.replaceSync("a { color: red } @media (min-width: 1px) { b { c: d } }");
      r.adoptedStyleSheets = [s];
    }
  }
});
</script>`), "https://e.com/")
	cases := []struct{ src, want string }{
		{`log.join()`, "inner connected"},
		{`var h = document.getElementById("h"); h.shadowRoot.host === h && h.shadowRoot.mode`, "open"},
		{`h.shadowRoot.getElementById("in").isConnected && h.shadowRoot.getElementById("in").getRootNode() === h.shadowRoot`, "true"},
		{`h.shadowRoot instanceof ShadowRoot && h.shadowRoot instanceof DocumentFragment`, "true"},
		{`h.shadowRoot.querySelector("slot") !== null && h.shadowRoot.adoptedStyleSheets[0].cssRules.length`, "2"},
		{`try { h.attachShadow({mode: "open"}); "no" } catch (e) { String(e).includes("NotSupportedError") }`, "true"},
		{`var c = document.createElement("div"); c.attachShadow({mode: "closed"}); c.shadowRoot`, "null"},
		{`var i = h.attachInternals(); i.states.add("x"); i.states.has("x") && i.shadowRoot === h.shadowRoot`, "true"},
		{`typeof reportError + typeof document.adoptedStyleSheets`, "functionobject"},
		{`var s2 = new CSSStyleSheet(); s2.insertRule("p { x: y }"); s2.cssRules[0].selectorText`, "p"},
		{`customElements.define("html-self", HTMLElement); try { new HTMLElement(); "no throw" } catch (e) { e.name }`, "TypeError"},
	}
	for _, c := range cases {
		if got := eval(t, z, c.src); got != c.want {
			t.Errorf("%s\n got %q\nwant %q", c.src, got, c.want)
		}
	}
	// The host still shows its own content.
	z.relayout()
	if _, ok := z.page.Places()[z.cur.dom.ByID("h")]; !ok {
		t.Error("the host isn't laid out")
	}
}

// Subclasses of EventTarget and Event keep their own members (as stores
// built on them need).
func TestEventSubclasses(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><script>
class Changed extends Event { constructor(v) { super("changed"); this.v = v; } get doubled() { return this.v * 2; } }
class Store extends EventTarget {
  #state = 0;
  setState(v) { this.#state = v; this.dispatchEvent(new Changed(v)); }
  getState() { return this.#state; }
}
var s = new Store(), got = [];
s.addEventListener("changed", e => got.push(e.doubled + ":" + (e instanceof Changed) + ":" + (e instanceof Event)));
s.setState(4);
</script>`), "https://e.com/")
	if got := eval(t, z, `got.join() + "|" + s.getState() + "|" + (s instanceof Store) + "|" + (s instanceof EventTarget)`); got != "8:true:true|4|true|true" {
		t.Errorf("got %s", got)
	}
}

// "." under the i flag stays quick to compile and means what it did.
func TestRegExpDot(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><script>
var t0 = Date.now(), res = [];
for (var i = 0; i < 50; i++) new RegExp("^/(.+)$", "i");
var took = Date.now() - t0;
var re = new RegExp("^a.c[.]\\.$", "i");
res.push(re.test("AxC..") , re.test("a\nc.."), re.test("abcx."), re.source, String(re), re instanceof RegExp, re.constructor === RegExp);
res.push(RegExp("x.", "gi").exec("aXy")[0], RegExp(/q/) instanceof RegExp, new RegExp(".", "is").test("\n"), "ab".split(new RegExp(".", "i")).length);
class R2 extends RegExp {} ; res.push(new R2("a.", "i") instanceof R2, new R2("a.", "i").test("AB"));
</script>`), "https://e.com/")
	if got := eval(t, z, `res.join()`); got != `true,false,false,^a.c[.]\.$,/^a.c[.]\.$/i,true,true,Xy,true,true,3,true,true` {
		t.Errorf("got %s; console %q", got, z.Console())
	}
	if got := eval(t, z, `took < 200`); got != "true" {
		t.Errorf("50 compiles took %s ms", eval(t, z, `took`))
	}
}

// Custom properties keep their case, set from scripts and read back.
func TestCustomPropertyCase(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>#a { width: var(--boxSize, 99px); --Theme: red }</style><body><div id=a></div><script>
var a = document.getElementById("a");
a.style.setProperty("--boxSize", "24px");
</script>`), "https://e.com/")
	got := eval(t, z, `a.getAttribute("style") + "|" + a.style.getPropertyValue("--boxSize") + "|" + a.style.getPropertyValue("--boxsize") + "|" +
		getComputedStyle(a).width + "|" + getComputedStyle(a).getPropertyValue("--Theme") + "|" + getComputedStyle(a).getPropertyValue("--theme")`)
	if got != "--boxSize: 24px;|24px||24px|red|" {
		t.Errorf("got %q", got)
	}
}

// What the engine lacks, from the prelude.
func TestEngineGaps(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><script>
var got = [];
var o = {}, w = new WeakRef(o);
got.push(w.deref() === o, String(w));
new FinalizationRegistry(() => {}).register(o, 1);
Array.fromAsync([1, Promise.resolve(2)], x => x * 10).then(a => got.push(a.join("+")));
Array.fromAsync({ length: 2, 0: "a", 1: "b" }).then(a => got.push(a.join("")));
</script>`), "https://e.com/")
	waitFor(t, z, `got.length == 4`)
	if got := eval(t, z, `got.slice(0, 2).concat(got.slice(2).sort()).join()`); got != "true,[object WeakRef],10+20,ab" {
		t.Errorf("got %s", got)
	}
}
