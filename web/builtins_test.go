package web

import "testing"

// TestBuiltinBase: every script of the engine's own is compiled once for
// the process, none by the page (or the frame of another origin, or the
// worker) that runs it.
func TestBuiltinBase(t *testing.T) {
	b := builtinBase()
	for _, s := range builtinScripts() {
		if !b.Has(s.Name, s.Src) {
			t.Errorf("%s can't be shared", s.Name)
		}
	}
	z := scripted(t, onePage(`<p>x`), "https://e.com/")
	if n := z.js.vm.CompiledShared(); len(n) > 0 {
		t.Errorf("a page compiled %q: missing from builtinScripts", n)
	}
	eval(t, z, `document.body.append(Object.assign(document.createElement("iframe"), {sandbox: "allow-scripts"}))`)
	for _, f := range z.frames {
		f.child.reached() // (it's begun only then)
		if f.child.js == nil || f.child.js.agent == z.js.agent {
			t.Error("the sandboxed frame hasn't a runtime of its own")
		} else if n := f.child.js.vm.CompiledShared(); len(n) > 0 {
			t.Errorf("a frame compiled %q", n)
		}
	}
	if len(z.frames) != 1 {
		t.Errorf("%d frames", len(z.frames))
	}
	// What one page does to a built-in function is its own.
	eval(t, z, `Element.prototype.closest.mark = 1`)
	z2 := scripted(t, onePage(`<p>x`), "https://f.com/")
	if s := eval(t, z2, `"mark" in Element.prototype.closest`); s != "false" {
		t.Error(s)
	}
	if s := eval(t, z2, `String(Element.prototype.closest.mark)`); s != "undefined" {
		t.Error("a page's change to a built-in shows in another:", s)
	}
}
