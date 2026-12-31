package web

import (
	"strings"
	"testing"
	"time"
)

// Events, slots and focus across shadow trees, and what elements report of
// their boxes in them, as Chrome 159 has it.
func TestShadowTrees(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0"><div id=h style="width:100px;height:40px"><b id=l>light</b></div><p id=p>text</p>
<script>
const $ = s => document.querySelector(s), T = f => { try { return String(f()) } catch (e) { return e.name + ": " + e.message } };
const s = $("#h").attachShadow({mode: "open"}); s.innerHTML = "<div id=in tabindex=0 style='height:20px'>in</div><slot></slot>";
</script>`), "https://e.com/")
	for _, c := range []struct{ name, js, want string }{
		{"hits", `[document.elementFromPoint(5,5).id, s.elementFromPoint(5,5).id, document.elementFromPoint(5,30).id].join()`, "h,in,l"},
		{"focus on hosts", `(()=>{s.firstChild.focus();const a=[$("#h").matches(":focus"),document.activeElement.id,s.activeElement.id];$("#h").blur();return a.concat($("#h").matches(":focus")).join()})()`, "true,h,in,false"},
		{"path", `(()=>{let r;const f=e=>r=e.composedPath().map(n=>n.id||n.nodeName||"win").join();s.firstChild.addEventListener("x",f);s.firstChild.dispatchEvent(new Event("x",{bubbles:true}));const a=r;s.firstChild.dispatchEvent(new Event("x",{bubbles:true,composed:true}));return a+" "+r})()`,
			"in,#document-fragment in,#document-fragment,h,BODY,HTML,#document,win"},
		{"cleared", `(()=>{const e=new Event("y",{bubbles:true});s.firstChild.dispatchEvent(e);const g=new Event("y",{bubbles:true,composed:true});s.firstChild.dispatchEvent(g);return [e.target,g.target&&g.target.id].join()})()`, ",h"},
		{"related", `(()=>{let n=0;const f=()=>n++;$("#h").addEventListener("z",f);s.firstChild.dispatchEvent(new MouseEvent("z",{bubbles:true,composed:true,relatedTarget:$("#h")}));return n})()`, "0"},
		{"manual slots", `(()=>{const h=document.createElement("div"),r=h.attachShadow({mode:"open",slotAssignment:"manual"}),a=r.appendChild(document.createElement("slot")),b=r.appendChild(document.createElement("slot"));
			h.innerHTML="<i></i><u></u>";const [i,u]=h.children;a.assign(i,u);b.assign(u);return [a.assignedNodes().length,b.assignedNodes()[0]===u,u.assignedSlot===b].join()+h.getHTML({shadowRoots:[r]}).includes('shadowrootslotassignment="manual"')})()`, "1,true,truetrue"},
		{"clone", `T(()=>s.cloneNode())`, "NotSupportedError: Failed to execute 'cloneNode' on 'Node': ShadowRoot nodes are not clonable."},
		{"parsers", `(()=>{const m="<div><template shadowrootmode=open>x</template></div>",q=d=>!!d.querySelector("div").shadowRoot;return [q(new DOMParser().parseFromString(m,"text/html")),q(Document.parseHTMLUnsafe(m))].join()})()`, "false,true"},
	} {
		if got := eval(t, z, c.js); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// Slots emptied by another's being given what they had hear of it in order.
func TestEmptiedSlots(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><script>
const h = document.createElement("div"), r = h.attachShadow({mode: "open", slotAssignment: "manual"}); var sl = [];
const S = [1, 2, 3, 4, 5, 6].map(i => { const s = document.createElement("slot"), k = document.createElement("i"); s.id = i; r.append(s); h.append(k); s.assign(k); return s });
</script>`), "https://e.com/")
	eval(t, z, `r.addEventListener("slotchange", e => sl.push(e.target.id)); S[5].assign(...[...h.children].reverse()); 1`)
	if got := eval(t, z, `sl.join("")`); got != "123456" {
		t.Error(got)
	}
}

