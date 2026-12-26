package web

import (
	"strings"
	"testing"
)

// Logging a value runs what of the page's code it does in Chrome
// (recorded there), and no more; what's shown is as ever.
func TestConsoleRuns(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><script>
var L = [], o = { a: 1, toString() { L.push("str"); return "7"; }, get x() { L.push("x"); } };
Object.defineProperty(o, Symbol.toStringTag, { get() { L.push("tag"); return "T"; } });
Object.defineProperty(o, "constructor", { get() { L.push("ctor"); } });
var e = new Error("m"); for (let k of ["name", "message", "stack"]) Object.defineProperty(e, k, { get() { L.push(k); return k; } });
var f = function () {}; f.toString = () => { L.push("fstr"); return ""; }; Object.defineProperty(f, "name", { get() { L.push("fname"); } });
function run(k, g) { L = []; try { g(); } catch (x) { L.push("threw " + x.name); } return k + ":" + L; }
var bad = { toString() { throw new RangeError("t"); } };
var got = [run("log", () => console.log(o)), run("dirxml", () => console.dirxml(o)), run("d", () => console.log("%c%d", "", o)),
  run("s", () => console.log("%s!", o)), run("err", () => console.log(e)), run("fn", () => console.debug(f)),
  run("bad", () => console.log("%s", bad)), run("badlog", () => console.log(bad)), String(console), typeof console.memory].join();
console.log("%d%% of %s", "42.9", "it"); console.log({ a: 1 }, new Date(NaN), /x/gi, class A {}); console.count("%s");
console.clear();
</script>`), "https://e.com/")
	if got, want := eval(t, z, `got`), "log:tag,dirxml:tag,d:str,s:str,err:name,message,fn:fstr,bad:threw RangeError,badlog:,[object console],object"; got != want {
		t.Errorf("ran\n%s, want\n%s", got, want)
	}
	var sb strings.Builder
	for _, l := range z.ConsoleSince(0) {
		sb.WriteString(l.Level + " " + l.Text + "\n")
	}
	for _, w := range []string{"log 42% of it\n", "log {a: 1} Invalid Date /x/gi class A\n", "info %s: 1\n"} {
		if !strings.Contains(sb.String(), w) {
			t.Errorf("no %q in\n%s", w, sb.String())
		}
	}
}
