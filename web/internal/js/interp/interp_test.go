package interp

import (
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/js/atom"
	"github.com/undefinedopcode/zeropoint/web/internal/js/value"
)

// eval runs src in a fresh runtime and returns its completion value as
// a string (an exception as "throw: ...").
func eval(t *testing.T, src string) string {
	t.Helper()
	rt := New()
	v, err := rt.RunScript("test.js", src)
	if err != nil {
		return "throw: " + err.Error()
	}
	return show(rt, v)
}

func show(rt *Runtime, v value.Value) string {
	if s := atom.StringOf(v); s != nil {
		return s.String()
	}
	s, th := rt.ToString(v)
	if th != nil {
		return "?"
	}
	return s.String()
}

func TestScripts(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`1 + 2`, "3"},
		{`var x = 5; x * x`, "25"},
		{`let s = 0; for (let i = 0; i < 10; i++) s += i; s`, "45"},
		{`function f(a, b) { return a - b } f(10, 3)`, "7"},
		{`function fib(n) { return n < 2 ? n : fib(n-1) + fib(n-2) } fib(20)`, "6765"},
		{`"a" + 1 + 2`, "a12"},
		{`1 + 2 + "a"`, "3a"},
		{`var o = {x: 1, y: 2}; o.x + o.y`, "3"},
		{`var o = {}; o.a = 1; o.b = 2; o.a + o.b`, "3"},
		{`[1, 2, 3].length`, "3"},
		{`var a = []; for (var i = 0; i < 5; i++) a.push(i * i); a.join("-")`, "0-1-4-9-16"},
		{`function counter() { var c = 0; return function() { return ++c } } var f = counter(); f(); f(); f()`, "3"},
		{`var fs = []; for (let i = 0; i < 3; i++) fs.push(() => i); fs.map(f => f()).join()`, "0,1,2"},
		{`try { throw 5 } catch (e) { e + 1 }`, "6"},
		{`var r = ""; try { r += "a"; } finally { r += "b" } r`, "ab"},
		{`function f() { try { return 1 } finally { g = 2 } } var g; f() + g`, "3"},
		{`var s = 0; for (var i = 0; i < 10; i++) { try { if (i == 5) break; continue } finally { s++ } } s`, "6"},
		{`var x = 0; outer: for (var i = 0; i < 3; i++) for (var j = 0; j < 3; j++) { if (j == 1) continue outer; x++ } x`, "3"},
		{`switch (3) { case 1: "one"; break; case 3: "three"; break; default: "other" }`, "three"},
		{`var k = []; for (var p in {a: 1, b: 2}) k.push(p); k.join()`, "a,b"},
		{`typeof undefined + typeof 1 + typeof "s" + typeof {} + typeof function(){} + typeof nope`, "undefinednumberstringobjectfunctionundefined"},
		{`var o = { get x() { return 42 } }; o.x`, "42"},
		{`var o = { _v: 0, set v(x) { this._v = x * 2 } }; o.v = 21; o._v`, "42"},
		{`function P(x) { this.x = x } P.prototype.get = function() { return this.x }; new P(7).get()`, "7"},
		{`new P(1) instanceof P; function P() {}`, "true"},
		{`x; let x = 1`, "throw: ReferenceError: Cannot access 'x' before initialization"},
		{`const c = 1; c = 2`, "throw: TypeError: Assignment to constant variable."},
		{`undefinedVar`, "throw: ReferenceError: undefinedVar is not defined"},
		{`null.x`, "throw: TypeError: Cannot read properties of null (reading 'x')"},
		{`(function() { "use strict"; return this })()`, "undefined"},
		{`(function() { return typeof this })()`, "object"},
		{`var a = [3, 1, 2]; a.sort(); a.join()`, "1,2,3"},
		{`"hello".charCodeAt(1) + "hello".length`, "106"},
		{`(255).toString(16) + (35).toString(36)`, "ffz"},
		{"`a${1 + 1}b${'c'}`", "a2bc"},
		{`var o = {valueOf() { return 10 }}; o * 2 + o`, "30"},
		{`1 == "1" && null == undefined && !(null == 0) && "1" !== 1`, "true"},
		{`var i = 0; do { i++ } while (i < 5); i`, "5"},
		{`var n = 0; while (true) { if (++n > 3) break } n`, "4"},
		{`var x = 1; { let x = 2; } x`, "1"},
		{`function f() { return arguments.length + arguments[1] } f(1, 2, 3)`, "5"},
		{`var f = function g(n) { return n ? g(n - 1) + 1 : 0 }; f(5)`, "5"},
		{`Math.max(1, 5, 3) + Math.floor(2.7) + Math.sqrt(16)`, "11"},
		{`[1,2,3,4].filter(x => x % 2).map(x => x * 10).reduce((a, b) => a + b)`, "40"},
		{`var e = new TypeError("bad"); e.message + (e instanceof Error) + e`, "badtrueTypeError: bad"},
		{`Object.keys({a: 1, b: 2, c: 3}).length`, "3"},
		{`var o = {}; Object.defineProperty(o, "x", {value: 1}); o.x = 2; o.x`, "1"},
		{`"use strict"; var o = {}; Object.defineProperty(o, "x", {value: 1}); o.x = 2`, "throw: TypeError: Cannot assign to read only property 'x' of object"},
		{`var a = [1,2,3]; a.length = 1; a.join()`, "1"},
		{`[,1,,2].length`, "4"},
		{`var s = "abc"; s[1] + s.length`, "b3"},
		{`delete Object.prototype; 1`, "1"},
		{`var a = 1; delete a`, "false"},
		{`x = 3; delete x`, "true"},
		{`var o = {a: 1}; delete o.a; o.a`, "undefined"},
		{`"b" in {b: 1}`, "true"},
		{`void 0`, "undefined"},
		{`var x = null; x ?? 5`, "5"},
		{`var o = {a: {b: 1}}; o.a.b += 2; o.a.b`, "3"},
		{`var a = [1]; a[0]++; a[0]`, "2"},
		{`var x = "5"; x++; x`, "6"},
		{`var x = "5"; x++`, "5"},
		{`2 ** 10`, "1024"},
		{`-7 % 3`, "-1"},
		{`1 / 0`, "Infinity"},
		{`0.1 + 0.2`, "0.30000000000000004"},
		{`(1 << 31) >>> 0`, "2147483648"},
		{`2147483647 + 1`, "2147483648"},
		{"String([1, [2, 3]]) + String(null)", "1,2,3null"},
		{`(function f() { f = 1; return typeof f })()`, "function"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestCompileErrors(t *testing.T) {
	for _, src := range []string{"let x; let x;", "break;", "a: while(1) { continue b; }", "return 1"} {
		if got := eval(t, src); !strings.HasPrefix(got, "throw:") {
			t.Errorf("%s: %s", src, got)
		}
	}
}