// Elements the parser makes are constructed bare, given their attributes,
// and only then put in the page.
func TestParserMakesCustomElements(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><script>
onerror = () => true;
var r = []; const T = f => { try { return String(f()) } catch (e) { return e.name } };
customElements.define("x-a", class extends HTMLElement { static observedAttributes = ["a"];
	constructor() { super(); r.push("new " + this.attributes.length + this.isConnected + T(() => document.write("x")) + T(() => document.open())) }
	attributeChangedCallback(n, o, v) { r.push(n + v + this.isConnected) } connectedCallback() { r.push("in " + this.childNodes.length) } });
customElements.define("x-b", class extends HTMLButtonElement { constructor() { super(); this.className = "mine"; this.title = "t" } }, { extends: "button" });
customElements.define("x-c", class extends HTMLElement { constructor() { super(); this.append("kid") } });
customElements.define("x-m", class extends HTMLElement { constructor() { super(); r.push("told " + n) } });
var n = 0; new MutationObserver(l => n += l.length).observe(document.body, { childList: true });
</script><x-a a=1 b=2>text</x-a><button is=x-b class=page>q</button><x-c z=1>c</x-c><hr><x-m></x-m>
<script>document.write("<x-a a=3>w<i>w</i></x-a>")</script>`), "https://e.com/")
	want := "new 0falseInvalidStateErrorInvalidStateError;a1false;in 0;told 4;new 0falseInvalidStateErrorInvalidStateError;a3false;in 0"
	if got := eval(t, z, `r.join(";")`); got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	if got := eval(t, z, `[document.querySelector("button").outerHTML, document.querySelector("x-c") instanceof HTMLUnknownElement, document.querySelector("x-c").outerHTML].join()`); got !=
		`<button class="page" title="t" is="x-b">q</button>,true,<x-c z="1">c</x-c>` {
		t.Error(got)
	}
}

// Custom elements that take part in forms: validity, resets, labels.
func TestCustomControls(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><form id=f action="/sent"><label id=lb><x-f id=c name=c></x-f></label><output id=o>was</output><input type=reset id=rs><input type=submit id=sb></form><script>
var r = [];
customElements.define("x-f", class extends HTMLElement { static formAssociated = true; constructor() { super(); this.i = this.attachInternals() } formResetCallback() { r.push("reset " + o.value) } });
const T = f => { try { return String(f()) } catch (e) { return e.name } }, v = c.i.validity; c.oninvalid = () => r.push("invalid"); f.onsubmit = e => { r.push("submit"); e.preventDefault() };
</script>`), "https://e.com/")
	for _, x := range []struct{ name, js, want string }{
		{"validity", `[v === c.i.validity, v instanceof ValidityState, v.valid, (c.i.setValidity({tooShort: true}, "short", c), v.tooShort), v.valid, c.i.validationMessage, c.matches(":invalid"), f.matches(":invalid")].join()`, "true,true,true,true,false,short,true,true"},
		{"anchors", `[T(() => c.i.setValidity({}, "", document.body)), T(() => c.i.setValidity({}, "", null)), T(() => c.i.setValidity({badInput: 1}))].join()`, "NotFoundError,TypeError,TypeError"},
		{"stops the form", `(() => { r = []; c.i.setValidity({customError: true}, "no"); sb.click(); f.checkValidity(); c.i.setValidity({}); sb.click(); return r.join() })()`, "invalid,invalid,submit"},
		{"labels", `[c.i.labels.length, c.i.labels[0] === lb, c.i.labels instanceof NodeList, lb.control === c].join()`, "1,true,true,true"},
		{"reset()", `(() => { r = []; o.value = "now"; f.reset(); return r.join() + o.value })()`, "reset waswas"},
		{"commitStyles", `(() => { let n = 0; customElements.define("x-s", class extends HTMLElement { static observedAttributes = ["style"]; attributeChangedCallback() { n++ } }); const e = document.body.appendChild(document.createElement("x-s")); e.animate([{borderColor: "red"}], 1).commitStyles(); return n })()`, "1"},
	} {
		if got := eval(t, z, x.js); got != x.want {
			t.Errorf("%s: %s, want %s", x.name, got, x.want)
		}
	}
	eval(t, z, `r = []; rs.click(); r.push("clicked"); 1`)
	z.Settle(testText, 400, 300, time.Second)
	if got := eval(t, z, `r.join()`); !strings.HasPrefix(got, "clicked,reset") {
		t.Errorf("a reset button: %s", got)
	}
}

// A shadow root's reference target stands for its host where others refer
// to that by its id.
func TestReferenceTarget(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><label id=lb for=h>L</label><button id=rs form=fh type=reset>r</button><button id=pb popovertarget=ph>p</button><button id=cb commandfor=ph command="--go">c</button>
<div id=h><template shadowrootmode=open shadowrootreferencetarget=in><label id=l2 for=in></label><input id=in></template></div>
<div id=fh><template shadowrootmode=open shadowrootreferencetarget=f><form id=f><input id=fi value=was></form></template></div>
<div id=ph><template shadowrootmode=open shadowrootreferencetarget=pop><div id=pop popover>P</div></template></div>
<script>const $ = s => document.querySelector(s), S = s => $(s).shadowRoot, inp = S("#h").querySelector("input"), ids = l => [...l].map(x => x.id).join("+");</script>`), "https://e.com/")
	for _, c := range []struct{ name, js, want string }{
		{"labels", `[ids(inp.labels), lb.control.id, S("#h").querySelector("label").control.id].join()`, "lb+l2,h,in"},
		{"forms", `(() => { const f = S("#fh").querySelector("form"), i = f.firstChild; i.value = "x"; const a = ids(f.elements); rs.click(); return [a, rs.form.id, i.form.id, i.value].join() })()`, "rs+fi,fh,f,was"},
		{"form said since", `(() => { const b = document.body.appendChild(document.createElement("button")), i = S("#fh").querySelector("input"); b.type = "reset"; document.body.offsetTop; i.value = "y"; b.setAttribute("form", "fh"); b.click(); b.remove(); return i.value })()`, "was"},
		{"popovers", `(() => { const p = S("#ph").querySelector("div"); pb.click(); return [p.matches(":popover-open"), pb.popoverTargetElement.id].join() })()`, "true,ph"},
		{"commands", `(() => { let r = []; S("#ph").querySelector("div").addEventListener("command", e => r.push(e.target.id, e.source.id, e.composedPath().length)); $("#ph").addEventListener("command", e => r.push(e.target.id)); cb.click(); return r.join() })()`, "pop,cb,7,ph"},
		{"said", `(() => { const r = S("#h"), t = document.createElement("template"), out = [r.referenceTarget, S("#fh").referenceTarget, t.shadowRootReferenceTarget]; r.referenceTarget = null; out.push(r.referenceTarget, lb.control); r.referenceTarget = "no"; out.push(lb.control, $("#h").getHTML({shadowRoots: [r]}).includes(' shadowrootreferencetarget="no"')); return out.join() })()`, "in,f,,,,,true"},
	} {
		if got := eval(t, z, c.js); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}
