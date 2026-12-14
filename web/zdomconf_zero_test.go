//go:build !sobek

package web

import "testing"

// What the new engine has that sobek's baseline doesn't: elements in no
// namespace (|div finds them), and new Document() a Document.
func TestDOMConformanceZero(t *testing.T) {
	s := &site{pages: map[string]string{"https://i.test/": `<!doctype html><div id=p></div>`}}
	z := scripted(t, s, "https://i.test/")
	got := eval(t, z, `document.getElementById("p").appendChild(document.createElementNS(null, "div"));
JSON.stringify([document.querySelectorAll("#p |div").length, document.querySelectorAll("#p div").length, Object.getPrototypeOf(new Document()) === Document.prototype])`)
	if want := `[1,1,true]`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
