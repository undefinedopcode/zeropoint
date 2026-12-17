package js

import "testing"

// A member load's errors are where V8 puts them: a bracket's [, the . of
// one after a call in its chain, else the name (positions from node).
func TestLoadPositions(t *testing.T) {
	r := New()
	got := run(t, r, `var out = [], o = null, k = "g", G = {};
Object.defineProperty(G, "g", { get() { throw new Error("x"); } });
function n() { return null; }
function gg() { return G; }
[function a() { return o.g; },
function b() { return o["g"]; },
function c() { return o[k]; },
function d() { return n().g; },
function e() { return gg().x.g; },
function f() { return gg()
   .g; },
function g() { return G[k]; },
function h() { return gg()["g"](); }].forEach(function (f) {
  try { f() } catch (err) { out.push(f.name + " " + /:(\d+:\d+)\)/.exec(err.stack.split("\n").filter(function (l) { return l.indexOf("at " + f.name + " ") >= 0; })[0])[1]); }
});
out.join()`)
	want := "a 5:26,b 6:24,c 7:24,d 8:26,e 9:29,f 11:4,g 12:24,h 13:27"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
