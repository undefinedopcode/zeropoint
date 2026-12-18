//go:build !sobek

package web

import "testing"

// Custom elements cloned into the page's document (importNode, an
// element's cloneNode) are upgraded before the call returns, as in
// Chrome; a template's contents (an inert document's) aren't. So a
// property set on a template's clone before it's inserted (as Lit's
// bindings are) is the element's own when it's connected.
func TestCustomElementsUpgradedOnClone(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><template id=t><x-a></x-a><div><x-a></x-a></div></template><script>
var log = [];
customElements.define('x-a', class extends HTMLElement {
  constructor() { super(); log.push('ctor') }
  set video(v) { this._v = v } get video() { return this._v }
  connectedCallback() { log.push('conn:' + this.video) }
});
var t = document.getElementById('t');
var f = document.importNode(t.content, true);
log.push('imported');
t.content.cloneNode(true); log.push('cloned');
f.firstChild.video = 'v1';
var e = document.createElement('x-a'); log.length; var c = e.cloneNode(); log.push('elclone');
document.body.append(f); log.push('appended');
</script>`), "https://e.com/")
	want := "ctor ctor imported cloned ctor ctor elclone conn:v1 conn:undefined appended"
	if got := eval(t, z, `log.join(' ')`); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
