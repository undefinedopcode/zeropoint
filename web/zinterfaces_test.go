package web

import (
	"strconv"
	"strings"
	"testing"
)

// Every interface's members are as WebIDL makes them, however they're
// written: a getter refuses its own prototype, a plain object and no
// receiver at all; and accessors and operations are natives (no
// prototype, not constructors, named, nothing but a name and a length).
// (creepjs's prototype test looks at these to find what's been patched.)
func TestInterfaceMembers(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><iframe></iframe>`), "https://e.com/")
	for _, win := range []string{"window", "an iframe"} {
		t.Run(win, func(t *testing.T) { interfaceMembers(t, z, win) })
	}
}

func interfaceMembers(t *testing.T, z *Zero, win string) {
	src := `(function (window) {
  var bad = [], count = 0, src = Function.prototype.toString;
  // ([LegacyLenientThis] ones answer undefined; promises, one that's rejected)
  var lenient = /\.on(mouseenter|mouseleave|readystatechange)$|\.(ready|finished|loaded|closed|completed|committed|updateCallbackDone|draining|opened)$/;
  Object.getOwnPropertyNames(window).sort().forEach(function (n) {
    var C = window[n];
    if (!/^[A-Z]/.test(n) || typeof C !== "function" || !C.prototype || C === window.Function || C === window.Object || C === window.RegExp || n === "Iterator") return;
    count++;
    [C.prototype, C].forEach(function (O) {
      Reflect.ownKeys(O).forEach(function (k) {
        if (k === "constructor" || O === C && /^(prototype|length|name)$/.test(String(k))) return;
        var d = Object.getOwnPropertyDescriptor(O, k), id = n + "." + String(k);
        [d.get, d.set, d.value].forEach(function (f, i) {
          if (typeof f !== "function" || i === 2 && f.prototype && /^[A-Z]/.test(f.name)) return;
          if ("prototype" in f) bad.push(id + " has a prototype");
          if (!/\{ \[native code\] \}$/.test(src.call(f))) bad.push(id + " shows its source");
          if (Object.getOwnPropertyNames(f).sort().join() !== "length,name") bad.push(id + " has " + Object.getOwnPropertyNames(f));
          if (i < 2 && typeof k === "string" && f.name !== ["get ", "set "][i] + k) bad.push(id + "'s is named " + f.name);
          try { new f; bad.push(id + " constructs"); } catch (e) { if (!/not a constructor/.test(e.message)) bad.push(id + " constructs: " + e.message); }
        });
        if (!d.get || O === C || lenient.test(id)) return;
        [C.prototype, {}, undefined].forEach(function (x, i) {
          if (i === 2 && (n === "Window" || n === "EventTarget")) return;
          try { d.get.call(x); bad.push(id + " takes " + ["its prototype", "{}", "nothing"][i]); } catch (e) { if (!(e instanceof window.TypeError)) bad.push(id + ": " + e); }
        });
      });
    });
  });
  if (count < 300) bad.push("only " + count + " interfaces");
  return bad.join("\n");
})(window)`
	if win != "window" { // (in the frame's own realm: it's in no list from outside)
		src = "frames[0].eval(" + strconv.Quote(src) + ")"
	}
	got := eval(t, z, src)
	if got != "" {
		l := strings.Split(got, "\n")
		t.Errorf("%d members aren't:\n%s", len(l), strings.Join(l[:min(len(l), 40)], "\n"))
	}
}
