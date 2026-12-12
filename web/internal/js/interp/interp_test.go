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

func TestWith(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`var o = {x: 1}; var x = 2; with (o) { x }`, "1"},
		{`var o = {}; var x = 2; with (o) { x }`, "2"},
		{`var o = {x: 1}; with (o) { x = 5 } o.x`, "5"},
		{`var o = {}; var x = 0; with (o) { x = 5 } x + "," + o.x`, "5,undefined"},
		{`var o = {f: function() { return this === o }}; with (o) { f() }`, "true"},
		{`function g() { var y = 1; var o = {y: 2}; with (o) { return function() { return y } } } g()()`, "2"},
		{`var o = {x: 1}; with (o) { var x = 3 } o.x`, "3"},
		{`var o = {x: 1}; with (o) { typeof x }`, "number"},
		{`var o = {x: 1}; with (o) { delete x } "x" in o`, "false"},
		{`function f() { var r = []; with ({a: 1}) { for (var i = 0; i < 3; i++) { if (i == 1) continue; r.push(a + i) } } return r.join() } f()`, "1,3"},
		{`with (null) {}`, "throw: TypeError: Cannot convert undefined or null to object"},
		{`var o = {x: 1}; with (o) { o.x = 2; x }`, "2"},
		{`var a = {x: 0}, b = {x: 1}; with (a) { with (b) { x = (delete b.x, 2) } } b.x + "," + a.x`, "2,0"},
		{`var a = {x: 0}, b = {}; with (a) { with (b) { x = 3 } } a.x + "," + b.x`, "3,undefined"},
		{`var a = {x: 0}; with (a) { x++ } a.x`, "1"},
		{`1 / (-0 % 5)`, "-Infinity"},
		{`var big = 100000 * 100000; big % 7`, "4"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestEval(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`eval("1 + 2")`, "3"},
		{`eval(5)`, "5"},
		{`var x = 1; function f() { var x = 2; return eval("x") } f()`, "2"},
		{`var x = 1; function f() { var x = 2; return (0, eval)("x") } f()`, "1"},
		{`function f() { eval("var y = 3"); return y } f()`, "3"},
		{`function f() { eval("var y = 3"); return typeof y } f() + "," + typeof y`, "number,undefined"},
		{`function f() { var y = 1; eval("var y = 3"); return y } f()`, "3"},
		{`function f() { eval("function g() { return 7 }"); return g() } f()`, "7"},
		{`function f() { eval("function g() { return this }"); return g() === this } f()`, "true"},
		{`function f() { 'use strict'; eval("var z = 1"); return typeof z } f()`, "undefined"},
		{`function f(a) { return eval("a + arguments.length") } f(10, 2)`, "12"},
		{`var o = {m: function() { return eval("this") === o }}; o.m()`, "true"},
		{`function f() { let a = 4; { let b = 5; return eval("a * b") } } f()`, "20"},
		{`function f() { var x = 1; eval("x = 9"); return x } f()`, "9"},
		{`eval("var gv = 4"); gv + "," + delete gv`, "4,true"},
		{`var v = 3; eval("let v2 = 1"); typeof v2`, "undefined"},
		{`function f() { var a = 1; return function() { return eval("a") } } f()()`, "1"},
		{`function f() { eval("var q = 1"); return function() { return q } } f()()`, "1"},
		{`function f() { eval("var q = 1"); return delete q } f()`, "true"},
		{`eval("if (true) 5; else 6")`, "5"},
		{`try { eval("a b") } catch (e) { e instanceof SyntaxError }`, "true"},
		{`var e2 = eval; function f() { var loc = 1; return e2("typeof loc") } f()`, "undefined"},
		{`function f() { eval("var n = 1"); eval("n++"); return n } f()`, "2"},
		{`function f() { return eval("eval('1+1')") } f()`, "2"},
		{`function f() { eval("eval('var deep = 5')"); return deep } f()`, "5"},
		{`(() => eval("this"))() === this`, "true"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestMappedArguments(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`function f(a) { a = 2; return arguments[0] } f(1)`, "2"},
		{`function f(a) { arguments[0] = 3; return a } f(1)`, "3"},
		{`function f(a) { 'use strict'; a = 2; return arguments[0] } f(1)`, "1"},
		{`function f(a, b) { b = 5; return arguments[1] } f(1)`, "undefined"},
		{`function f(a) { delete arguments[0]; arguments[0] = 9; return a } f(1)`, "1"},
		{`function f(a) { Object.defineProperty(arguments, "0", {value: 4, writable: false}); a = 7; return arguments[0] } f(1)`, "4"},
		{`function f(a, a) { a = 3; return arguments[0] + "," + arguments[1] } f(1, 2)`, "1,3"},
		{`function f(a) { return function() { return a } } f(1)()`, "1"},
		{`function f(a) { var g = () => arguments[0]; a = 6; return g() } f(1)`, "6"},
		{`function f(a) { return Object.prototype.toString.call(arguments) } f(1)`, "[object Arguments]"},
		{`function f() { var arguments; return typeof arguments } f()`, "object"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestTDZClosures(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`function f() { let g = () => c; let c = 1; return g() } f()`, "1"},
		{`function f() { let g = () => c; try { g() } catch (e) { return e.name } let c = 1 } f()`, "ReferenceError"},
		{`function f() { try { h() } catch (e) { return e.name } function h() { return c } let c = 1 } f()`, "ReferenceError"},
		{`function f() { let c = 2; let g = () => c; return g() } f()`, "2"},
		{`function f() { let r; for (let i = 0; i < 2; i++) { if (r) return r(); const k = i; r = () => k } } f()`, "0"},
		{`function f() { switch (1) { case 0: let c = 1; case 1: try { return (() => c)() } catch (e) { return e.name } } } f()`, "ReferenceError"},
		{`function f() { const g = () => () => c; const c = 5; return g()() } f()`, "5"},
		{`function f() { const g = () => () => c; try { g()() } catch (e) { return e.name } const c = 5 } f()`, "ReferenceError"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}
