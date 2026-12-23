package web

import "testing"

// Small things of the DOM and HTML, each as Chrome has it: a listener's
// signal, a label's click, slot.assign, aria's elements, hidden's
// until-found, custom elements moved and adopted, a sandboxed frame's
// origin.
func TestDOMSmall(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><label id=lb><input type=checkbox> x</label><div id=h><i>1</i><b>2</b></div>
<div id=f></div><div id=u hidden=until-found>x</div><p id=p></p><script>
var out = [], ac = new AbortController(), et = new EventTarget(), n = 0;
et.addEventListener('x', function () { n++; }, { signal: ac.signal }); et.dispatchEvent(new Event('x')); ac.abort(); et.dispatchEvent(new Event('x'));
et.addEventListener('x', function () { n += 10; }, { signal: ac.signal }); et.dispatchEvent(new Event('x')); out.push(n);
try { et.addEventListener('x', function () {}, { signal: null }); } catch (e) { out.push(e.name); }
var c = 0; lb.firstChild.addEventListener('click', function () { c++; }); lb.click(); out.push(c, lb.firstChild.checked);
var sr = h.attachShadow({ mode: 'open', slotAssignment: 'manual' }); sr.innerHTML = '<slot></slot>'; out.push(sr.firstChild.assignedNodes().length);
sr.firstChild.assign(h.lastChild); out.push(sr.firstChild.assignedNodes().map(function (x) { return x.tagName; }), h.lastChild.assignedSlot === sr.firstChild, h.firstChild.assignedSlot);
var fr = f.attachShadow({ mode: 'open', delegatesFocus: true }); fr.innerHTML = '<span>x</span><input>'; f.focus();
out.push(fr.activeElement === fr.lastChild, document.activeElement === f, f.matches(':focus'));
out.push(u.hidden, getComputedStyle(u).contentVisibility, getComputedStyle(u).display);
p.ariaLabelledByElements = [u]; out.push(p.getAttribute('aria-labelledby') === '', p.ariaLabelledByElements[0] === u); p.setAttribute('aria-labelledby', 'h f'); out.push(p.ariaLabelledByElements.length);
var log = ''; customElements.define('x-m', class extends HTMLElement { connectedCallback() { log += 'c'; } disconnectedCallback() { log += 'd'; } connectedMoveCallback() { log += 'm'; } adoptedCallback() { log += 'a'; } });
var m = document.createElement('x-m'); document.body.append(m); document.body.moveBefore(m, p); document.implementation.createHTMLDocument().body.append(m); out.push(log);
p.innerText = 'a\nb'; out.push(p.innerHTML);
var end = '', i = document.createElement('iframe'); i.sandbox = 'allow-scripts';
i.srcdoc = '<script>var s; try { s = typeof localStorage; } catch (e) { s = e.name; } parent.postMessage(origin + " " + s + " " + document.compatMode, "*")<\/script>';
addEventListener('message', function (e) { out.push(e.data, e.origin); end = out.join('|'); }); document.body.append(i);
</script>`), "https://e.com/")
	want := "1|TypeError|1|true|0|B|true||true|true|true|until-found|hidden|block|true|true|2|cmdac|a<br>b|null SecurityError CSS1Compat|null"
	if got := till(t, z, "end"); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
