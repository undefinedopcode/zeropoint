//go:build !sobek

package web

import "testing"

// A DOMTokenList's tokens are its indexed properties, live, and it
// iterates as they do. (Sobek's token lists have neither.)
func TestScriptTokenListIndices(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><div id=d class="a b a c"></div>`), "https://e.com/")
	got := eval(t, z, `(function () {
var l = document.getElementById("d").classList, r = [l[2], l[3], [...l].join("")];
l.add("e"); r.push(l[3]);
var f = []; l.forEach(function (x, i) { f.push(i + x) }); r.push(f.join(""));
return r.join(" ");
})()`)
	if got != "c  abc e 0a1b2c3e" {
		t.Errorf("got %s", got)
	}
}
