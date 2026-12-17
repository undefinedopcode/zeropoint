package interp

import (
	"fmt"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

func TestErrorStack(t *testing.T) {
	rt := New()
	v, err := rt.RunScript("page.js", "function inner() {\n  return new Error('boom')\n}\nfunction outer() { return inner() }\nvar e = outer();\ntry { null.x } catch (x) { e2 = x }\n[e.stack, e2.stack, Error.isError(e2)].join('\\n--\\n')")
	if err != nil {
		t.Fatal(err)
	}
	want := "Error: boom\n    at inner (page.js:2:10)\n    at outer (page.js:4:27)\n    at page.js:5:9\n--\nTypeError: Cannot read properties of null (reading 'x')\n    at page.js:6:12\n--\ntrue"
	if got := rt.describe(v); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if _, err := rt.RunScript("x.js", "e.stack = 'mine'; if (e.stack !== 'mine') throw 1"); err != nil {
		t.Error("setting stack:", err)
	}
}

func TestThrowHook(t *testing.T) {
	rt := New()
	var seen []string
	rt.SetThrowHook(func(v value.Value) { seen = append(seen, rt.describe(v)) })
	if _, err := rt.RunScript("x.js", "function f() { throw 'a' } try { f() } catch {} try { null.x } catch {}"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(seen, "|") != "a|[object Object]" {
		t.Errorf("seen %q", seen)
	}
}

func TestYield(t *testing.T) {
	rt := New()
	n := 0
	rt.SetYield(func() { n++ })
	rt.RequestYield()
	if _, err := rt.RunScript("x.js", "for (var i = 0; i < 5000; i++) {}"); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("yielded %d times", n)
	}
}

func TestRejectionTracker(t *testing.T) {
	rt := New()
	var ops []RejectionOp
	rt.SetRejectionTracker(func(_ value.Value, op RejectionOp) { ops = append(ops, op) })
	if _, err := rt.RunScript("x.js", "var p = Promise.reject(1); Promise.resolve().then(() => p.catch(() => {})); Promise.reject(2).catch(() => {})"); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(ops) != "[0 0 1 1]" { // (2 is rejected before its catch too)
		t.Errorf("ops %v", ops)
	}
}

func TestMarkBuiltin(t *testing.T) {
	rt := New()
	rt.MarkBuiltin("prelude")
	if _, err := rt.RunScript("prelude", "function own() { return 1 }"); err != nil {
		t.Fatal(err)
	}
	v, err := rt.RunScript("x.js", "own.toString()")
	if err != nil || rt.describe(v) != "function own() { [native code] }" {
		t.Errorf("got %v %v", rt.describe(v), err)
	}
}

// A proxy behind the global object answers for names nothing else has
// (as a window's named elements do).
func TestGlobalProxyProto(t *testing.T) {
	rt := New()
	for _, c := range []struct{ src, want string }{
		{`Object.setPrototypeOf(globalThis, new Proxy(Object.getPrototypeOf(globalThis), {has(t, k) { return k === "box" || k in t }, get(t, k, r) { return k === "box" ? 42 : Reflect.get(t, k, r) }})); box`, "42"},
		{`typeof box + " " + typeof nope + " " + typeof Object`, "number undefined function"},
		{`try { nope } catch (e) { e.name }`, "ReferenceError"},
		{`"use strict"; try { nope = 1 } catch (e) { e.name }`, "ReferenceError"},
	} {
		v, err := rt.RunScript("x.js", c.src)
		if err != nil || rt.describe(v) != c.want {
			t.Errorf("%s: got %v %v, want %s", c.src, rt.describe(v), err, c.want)
		}
	}
}
