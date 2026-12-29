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
		{`var u; u[Symbol("k")]`, "throw: TypeError: Cannot read properties of undefined (reading 'Symbol(k)')"},
		{`var u; for (var x of u) {}`, "throw: TypeError: u is not iterable"},
		{`var node = {}; node.deleteData(1)`, "throw: TypeError: node.deleteData is not a function"},
		{`var o = {a: {}}; o?.a.b()`, "throw: TypeError: o?.a.b is not a function"},
		{`nope2 = 1; nope2()`, "throw: TypeError: nope2 is not a function"},
		{`(function () { return {} })().m()`, "throw: TypeError: (intermediate value).m is not a function"},
		{`var C = 1; new C()`, "throw: TypeError: C is not a constructor"},
		{`var u; u[Symbol.iterator]`, "throw: TypeError: undefined is not iterable (cannot read property Symbol(Symbol.iterator))"},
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
		{`"use strict"; var o = {}; Object.defineProperty(o, "x", {value: 1}); o.x = 2`, "throw: TypeError: Cannot assign to read only property 'x' of object '#<Object>'"},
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
		{`function f() { return Object.prototype.toString.call(arguments) + Reflect.ownKeys(arguments).map(String) } f(1, 2)`, "[object Arguments]0,1,length,callee,Symbol(Symbol.iterator)"},
		{`function f() { "use strict"; const d = Object.getOwnPropertyDescriptor(arguments, "callee"); return typeof d.get + (d.get === d.set) + d.enumerable + d.configurable } f()`, "functiontruefalsefalse"},
		{`function f() { arguments[5] = 1; arguments.x = 2; arguments.length = 9; delete arguments[0]; return JSON.stringify(arguments) + arguments.length } f(1, 2) + f(1, 2, 3, 4, 5)`, `{"1":2,"5":1,"x":2}9{"1":2,"2":3,"3":4,"4":5,"5":1,"x":2}9`},
		{`function f(a, b) { delete arguments[0]; a = 8; b = 9; return arguments[0] + "," + arguments[1] } f(1, 2) + f(1, 2)`, "undefined,9undefined,9"},
		{`function f(a, b) { a = 7; return arguments[0] + arguments[5] } f(1, 2, 3, 4, 5, 6)`, "13"},
		{`function f(a, b) { "x"; delete arguments[1]; b = 5; Object.defineProperty(arguments, 0, {get() { return "g" }}); return [arguments[0], arguments[1], a, [].slice.call(arguments).length, Math.max.apply(null, [1, 2.5, 2])].join() } f(1, 2)`, "g,,1,2,2.5"},
		{`function g(a, b) { return a + ":" + b } function f(a, b) { a = 9; return g.apply(null, arguments) } f(1, 2)`, "9:2"},
		{`function f(a) { return f.caller === null ? 0 : arguments.callee === f } (() => f(1))()`, "true"},
		{`const a = [1, 2, 3], b = a.slice(1); b.push("x"); b[0] = 9; a + "|" + b`, "1,2,3|9,3,x"},
		{`[1, 2].concat([1.5], ["s"], 4, [], [5]).join()`, "1,2,1.5,s,4,5"},
		{`const c = [1, , 3].concat([4]); (1 in c) + "," + c.length`, "false,4"},
		{`const c = [1].concat({length: 1, 0: 2, [Symbol.isConcatSpreadable]: true}, [3]); c.join()`, "1,2,3"},
		{`const x = [1, 2, 3]; x.constructor = {[Symbol.species]: function (n) { this.n = n }}; const y = x.slice(1); Array.isArray(y) + "," + y[0] + "," + y.length`, "false,2,2"},
		{`const x = [1, 2, 3]; x.slice({valueOf() { x.length = 1; return 0 }}).length`, "3"},
		{`"a|b||cd".split("|").join() + "\u00e9\u0100".split("").length + String.fromCharCode(233, 256) + String.fromCharCode(65601)`, "a,b,,cd2\u00e9\u0100A"},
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

func TestForOf(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`var s = 0; for (const x of [1, 2, 3]) s += x; s`, "6"},
		{`var r = []; for (let c of "a\u{1F600}b") r.push(c.length); r.join()`, "1,2,1"},
		{`var r = []; for (var k of [[1], [2]].map(a => a[0])) r.push(k); r.join()`, "1,2"},
		{`var fs = []; for (let x of [1, 2]) fs.push(() => x); fs[0]() + fs[1]()`, "3"},
		{`var log = []; var it = {[Symbol.iterator]() { var i = 0; return {next() { return {value: i++, done: i > 3} }, return() { log.push("ret"); return {} }} }};
		  for (const x of it) { log.push(x); if (x == 1) break } log.join()`, "0,1,ret"},
		{`var log = []; var it = {[Symbol.iterator]() { var i = 0; return {next() { return {value: i++, done: i > 3} }, return() { log.push("ret"); return {} }} }};
		  for (const x of it) { log.push(x) } log.join()`, "0,1,2"},
		{`var log = []; var it = {[Symbol.iterator]() { return {next() { return {value: 1, done: false} }, return() { log.push("ret"); throw new Error("r") }} }};
		  try { for (const x of it) throw new TypeError("t") } catch (e) { log.push(e.name) } log.join()`, "ret,TypeError"},
		{`var log = []; var it = {[Symbol.iterator]() { var i = 0; return {next() { return {value: i++, done: i > 3} }, return() { log.push("ret"); return {} }} }};
		  function f() { for (const x of it) { if (x == 1) return x } } f() + "," + log.join()`, "1,ret"},
		{`var log = []; var it = {[Symbol.iterator]() { var i = 0; return {next() { return {value: i++, done: i > 4} }, return() { log.push("ret"); return {} }} }};
		  for (const x of it) { if (x % 2) continue; log.push(x) } log.join()`, "0,2"},
		{`var log = []; outer: for (const a of [1, 2]) { for (const b of [1, 2]) { if (b == 2) continue outer; log.push(a + "" + b) } } log.join()`, "11,21"},
		{`try { for (const x of 5) {} } catch (e) { e.name }`, "TypeError"},
		{`function f() { var s = 0; for (const x of arguments) s += x; return s } f(1, 2, 3)`, "6"},
		{`var a = [1, 2, 3]; var r = []; for (const x of a) { r.push(x); if (x == 1) a.push(4) } r.join()`, "1,2,3,4"},
		{`var r = []; for (const e of ["a", "b"].entries()) r.push(e[0] + e[1]); r.join()`, "0a,1b"},
		{`var r = []; for (const k of ["a", "b"].keys()) r.push(k); r.join()`, "0,1"},
		{`typeof Array.from + typeof Symbol.iterator`, "functionsymbol"},
		{`Symbol("x").toString() + Symbol.for("k").description + (Symbol.for("k") === Symbol.for("k"))`, "Symbol(x)ktrue"},
		{`Object.prototype.toString.call([][Symbol.iterator]())`, "[object Array Iterator]"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestClasses(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`class A { constructor(x) { this.x = x } get() { return this.x } } new A(3).get()`, "3"},
		{`class A {} typeof A + (new A instanceof A) + A.name`, "functiontrueA"},
		{`class A {} try { A() } catch (e) { e.name }`, "TypeError"},
		{`class A { constructor() {} } try { A() } catch (e) { e.name }`, "TypeError"},
		{`class A { m() {} } Object.keys(A.prototype).length + "," + A.prototype.propertyIsEnumerable("m")`, "0,false"},
		{`class A { constructor(a, b) { this.s = a + b } } class B extends A {} var b = new B(1, 2); b.s + "," + (b instanceof A) + (b instanceof B)`, "3,truetrue"},
		{`class A { constructor(x) { this.x = x } m() { return "A" + this.x } }
		  class B extends A { constructor(x) { super(x * 2); this.y = 1 } m() { return "B" + super.m() } }
		  new B(2).m()`, "BA4"},
		{`class A {} class B extends A { constructor() { this.x = 1; super() } } try { new B } catch (e) { e.name }`, "ReferenceError"},
		{`class A {} class B extends A { constructor() { } } try { new B } catch (e) { e.name }`, "ReferenceError"},
		{`class A {} class B extends A { constructor() { super(); super() } } try { new B } catch (e) { e.name }`, "ReferenceError"},
		{`class A {} class B extends A { constructor() { return {z: 1} } } new B().z`, "1"},
		{`class A { static f() { return "s" + this.name } } class B extends A { static g() { return super.f() } } B.g() + B.f()`, "sBsB"},
		{`class A { get v() { return 7 } set v(x) { this._v = x } } var a = new A; a.v = 3; a.v + a._v`, "10"},
		{`var k = "dyn"; class A { [k + 1]() { return 5 } } new A().dyn1()`, "5"},
		{`var C = class Named { who() { return Named.name } }; new C().who() + C.name`, "NamedNamed"},
		{`var C = class {}; C.name`, "C"},
		{`class A { constructor() { this.f = () => this } } var a = new A; a.f() === a`, "true"},
		{`class A {} class B extends A { constructor() { super(); this.f = () => this } } var b = new B; b.f() === b`, "true"},
		{`class B extends null {} Object.getPrototypeOf(B.prototype)`, "null"},
		{`try { class B extends 5 {} } catch (e) { e.name }`, "TypeError"},
		{`class A { m() { return typeof this } } A.prototype.m.call(undefined)`, "undefined"},
		{`class A {} Object.getOwnPropertyDescriptor(A, "prototype").writable`, "false"},
		{`class A { constructor() { this.t = new.target === A } } new A().t`, "true"},
		{`class A {}; class B extends A {}; Object.getPrototypeOf(B) === A && Object.getPrototypeOf(B.prototype) === A.prototype`, "true"},
		{`function F() { this.a = 1 } F.prototype.g = function () { return this.a + 1 }; class B extends F { h() { return super.g() } } new B().h()`, "2"},
		{`class A { constructor() { this.n = new.target } } class B extends A {} new B().n === B`, "true"},
		{`{ let x = class A {}; typeof A }`, "undefined"},
		{`try { X; class X {} } catch (e) { e.name }`, "ReferenceError"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestJSON(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`JSON.stringify({a: 1, b: [true, null, "x"], c: {d: 1.5}})`, `{"a":1,"b":[true,null,"x"],"c":{"d":1.5}}`},
		{`JSON.stringify({u: undefined, f() {}, s: Symbol()}) + JSON.stringify([undefined, function () {}])`, `{}[null,null]`},
		{`JSON.stringify("a\"b\\\n\u0001é ")`, `"a\"b\\\n\u0001é` + " " + `"`},
		{`JSON.stringify("\ud800x😀")`, `"\ud800x😀"`},
		{`JSON.stringify([NaN, Infinity, -0, 1e21, 0.1])`, `[null,null,0,1e+21,0.1]`},
		{`JSON.stringify(undefined) === undefined && JSON.stringify(() => 1) === undefined`, "true"},
		{`JSON.stringify({a: [1, {b: 2}]}, null, 2)`, "{\n  \"a\": [\n    1,\n    {\n      \"b\": 2\n    }\n  ]\n}"},
		{`JSON.stringify({a: 1, b: 2, c: 3}, ["c", "a"])`, `{"c":3,"a":1}`},
		{`JSON.stringify({a: 1, b: "x"}, (k, v) => typeof v === "number" ? v * 10 : v)`, `{"a":10,"b":"x"}`},
		{`JSON.stringify({toJSON(k) { return "k=" + k }})`, `"k="`},
		{`JSON.stringify({d: {toJSON(k) { return k }}})`, `{"d":"d"}`},
		{`var o = {}; o.o = o; try { JSON.stringify(o) } catch (e) { e.name }`, "TypeError"},
		{`JSON.stringify([new Number(3), new String("s"), new Boolean(false)])`, `[3,"s",false]`},
		{`JSON.stringify({a: []}, null, "--") + JSON.stringify({}, null, 2)`, "{\n--\"a\": []\n}{}"},
		{`JSON.stringify({1: "a", b: "c", 0: "z"})`, `{"0":"z","1":"a","b":"c"}`},
		{`var o = JSON.parse('{"a": [1, 2.5, -3e2, "x\\u0041\\n", true, false, null], "b": {}}'); o.a.join("|") + typeof o.b`, "1|2.5|-300|xA\n|true|false|object"},
		{`1 / JSON.parse("-0")`, "-Infinity"},
		{`JSON.parse('"é\\ud83d\\ude00"')`, "é😀"},
		{`JSON.parse('{"a":1,"a":2}').a`, "2"},
		{`JSON.parse(' [1 , 2 ] ').length`, "2"},
		{`JSON.parse('{"a": {"b": [1, 2]}}', (k, v) => Array.isArray(v) ? v.length : v).a.b`, "2"},
		{`JSON.parse('{"a": 1, "b": 2}', (k, v) => k === "a" ? undefined : v).hasOwnProperty("a")`, "false"},
		{`var r = []; for (const s of ['{', '[1,]', '01', '"\t"', 'tru', '{"a" 1}', '1 2', '', '"\\x"', '-', '1.', '.5']) { try { JSON.parse(s); r.push("ok:" + s) } catch (e) { if (e.name !== "SyntaxError") r.push(e.name) } } r.join()`, ""},
		{`JSON.parse("12345678901234567890")`, "12345678901234567000"},
		{`JSON.parse("1e400")`, "Infinity"},
		{`Object.prototype.toString.call(JSON)`, "[object JSON]"},
		{`var t = JSON.stringify({rows: [{id: 1, name: "r", tags: ["a"], nested: {ok: true, v: [1, 2]}}]}); JSON.stringify(JSON.parse(t)) === t`, "true"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestClassEdges(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`try { for (let x of x) {} } catch (e) { e.name }`, "ReferenceError"},
		{`try { for (const x in x) {} } catch (e) { e.name }`, "ReferenceError"},
		{`var x = [1]; var r = 0; for (let y of x) r += y; r`, "1"},
		{`class A {} class B extends A { constructor() { var f = () => this; try { f() } catch (e) { this.e = e.name } } } try { new B } catch (e) { e.name }`, "ReferenceError"},
		{`class B extends Object { constructor() { try { return 1 } catch (e) { } } } try { new B; "none" } catch (e) { e.name }`, "TypeError"},
		{`var n = 0; class A { constructor() { n++ } } class B extends A { constructor() { super(); try { super() } catch (e) { this.e = e.name } } } var b = new B; n + b.e`, "2ReferenceError"},
		{`var s = Symbol("q"); class A { [s]() {} get ["g"]() {} } A.prototype[s].name + "," + Object.getOwnPropertyDescriptor(A.prototype, "g").get.name`, "[q],get g"},
		{`try { class A { static ["prototype"]() {} } } catch (e) { e.name }`, "TypeError"},
		{`class S extends Symbol {} try { new S } catch (e) { e.name }`, "TypeError"},
		{`try { eval("class let {}") } catch (e) { e.name }`, "SyntaxError"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestDestructuring(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`var [a, b] = [1, 2]; a + b`, "3"},
		{`let [a, , b = 5, ...r] = [1, 2, undefined, 4, 5]; a + "," + b + "," + r.join("|")`, "1,5,4|5"},
		{`const {x, y: {z = 3} = {}, ...rest} = {x: 1, w: 2, q: 4}; x + "," + z + "," + JSON.stringify(rest)`, `1,3,{"w":2,"q":4}`},
		{`var a = 1, b = 2; [a, b] = [b, a]; a + "," + b`, "2,1"},
		{`var o = {}; ({p: o.x, q: o["y"]} = {p: 1, q: 2}); o.x + o.y`, "3"},
		{`var r = ([a, b] = [7, 8]); Array.isArray(r) && a + b`, "15"},
		{`var k = "dyn"; var {[k]: v} = {dyn: 9}; v`, "9"},
		{`var {length} = "abc"; length`, "3"},
		{`try { var {a} = null } catch (e) { e.name }`, "TypeError"},
		{`try { var [a] = {} } catch (e) { e.name }`, "TypeError"},
		{`var [f = function () {}] = []; f.name`, "f"},
		{`var s = 0; for (const [k, v] of [[1, 2], [3, 4]]) s += k * v; s`, "14"},
		{`var s = ""; for (const {a, b} of [{a: 1, b: 2}]) s += a + b; s`, "3"},
		{`var s = ""; for (var [c] of ["xy", "z"]) s += c; s`, "xz"},
		{`try { throw {m: "hi"} } catch ({m}) { m }`, "hi"},
		{`var log = []; var it = {[Symbol.iterator]() { var i = 0; return {next() { return {value: i++, done: false} }, return() { log.push("ret"); return {} }} }};
		  var [a, b] = it; a + b + log.join()`, "1ret"},
		{`var log = []; var it = {[Symbol.iterator]() { var i = 0; return {next() { return {value: i++, done: i > 2} }, return() { log.push("ret"); return {} }} }};
		  var [a, ...r] = it; a + r.join() + log.join()`, "01"},
		{`var fs = []; for (let [i] of [[1], [2]]) fs.push(() => i); fs[0]() + fs[1]()`, "3"},
		{`function f(a, b = a + 1, [c, d] = [b, 4], {e} = {e: 5}, ...r) { return [a, b, c, d, e, r.length].join() } f(1) + ";" + f(1, 2, [3], {e: 6}, 7, 8)`, "1,2,2,4,5,0;1,2,3,,6,2"},
		{`function f(a, b = 1, c) {} function g(...r) {} f.length + "," + g.length`, "1,0"},
		{`function f(a = 1) { arguments[0] = 9; return a } f(2)`, "2"},
		{`function f(...[a, b]) { return a + b } f(3, 4)`, "7"},
		{`var f = ({x}, [y]) => x + y; f({x: 1}, [2])`, "3"},
		{`var f = (a = 2, ...r) => a + r.length; f() + f(1, 2, 3)`, "5"},
		{`function f(a = b, b) { return a } try { f() } catch (e) { e.name }`, "ReferenceError"},
		{`function f(a, b = a) { return b } f(3)`, "3"},
		{`var o = {__proto__: {m() { return "P" }}, m() { return "O" + super.m() }}; o.m()`, "OP"},
		{`var k = "z"; var o = {[k]: () => 1, get [k + 1]() { return 2 }}; o.z.name + "," + Object.getOwnPropertyDescriptor(o, "z1").get.name`, "z,get z1"},
		{`var o = {a: 1, b: 2, [Symbol.unscopables]: {a: true}}; var a = "outer"; with (o) { a + b }`, "outer2"},
		{`var o = {}; [o.a, o["b"]] = [1, 2]; o.a + o.b`, "3"},
		{`try { eval("function f(a = 1) { 'use strict' }") } catch (e) { e.name }`, "SyntaxError"},
		{`try { eval("function f(a, [a]) {}") } catch (e) { e.name }`, "SyntaxError"},
		{`[...[1, 2], 3, ...new Set ? [] : []].join()`, "1,2,3"},
		{`[...[1, 2], 3, ..."ab"].join()`, "1,2,3,a,b"},
		{`[0, ...[1], , 2].length`, "4"},
		{`Math.max(...[1, 5, 3])`, "5"},
		{`function f() { return arguments.length + ":" + [].join.call(arguments) } f(...[1, 2], 3, ...[])`, "3:1,2,3"},
		{`var o = {m(...a) { return this.k + a.length }, k: 10}; o.m(...[1, 2])`, "12"},
		{`function P(a, b) { this.s = a + b } new P(...[1, 2]).s`, "3"},
		{`class A { constructor(a, b) { this.s = a * b } } class B extends A { constructor(...a) { super(...a) } } new B(3, 4).s`, "12"},
		{`JSON.stringify({a: 1, ...{b: 2, a: 3}, ...null, c: 4})`, `{"a":3,"b":2,"c":4}`},
		{`var x = [1]; x = [...x, 2]; x.join()`, "1,2"},
		{`var {a: {b: [c]}} = {a: {b: [42]}}; c`, "42"},
		{`let [x = 1, y = x] = []; x + y`, "2"},
		{`try { let [x = y, y] = []; } catch (e) { e.name }`, "ReferenceError"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestGenerators(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`function* g() { yield 1; yield 2; return 3 } var it = g(); [it.next().value, it.next().value, JSON.stringify(it.next()), JSON.stringify(it.next())].join()`, `1,2,{"value":3,"done":true},{"done":true}`},
		{`function* g() { var x = yield 1; var y = yield x * 2; return x + y } var it = g(); it.next(); it.next(5).value + "," + it.next(7).value`, "10,12"},
		{`function* g(n) { for (let i = 0; i < n; i++) yield i } [...g(4)].join()`, "0,1,2,3"},
		{`function* g() { yield* [1, 2]; var r = yield* h(); yield r } function* h() { yield 3; return 4 } [...g()].join()`, "1,2,3,4"},
		{`var log = []; function* g() { try { yield 1; yield 2 } finally { log.push("f") } } for (const x of g()) { log.push(x); break } log.join()`, "1,f"},
		{`function* g() { try { yield 1 } catch (e) { yield "caught " + e } } var it = g(); it.next(); it.throw("x").value`, "caught x"},
		{`function* g() { try { yield 1 } finally { yield "fin" } } var it = g(); it.next(); var r = it.return(9); r.value + "," + JSON.stringify(it.next())`, `fin,{"value":9,"done":true}`},
		{`function* g() { yield 1 } var it = g(); JSON.stringify(it.return(5)) + JSON.stringify(it.next())`, `{"value":5,"done":true}{"done":true}`},
		{`function* g() { yield 1 } var it = g(); try { it.throw(new Error("e")) } catch (e) { e.message + JSON.stringify(it.next()) }`, `e{"done":true}`},
		{`function* g() { it.next() } var it = g(); try { it.next() } catch (e) { e.name }`, "TypeError"},
		{`function* g() {} var it = g(); it[Symbol.iterator]() === it && Object.prototype.toString.call(it)`, "[object Generator]"},
		{`function* g() {} Object.getPrototypeOf(g()) === g.prototype && Object.getPrototypeOf(g.prototype) === Object.getPrototypeOf(function*(){}).prototype`, "true"},
		{`function* g() {} try { new g } catch (e) { e.name }`, "TypeError"},
		{`function* g(a = 1, ...r) { yield a; yield r.length; yield arguments.length } [...g(undefined, 2, 3)].join()`, "1,2,3"},
		{`var o = {*m() { yield this.k }, k: 4}; [...o.m()].join()`, "4"},
		{`class C { *[Symbol.iterator]() { yield 1; yield 2 } } [...new C].join()`, "1,2"},
		{`function* g() { var f = () => 5; yield f() } g().next().value`, "5"},
		{`function* fib() { let [a, b] = [0, 1]; for (;;) { yield a; [a, b] = [b, a + b] } } var r = []; for (const x of fib()) { if (x > 50) break; r.push(x) } r.join()`, "0,1,1,2,3,5,8,13,21,34"},
		{`function* g() { var x = 0; while (true) { x += yield x } } var it = g(); it.next(); it.next(2); it.next(3).value`, "5"},
		{`var log = []; function* inner() { try { yield 1; yield 2 } finally { log.push("inner") } } function* outer() { yield* inner() } var it = outer(); it.next(); it.return(7); log.join()`, "inner"},
		{`function* inner() { try { yield 1 } catch (e) { yield "in:" + e } } function* outer() { yield* inner() } var it = outer(); it.next(); it.throw("z").value`, "in:z"},
		{`function* g() { yield 1 } var it = g(); it.next(); it.next(); it.next().done`, "true"},
		{`function* g() { throw new Error("boom") } var it = g(); try { it.next() } catch (e) { e.message + it.next().done }`, "boomtrue"},
		{`function* g(x) { yield x } var a = g(1), b = g(2); b.next().value + a.next().value`, "3"},
		{`function* g() { yield yield 1 } var it = g(); it.next(); it.next(8).value`, "8"},
		{`function* g() { const fns = []; for (let i = 0; i < 2; i++) { fns.push(() => i); yield } yield fns[0]() + fns[1]() } var r; for (r of g()); r`, "1"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestClassFields(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`class A { x = 1; y = this.x + 1; static s = 5 } var a = new A; [a.x, a.y, A.s, Object.keys(a)].join()`, "1,2,5,x,y"},
		{`class A { #x = 3; get() { return this.#x } inc() { this.#x++; return this } } new A().inc().inc().get()`, "5"},
		{`class A { #x = 1; static has(o) { return #x in o } } [A.has(new A), A.has({})].join()`, "true,false"},
		{`class A { #x; static get(o) { return o.#x } } try { A.get({}) } catch (e) { e.name }`, "TypeError"},
		{`class A { #m() { return 7 } call() { return this.#m() } } new A().call()`, "7"},
		{`class A { #m() {} f() { this.#m = 1 } } try { new A().f() } catch (e) { e.name }`, "TypeError"},
		{`class A { #v = 0; get #p() { return this.#v } set #p(x) { this.#v = x * 2 } f() { this.#p = 4; return this.#p } } new A().f()`, "8"},
		{`class A { a = 1 } class B extends A { b = this.a + 1; constructor() { super(); this.c = this.b + 1 } } var b = new B; [b.a, b.b, b.c].join()`, "1,2,3"},
		{`class A { a = 1 } class B extends A { b = 2 } var b = new B; [b.a, b.b].join()`, "1,2"},
		{`var log = []; class A { constructor() { log.push("A") } } class B extends A { x = log.push("x") } new B; log.join()`, "A,x"},
		{`var i = 0; class A { [i++] = i; [i++] = i } var a = new A; JSON.stringify(a)`, `{"0":2,"1":2}`},
		{`class A { static #c = 0; static inc() { return ++A.#c } } A.inc(); A.inc()`, "2"},
		{`class A { static x = 1; static { this.y = this.x + 1 } static z = this.y + 1 } [A.x, A.y, A.z].join()`, "1,2,3"},
		{`class A { f = () => this; g = function () {}; ["h"] = function () {} } var a = new A; [a.f() === a, a.g.name, a.h.name].join()`, "true,g,h"},
		{`class A { x = 1; m() { return 2 } } class B extends A { y = super.m() } new B().y`, "2"},
		{`try { eval("class A { x = arguments }") } catch (e) { e.name }`, "SyntaxError"},
		{`try { eval("class A { m() { this.#y } }") } catch (e) { e.name }`, "SyntaxError"},
		{`class A { #x = 1; static f(o) { return o.#x } } class B extends A {} A.f(new B)`, "1"},
		{`class Outer { #x = "o"; f() { class Inner { g(o) { return o.#x } } return new Inner().g(this) } } new Outer().f()`, "o"},
		{`class A { #x = 1; f(o) { [o.#x] = [9]; return o.#x } } new A().f(new A)`, "9"},
		{`class A { #x = 2; f() { this.#x += 3; this.#x **= 2; return this.#x } } new A().f()`, "25"},
		{`function mk() { return class { #x = 1; static g(o) { return o.#x } } } var C1 = mk(), C2 = mk(); try { C1.g(new C2) } catch (e) { e.name }`, "TypeError"},
		{`class A { static #m() { return "sm" } static f() { return A.#m() } } A.f()`, "sm"},
		{`class A { 'quoted' = 1; 42 = 2 } var a = new A; [a.quoted, a[42]].join()`, "1,2"},
		{`var o = Object.freeze({}); class B { constructor(o) { return o } } class C extends B { #p = 1; static h(o) { return #p in o } } try { new C(o) } catch (e) { e.name + C.h(o) }`, "TypeErrorfalse"},
		{`class A { x = this.constructor.name } new A().x`, "A"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestSuperInArrows(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`class A { m() { return "A" } } class B extends A { m() { return (() => super.m() + "B")() } } new B().m()`, "AB"},
		{`class A { get v() { return this.k } } class B extends A { k = 3; f() { return () => () => super.v } } new B().f()()()`, "3"},
		{`class A { m() { return 1 } } class B extends A { m() { return eval("super.m()") + 1 } } new B().m()`, "2"},
		{`class A { m() { return 1 } } class B extends A { m() { return (() => eval("super['m']()"))() + 2 } } new B().m()`, "3"},
		{`class A { m() { return 5 } } class B extends A { x = super.m(); y = (() => super.m())() } var b = new B; b.x + b.y`, "10"},
		{`var o = { m() { return (() => super.toString === Object.prototype.toString)() } }; o.m()`, "true"},
		{`try { eval("() => super.x") } catch (e) { e.name }`, "SyntaxError"},
		{`try { eval("class A { static { return } }") } catch (e) { e.name }`, "SyntaxError"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

// evalLog runs src (jobs and all) and returns the global log joined.
func evalLog(t *testing.T, src string) string {
	t.Helper()
	rt := New()
	if _, err := rt.RunScript("test.js", "var log = [];\n"+src); err != nil {
		return "throw: " + err.Error()
	}
	v, err := rt.RunScript("log.js", "log.join()")
	if err != nil {
		return "throw: " + err.Error()
	}
	return show(rt, v)
}

func TestPromisesAndAsync(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`Promise.resolve(1).then(v => log.push(v)); log.push(0)`, "0,1"},
		{`new Promise((res, rej) => rej("no")).catch(e => log.push("c:" + e)).finally(() => log.push("f"))`, "c:no,f"},
		{`Promise.resolve(1).then(v => { throw v + 1 }).then(null, e => log.push(e))`, "2"},
		{`Promise.resolve().then(() => log.push("a1")).then(() => log.push("a2")); Promise.resolve().then(() => log.push("b1")).then(() => log.push("b2"))`, "a1,b1,a2,b2"},
		{`Promise.all([1, Promise.resolve(2), {then(r) { r(3) }}]).then(v => log.push(v.join("+")))`, "1+2+3"},
		{`Promise.allSettled([1, Promise.reject(2)]).then(r => log.push(r.map(x => x.status).join("/")))`, "fulfilled/rejected"},
		{`Promise.any([Promise.reject(1), Promise.reject(2)]).catch(e => log.push(e.name, e.errors.join("")))`, "AggregateError,12"},
		{`Promise.race([new Promise(() => {}), Promise.resolve("r")]).then(v => log.push(v))`, "r"},
		{`async function f(x) { var y = await x; log.push(y); return y * 2 } f(Promise.resolve(3)).then(v => log.push(v)); log.push("sync")`, "sync,3,6"},
		{`async function f() { log.push("in"); await null; log.push("after") } f(); log.push("out")`, "in,out,after"},
		{`async function f() { throw new Error("x") } f().catch(e => log.push(e.message))`, "x"},
		{`async function f() { try { await Promise.reject("r") } catch (e) { log.push("caught " + e) } finally { log.push("fin") } } f()`, "caught r,fin"},
		{`async function f(a = (() => { throw "p" })()) {} f().catch(e => log.push(e))`, "p"},
		{`var g = async () => { for (let i = 0; i < 3; i++) log.push(await i) }; g()`, "0,1,2"},
		{`class A { async m() { return this.k } k = 5 } new A().m().then(v => log.push(v))`, "5"},
		{`var o = { async m() { return await new Promise(r => r("ok")) } }; o.m().then(v => log.push(v))`, "ok"},
		{`async function f() {} log.push(Object.getPrototypeOf(f) === Object.getPrototypeOf(async () => {}), f() instanceof Promise, typeof f.prototype); try { new f } catch (e) { log.push(e.name) }`, "true,true,undefined,TypeError"},
		{`async function f() { return 1 } async function g() { return await f() + await f() } g().then(v => log.push(v))`, "2"},
		{`var p = Promise.resolve(); p.then(() => log.push(1)); (async () => { await p; log.push(2) })(); p.then(() => log.push(3))`, "1,2,3"},
		{`class P extends Promise {} var p = P.resolve(1).then(x => x); log.push(p instanceof P)`, "true"},
		{`var { promise, resolve } = Promise.withResolvers(); promise.then(v => log.push(v)); resolve(9)`, "9"},
		{`var p = new Promise(r => r()); var q = p.then(() => q); q.catch(e => log.push(e.name))`, "TypeError"},
		{`async function f() { var r = []; for (const p of [Promise.resolve(1), 2]) r.push(await p); return r } f().then(r => log.push(r.join("")))`, "12"},
		{`async function* g() { yield 1; yield await Promise.resolve(2); return 3 } (async () => { for await (const x of g()) log.push(x) })()`, "1,2"},
		{`async function* g() { yield 1; return 3 } var it = g(); it.next().then(r => log.push(r.value, r.done)); it.next().then(r => log.push(r.value, r.done)); it.next().then(r => log.push(r.value, r.done))`, "1,false,3,true,,true"},
		{`async function* g() { yield Promise.resolve("p") } g().next().then(r => log.push(r.value))`, "p"},
		{`(async () => { for await (const x of [Promise.resolve(1), 2]) log.push(x) })()`, "1,2"},
		{`async function* g() { try { yield 1; yield 2 } finally { log.push("fin") } } (async () => { for await (const x of g()) { log.push(x); break } log.push("after") })()`, "1,fin,after"},
		{`async function* inner() { yield 1; yield 2; return "r" } async function* outer() { var r = yield* inner(); yield r } (async () => { for await (const x of outer()) log.push(x) })()`, "1,2,r"},
		{`async function* g() { yield* [1, Promise.resolve(2)] } (async () => { for await (const x of g()) log.push(x) })()`, "1,2"},
		{`async function* g() { try { yield 1 } catch (e) { yield "c" + e } } var it = g(); it.next(); it.throw("x").then(r => log.push(r.value))`, "cx"},
		{`async function* g() { yield 1 } var it = g(); it.return(Promise.resolve(7)).then(r => log.push(r.value, r.done))`, "7,true"},
		{`async function* g() { throw new Error("e") } g().next().catch(e => log.push(e.message))`, "e"},
		{`async function* g() {} var p = Object.getPrototypeOf(g); log.push(Object.prototype.toString.call(g()), typeof g()[Symbol.asyncIterator], Object.getPrototypeOf(g.prototype) === p.prototype)`, "[object AsyncGenerator],function,true"},
		{`var o = { async *[Symbol.asyncIterator]() { yield "o" } }; (async () => { for await (const x of o) log.push(x) })()`, "o"},
		{`(async () => { try { for await (const x of { [Symbol.asyncIterator]() { return { next() { return Promise.reject("bad") } } } }) ; } catch (e) { log.push(e) } })()`, "bad"},
		// (what an await or a yield throws isn't assigned first)
		{`(async () => { let s = "was"; try { s = await Promise.reject("r") } catch (e) {} finally { log.push(s) } })()`, "was"},
		{`function* g() { let s = "was"; try { s = yield 1 } finally { log.push(s) } } var it = g(); it.next(); try { it.throw("t") } catch (e) {}; var it2 = g(); it2.next(); it2.return("r")`, "was,was"},
	} {
		got := evalLog(t, c.src)
		if strings.HasPrefix(c.want, "throw:") {
			if !strings.Contains(got, strings.TrimPrefix(c.want, "throw: ")) {
				t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
			}
			continue
		}
		if got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestNewTargetAndOptionalChains(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`function F() { return new.target === F } [new F() instanceof F, F()].join()`, "true,false"},
		{`function F() { this.x = new.target } typeof new F().x + "," + typeof F.call({})`, "function,undefined"},
		{`function F() { return (() => new.target)() === F ? {ok: 1} : {} } new F().ok`, "1"},
		{`class A { constructor() { this.nt = new.target.name } } class B extends A {} [new A().nt, new B().nt].join()`, "A,B"},
		{`function F() { return eval("new.target") === F ? {e: 1} : {} } new F().e`, "1"},
		{`try { eval("new.target") } catch (e) { e.name }`, "SyntaxError"},
		{`class A { f = new.target } String(new A().f)`, "undefined"},
		{`var o = null; [o?.x, o?.x.y.z, o?.[1], o?.(), typeof o?.m()].join()`, ",,,,undefined"},
		{`var o = {a: {b: 2}, f() { return this.k }, k: 7}; [o?.a.b, o.a?.b, o?.["a"]?.b, o.f?.(), o?.f(), o.g?.()].join()`, "2,2,2,7,7,"},
		{`var n = 0; var o = null; o?.[n++]; o?.m(n++); n`, "0"},
		{`var o = {a: null}; [delete o?.a, delete o.b?.c, "a" in o].join()`, "true,true,false"},
		{`var o = {a: {b: 1}}; (o?.a).b`, "1"},
		{`class A { #x = 3; static g(o) { return o?.#x } } [A.g(new A), A.g(null)].join()`, "3,"},
		{`var o = {m() { return this === o }}; [o?.m(), (o?.m)(), o.m?.()].join()`, "true,true,true"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestTaggedTemplatesAndArrowSuper(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"function tag(s, ...v) { return s.join('|') + ':' + v.join() } tag`a${1}b${2}c`", "a|b|c:1,2"},
		{"function tag(s) { return s.raw[0] + '/' + s[0] } tag`x\\ny`", "x\\ny/x\ny"},
		{"function tag(s) { return s[0] === undefined && s.raw[0] === '\\\\u{' } tag`\\u{`", "true"},
		{"function tag(s) { return s } function f() { return tag`x` } var a = f(), b = f(); [a === b, Object.isFrozen(a), Object.isFrozen(a.raw), Array.isArray(a)].join()", "true,true,true,true"},
		{"var o = { k: 3, t(s, v) { return this.k + v } }; o.t`${4}`", "7"},
		{"function tag(s) { return s.length } tag``", "1"},
		{"var t = s => s[0]; t`a``b`", "throw: TypeError: t(...) is not a function"},
		{`class A { constructor(x) { this.x = x } } class B extends A { constructor() { var f = () => super(5); f() } } new B().x`, "5"},
		{`class A {} class B extends A { constructor() { var f = () => super(); f(); try { f() } catch (e) { this.e = e.name } } } new B().e`, "ReferenceError"},
		{`class A { constructor() { this.nt = new.target.name } } class B extends A { constructor() { (() => super())() } } new B().nt`, "B"},
		{`class A {} class B extends A { y = 2; constructor() { (() => super())(); this.z = this.y + 1 } } new B().z`, "3"},
		{`class A { constructor(...a) { this.n = a.length } } class B extends A { constructor() { (() => super(...[1, 2]))() } } new B().n`, "2"},
	} {
		got := eval(t, c.src)
		if strings.HasPrefix(c.want, "throw:") {
			if !strings.HasPrefix(got, "throw: TypeError") {
				t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
			}
			continue
		}
		if got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestSuperSetAndMore(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`class A {} class B extends A { m() { super.x = 1; return [this.x, A.prototype.x].join() } } new B().m()`, "1,"},
		{`class A { set x(v) { this.y = v * 2 } } class B extends A { m() { super.x = 3; return this.y } } new B().m()`, "6"},
		{`var o = { m() { super.k = 4; super["j"] += "s"; return this.k + this.j } }; o.j = "o"; o.m()`, "4undefineds"},
		{`class A { get v() { return 1 } } class B extends A { v2 = 0; m() { super.v2++; return this.v2 } } new B().m()`, "NaN"},
		{`class C { f = () => { super.p = "t" } } var c = new C; c.f(); c.p`, "t"},
		{`class A { m() { [super.a, super.b] = [1, 2]; return this.a + this.b } } new A().m()`, "3"},
		{`try { eval("({__proto__: 1, __proto__: 2})") } catch (e) { e.name }`, "SyntaxError"},
		{`var r; ({__proto__: r, __proto__: r} = {}); "ok"`, "ok"},
		{`try { eval("class C { #x; m() { const {#x: x} = this } }") } catch (e) { e.name }`, "SyntaxError"},
		{`var x = "outer"; class C { static { var x = "first" } static { this.v = x } } C.v`, "outer"},
		{`class C { static { this.a = 1 } static b = this.a + 1 } C.b`, "2"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestMapSetReflect(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`var m = new Map([[1, "a"], ["1", "b"]]); m.set(NaN, "n").set(-0, "z"); [m.get(1), m.get("1"), m.get(NaN), m.get(0), m.size, m.has(+0)].join()`, "a,b,n,z,4,true"},
		{`var m = new Map([[1, 1], [2, 2], [3, 3]]); m.delete(2); [...m.keys()].join() + "|" + [...m].join(";")`, "1,3|1,1;3,3"},
		{`var s = new Set([1, 2, 2, "2", 1.0]); [s.size, [...s].join()].join()`, "3,1,2,2"},
		{`var s = new Set([1, 2, 3]), out = []; for (var x of s) { out.push(x); if (x === 1) { s.delete(2); s.add(4) } } out.join()`, "1,3,4"},
		{`var m = new Map(); for (var i = 0; i < 1000; i++) m.set(i, i); for (var i = 0; i < 990; i++) m.delete(i); var it = m.keys(); it.next(); for (var i = 0; i < 2000; i++) { m.set("k" + i, 1); m.delete("k" + i) } [it.next().value, m.size].join()`, "991,10"},
		{`var s = new Set([1, 2]), it = s.values(); it.next(); s.clear(); s.add(5); it.next().value`, "5"},
		{`var out = []; new Map([["a", 1]]).forEach(function (v, k, m) { out.push(k, v, m instanceof Map, this.x) }, {x: 9}); out.join()`, "a,1,true,9"},
		{`Object.prototype.toString.call(new Map().entries()) + Object.prototype.toString.call(new Set)`, "[object Map Iterator][object Set]"},
		{`class M extends Map { constructor(e) { super(e); this.k = 1 } } var m = new M([[1, 2]]); [m.get(1), m.k, m instanceof Map].join()`, "2,1,true"},
		{`try { Map() } catch (e) { e.name }`, "TypeError"},
		{`try { Map.prototype.get.call(new Set, 1) } catch (e) { e.name }`, "TypeError"},
		{`var g = Map.groupBy([1, 2, 3, 4], x => x % 2); [g.get(1).join(), g.get(0).join()].join("|")`, "1,3|2,4"},
		{`var k = {}, w = new WeakMap([[k, 1]]); [w.get(k), w.has({}), w.delete(k), w.has(k)].join()`, "1,false,true,false"},
		{`try { new WeakMap().set(1, 1) } catch (e) { e.name }`, "TypeError"},
		{`var ws = new WeakSet, o = {}; ws.add(o); [ws.has(o), ws.has(Symbol()), new WeakSet().add(Symbol("x")) instanceof WeakSet].join()`, "true,false,true"},
		{`try { new WeakSet().add(Symbol.for("r")) } catch (e) { e.name }`, "TypeError"},
		{`var o = {}; [Reflect.defineProperty(o, "x", {value: 1}), Reflect.defineProperty(o, "x", {value: 2}), o.x].join()`, "true,false,1"},
		{`var o = Object.freeze({a: 1}); [Reflect.set(o, "a", 2), Reflect.deleteProperty(o, "a"), Reflect.set({}, "b", 3)].join()`, "false,false,true"},
		{`var o = { get x() { return this.y } }; Reflect.get(o, "x", {y: 7})`, "7"},
		{`var r = {}; Reflect.set({ set x(v) { this.v = v } }, "x", 4, r); r.v`, "4"},
		{`var s = Symbol("s"); Reflect.ownKeys({b: 1, 1: 0, [s]: 2, a: 3}).map(String).join()`, "1,b,a,Symbol(s)"},
		{`class A { constructor() { this.nt = new.target } } class B {} var o = Reflect.construct(A, [], B); [o instanceof B, o.nt === B].join()`, "true,true"},
		{`Reflect.apply(Math.max, null, [1, 5, 3]) + Reflect.has({a: 1}, "a") + Reflect.has([], "length")`, "7"},
		{`try { Reflect.get(1, "x") } catch (e) { e.name }`, "TypeError"},
		{`var a = [1, 2, 3]; [Reflect.set(a, "length", 1), a.length, Reflect.getPrototypeOf(a) === Array.prototype, Reflect.isExtensible(a), Reflect.preventExtensions(a), Reflect.isExtensible(a)].join()`, "true,1,true,true,true,false"},
		{`Object.prototype.toString.call(Reflect)`, "[object Reflect]"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestProxy(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`var log = []; var p = new Proxy({a: 1}, { get(t, k, r) { log.push(String(k)); return k in t ? t[k] * 10 : "none" } }); [p.a, p.b, p["a"]].join() + "|" + log.join()`, "10,none,10|a,b,a"},
		{`var p = new Proxy({}, { set(t, k, v) { t[k] = v * 2; return true } }); p.x = 3; p.x`, "6"},
		{`"use strict"; var p = new Proxy({}, { set() { return false } }); try { p.x = 1; "no" } catch (e) { e.name }`, "TypeError"},
		{`var p = new Proxy({}, { set() { return false } }); p.x = 1; p.x`, "undefined"},
		{`var p = new Proxy({}, { has(t, k) { return k === "magic" } }); ["magic" in p, "other" in p].join()`, "true,false"},
		{`var p = new Proxy({a: 1, b: 2}, { deleteProperty(t, k) { return k !== "a" && delete t[k] } }); [delete p.a, delete p.b, Object.keys(p).join()].join()`, "false,true,a"},
		{`var p = new Proxy({}, { ownKeys() { return ["z", "y"] }, getOwnPropertyDescriptor(t, k) { return {value: k, enumerable: true, configurable: true} } }); Object.keys(p).join() + JSON.stringify(Object.assign({}, p))`, `z,y{}`},
		{`var proto = new Proxy({}, { get(t, k, r) { return "inherited " + String(k) } }); var o = Object.create(proto); o.own = 1; [o.own, o.foo].join()`, "1,inherited foo"},
		{`var r; var proto = new Proxy({}, { set(t, k, v, recv) { r = recv; return true } }); var o = Object.create(proto); o.x = 1; [r === o, o.hasOwnProperty("x")].join()`, "true,false"},
		{`var f = new Proxy(function (a, b) { return a + b }, { apply(t, th, args) { return t(...args) * 10 } }); [f(1, 2), typeof f].join()`, "30,function"},
		{`class A { constructor(x) { this.x = x } } var P = new Proxy(A, { construct(t, args, nt) { return new t(args[0] + 1) } }); new P(1).x`, "2"},
		{`var P = new Proxy(class { constructor() { this.v = new.target.name } }, {}); class B extends P {} new B().v`, "B"},
		{`var {proxy, revoke} = Proxy.revocable({a: 1}, {}); var a = proxy.a; revoke(); try { proxy.a } catch (e) { a + e.name }`, "1TypeError"},
		{`var p = new Proxy([1, 2], {}); [Array.isArray(p), Object.prototype.toString.call(p), JSON.stringify(p), p.length].join()`, "true,[object Array],[1,2],2"},
		{`var t = {}; Object.defineProperty(t, "c", {value: 1}); var p = new Proxy(t, { get() { return 2 } }); try { p.c } catch (e) { e.name }`, "TypeError"},
		{`var p = new Proxy({}, { getPrototypeOf() { return Array.prototype } }); [p instanceof Array, Object.getPrototypeOf(p) === Array.prototype].join()`, "true,true"},
		{`var keys = []; for (var k in new Proxy({a: 1, b: 2}, { ownKeys(t) { return ["b", "a"] } })) keys.push(k); keys.join()`, "b,a"},
		{`var p = new Proxy({}, { defineProperty(t, k, d) { t[k] = "via " + d.value; return true } }); Object.defineProperty(p, "x", {value: 1}); p.x`, "via 1"},
		{`var p = new Proxy({}, {}); p.a = 1; Object.freeze(p); [Object.isFrozen(p), Reflect.set(p, "a", 2), p.a].join()`, "true,false,1"},
		{`try { Proxy({}, {}) } catch (e) { e.name }`, "TypeError"},
		{`[Proxy.prototype, Proxy.length, typeof Proxy.revocable].join()`, ",2,function"},
		{`var o = {}; o.__proto__ = Array.prototype; [o instanceof Array, ({}).__proto__ === Object.prototype].join()`, "true,true"},
		{`[Object.entries({a: 1, b: 2}).join(";"), Object.values({x: 3}).join(), Object.fromEntries([["k", 5]]).k, Object.hasOwn({q: 1}, "q")].join("|")`, "a,1;b,2|3|5|true"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestRegExp(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`/b(c)/.exec("abcd").join() + "|" + /b(c)/.exec("abcd").index`, "bc,c|1"},
		{`var r = /a/g; [r.test("aa"), r.lastIndex, r.test("aa"), r.lastIndex, r.test("aa"), r.lastIndex].join()`, "true,1,true,2,false,0"},
		{`"a1b22c333".match(/\d+/g).join()`, "1,22,333"},
		{`"a-b-c".replace(/-/g, "+")`, "a+b+c"},
		{`"john smith".replace(/(\w+)\s(\w+)/, "$2, $1")`, "smith, john"},
		{`"2020-01-02".replace(/(?<y>\d+)-(?<m>\d+)-(?<d>\d+)/, "$<d>/$<m>/$<y>")`, "02/01/2020"},
		{`"abc".replace(/b/, (m, i, s) => "[" + m + i + s + "]")`, "a[b1abc]c"},
		{`"a,b;c".split(/[,;]/).join("|")`, "a|b|c"},
		{`"a1b2c".split(/(\d)/).join("|")`, "a|1|b|2|c"},
		{`"abc".split(/(?:)/).join()`, "a,b,c"},
		{`"xAbx".search(/ab/i)`, "1"},
		{`[..."a1b2".matchAll(/\d/g)].map(m => m[0] + m.index).join()`, "11,23"},
		{`String(/a\/b/g) + " " + new RegExp("a/b", "gi").source + " " + new RegExp("").source`, `/a\/b/g a\/b (?:)`},
		{`/x/dgimsy.flags + " " + new RegExp("x", "uv".slice(0, 1)).flags`, "dgimsy u"},
		{`var m = /(?<w>o)/d.exec("foo"); m.indices[0].join() + "|" + m.indices.groups.w.join() + "|" + m.groups.w`, "1,2|1,2|o"},
		{`try { new RegExp("(") } catch (e) { e.name }`, "SyntaxError"},
		{`try { eval("/(/") } catch (e) { e.name }`, "SyntaxError"},
		{`try { new RegExp("a", "gg") } catch (e) { e.name }`, "SyntaxError"},
		{`var r = /a/; [RegExp(r) === r, new RegExp(r) === r, new RegExp(r, "g").flags].join()`, "true,false,g"},
		{`function f() { return /x/ } f() === f()`, "false"},
		{`var r = /a/y; [r.test("ba"), r.lastIndex = 1, r.test("ba")].join()`, "false,1,true"},
		{`"😀x".match(/./u)[0].length + "," + "😀x".match(/./)[0].length`, "2,1"},
		{`"aaa".replaceAll("a", "$&$&") + "," + "a.b.c".replaceAll(".", "") + "," + "xax".replaceAll(/a/g, "b")`, "aaaaaa,abc,xbx"},
		{`try { "a".replaceAll(/a/, "") } catch (e) { e.name }`, "TypeError"},
		{`class R extends RegExp { exec(s) { return null } } [new R("a").test("a"), "a".replace(new R("a"), "b")].join()`, "false,a"},
		{`var o = { [Symbol.replace](s, r) { return "custom " + s + r } }; "x".replace(o, "!")`, "custom x!"},
		{`"$1".replace("$1", "[$1]") + "|" + "abc".replace("b", "$'$` + "`" + `")`, "[$1]|acac"},
		{`Object.prototype.toString.call(/a/) + RegExp.prototype.global + RegExp.prototype.source`, "[object RegExp]undefined(?:)"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestStringUnicode(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`["a", "B", "c"].sort((x, y) => x.localeCompare(y)).join()`, "a,B,c"},
		{`"ö".localeCompare("ö")`, "0"},
		{`"ͅΣ".toLowerCase() === "ͅσ"`, "true"},
		{`"ᾼΣ".toLowerCase() === "ᾳς"`, "true"},
		{`"AΣB".toLowerCase() === "aσb"`, "true"},
		{`"ß".toUpperCase() + "İ".toLowerCase().length`, "SS2"},
		{`String(Math)`, "[object Math]"},
		{`String.fromCodePoint(0x1F600).length + String.raw` + "`a\\n${1}b`", `2a\n1b`},
		{`"abc".at(-1) + "é".normalize() + "\ud800".isWellFormed()`, "cé" + "false"},
		{`/(?<x>a)|(?<x>b)/.exec("b").groups.x`, "b"},
		{`/(?i:a)(?s:.)/i.test("A\n")`, "true"},
		{`/b{9007199254740991}/u.test("b")`, "false"},
		{`/\p{RGI_Emoji}/v.test("👍🏽")`, "true"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestDate(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`new Date(0).toISOString()`, "1970-01-01T00:00:00.000Z"},
		{`new Date(Date.UTC(2020, 1, 29, 12, 30, 15, 250)).toISOString()`, "2020-02-29T12:30:15.250Z"},
		{`Date.UTC(2020, 12, 1) === Date.UTC(2021, 0, 1)`, "true"},
		{`new Date(Date.UTC(-1, 0, 1)).toISOString() + " " + new Date(8.64e15).toISOString()`, "-000001-01-01T00:00:00.000Z +275760-09-13T00:00:00.000Z"},
		{`new Date(8.64e15 + 1).getTime()`, "NaN"},
		{`Date.parse("2001-02-03T04:05:06.789Z")`, "981173106789"},
		{`Date.parse("2001-02-03T04:05:06+01:00") === Date.UTC(2001, 1, 3, 3, 5, 6)`, "true"},
		{`Date.parse("Sat, 03 Feb 2001 04:05:06 GMT") === Date.UTC(2001, 1, 3, 4, 5, 6)`, "true"},
		{`isNaN(Date.parse("nope"))`, "true"},
		{`new Date(Date.UTC(2001, 1, 3, 4, 5, 6)).toUTCString()`, "Sat, 03 Feb 2001 04:05:06 GMT"},
		{`var d = new Date(2001, 1, 3, 4, 5, 6); [d.getFullYear(), d.getMonth(), d.getDate(), d.getHours(), d.getMinutes(), d.getSeconds(), d.getDay()].join()`, "2001,1,3,4,5,6,6"},
		{`var d = new Date(2001, 0, 31); d.setMonth(1); d.getMonth() + "/" + d.getDate()`, "2/3"},
		{`var d = new Date(NaN); [d.setDate(1), d.setFullYear(2000) === new Date(2000, 0, 1).getTime()].join()`, "NaN,true"},
		{`var d = new Date(0); d.setUTCHours(25); d.toISOString()`, "1970-01-02T01:00:00.000Z"},
		{`String(new Date(NaN)) + " " + JSON.stringify({d: new Date(0), n: new Date(NaN)})`, `Invalid Date {"d":"1970-01-01T00:00:00.000Z","n":null}`},
		{`typeof (new Date(0) + 1) + " " + typeof (new Date(0) - 1) + " " + (new Date(5) - new Date(2))`, "string number 3"},
		{`Object.prototype.toString.call(new Date) + typeof Date() + (Date.now() > 1.6e12)`, "[object Date]stringtrue"},
		{`new Date(new Date(7)).getTime() + new Date(99, 0).getFullYear()`, "2006"},
		{`try { new Date(NaN).toISOString() } catch (e) { e.name }`, "RangeError"},
		{`try { Date.prototype.getTime.call({}) } catch (e) { e.name }`, "TypeError"},
		{`/^\w{3} \w{3} \d\d \d{4} \d\d:\d\d:\d\d GMT[+-]\d{4}/.test(String(new Date(0)))`, "true"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestNumberMathURI(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`[(2.5).toFixed(0), (1.005).toFixed(2), (0.5).toFixed(0), (-1.5).toFixed(0), (1e21).toFixed(2)].join()`, "3,1.00,1,-2,1e+21"},
		{`[(123.456).toExponential(2), (0).toExponential(), (123).toPrecision(2), (0.00001234).toPrecision(2)].join()`, "1.23e+2,0e+0,1.2e+2,0.000012"},
		{`[Number.isFinite(1), Number.isFinite("1"), Number.isSafeInteger(2**53), Number.parseInt === parseInt].join()`, "true,false,false,true"},
		{`[Math.imul(0xffffffff, 5), Math.clz32(1), Math.fround(5.5), Math.hypot(3, 4), Math.hypot(), Math.f16round(5.0005)].join()`, "-5,31,5.5,5,0,5"},
		{`[Math.sumPrecise([1e20, 0.1, -1e20]), Object.is(Math.sumPrecise([]), -0)].join()`, "0.1,true"},
		{`[Math.sinh(0), Math.atanh(0.5).toFixed(4), Math.log1p(0), Math.expm1(0)].join()`, "0,0.5493,0,0"},
		{`encodeURIComponent("a b&c/é😀") + " " + encodeURI("http://x/a b?c=d#e")`, "a%20b%26c%2F%C3%A9%F0%9F%98%80 http://x/a%20b?c=d#e"},
		{`decodeURIComponent("%F0%9F%98%80%26") + decodeURI("%26%41")`, "😀&%26A"},
		{`try { decodeURI("%E0%A4%A") } catch (e) { e.name }`, "URIError"},
		{`try { encodeURI("\uD800") } catch (e) { e.name }`, "URIError"},
		{`escape("a bĀ") + unescape("%u0100%41%zz")`, "a%20b%u0100ĀA%zz"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestBuiltinGaps(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`var a = []; Object.defineProperty(a, "0", {writable: true, configurable: false}); a[0] = 5; [delete a[0], a[0]].join()`, "false,5"},
		{`var l = []; JSON.parse('{"a":1.0,"b":["x",-0,{}],"a":2}', function (k, v, c) { l.push(k + ":" + c.source); return v }); l.join()`, `a:2,0:"x",1:-0,2:undefined,b:undefined,:undefined`},
		{`var l = []; JSON.parse("[1,2,3]", function (k, v, c) { if (k === "0") this[1] = 9; l.push(c.source); return v }); l.join()`, "1,,3,"},
		{`[new Error("m", {cause: 1}).cause, "cause" in new Error("m"), Error.isError(new TypeError), Error.isError({})].join()`, "1,false,true,false"},
		{`[Object.getPrototypeOf(AggregateError) === Error, Object.getPrototypeOf(AggregateError.prototype) === Error.prototype].join()`, "true,true"},
		{`var O = { [Symbol.hasInstance](v) { return v === 1 } }; [1 instanceof O, 2 instanceof O, [] instanceof Array, Function.prototype[Symbol.hasInstance].call(Array, [])].join()`, "true,false,true,true"},
		{`try { ({}) instanceof {} } catch (e) { e.name }`, "TypeError"},
		{`class O extends Object { constructor() { super(1) } } typeof new O() + (new O() instanceof O)`, "objecttrue"},
		{`var p = new Proxy({}, { getOwnPropertyDescriptor() { throw 7 } }); try { p.__lookupGetter__("x") } catch (e) { e }`, "7"},
		{`class A { constructor() {} m() {} } String(A)`, "class A { constructor() {} m() {} }"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestArrayMore(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`[1, 2, 3].at(-1) + "," + [1, [2, [3, [4]]]].flat(Infinity).join("") + "," + [1, 2].flatMap(x => [x, x * 2]).join("")`, "3,1234,1224"},
		{`[1, 2, 3, 4, 5].copyWithin(0, 3).join("") + "," + [1, 2, 3].findLast(x => x < 3) + [1, 2, 3].findLastIndex(x => x > 5)`, "45345,2-1"},
		{`var a = [3, 1, 2]; [a.toSorted().join(""), a.toReversed().join(""), a.toSpliced(1, 1, 9, 9).join(""), a.with(-1, 0).join(""), a.join("")].join()`, "123,213,3992,310,312"},
		{`class A extends Array {} var a = new A(1, 2, 3); [a.map(x => x) instanceof A, a.filter(Boolean) instanceof A, a.slice() instanceof A, a.concat() instanceof A, [].map.call(a, x => x).constructor === A].join()`, "true,true,true,true,true"},
		{`var a = [1]; a.constructor = { [Symbol.species]: function (n) { return { length: 0, n } } }; JSON.stringify(a.map(x => x * 2))`, `{"0":2,"length":0,"n":1}`},
		{`var s = { length: 2, 0: "a", 1: "b", [Symbol.isConcatSpreadable]: true }; [].concat(s, [1], 2).join("")`, "ab12"},
		{`try { Object.defineProperty([], "length", { value: -1 }) } catch (e) { e.name }`, "RangeError"},
		{`try { Object.freeze([]).push() } catch (e) { e.name }`, "TypeError"},
		{`Array.prototype[Symbol.unscopables].flat + "," + Object.getPrototypeOf(Array.prototype[Symbol.unscopables])`, "true,null"},
		{`class B extends Array {} B.of(1, 2) instanceof B`, "true"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestIteratorHelpers(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`function* g() { yield 1; yield 2; yield 3; yield 4 } g().map(x => x * 2).filter(x => x > 2).toArray().join()`, "4,6,8"},
		{`function* g() { let i = 0; while (true) yield i++ } g().drop(2).take(3).toArray().join()`, "2,3,4"},
		{`[[1, 2], [3]].values().flatMap(x => x).toArray().join() + "|" + [1, 2, 3].values().reduce((a, b) => a + b)`, "1,2,3|6"},
		{`var it = [1, 2, 3].values(); [it.some(x => x == 2), it.next().value].join()`, "true,3"},
		{`Iterator.from({ next() { return { done: this.n > 2, value: this.n++ } }, n: 0 }).toArray().join()`, "0,1,2"},
		{`Iterator.concat([1], new Set([2, 3])).toArray().join()`, "1,2,3"},
		{`[typeof Iterator, Object.prototype.toString.call([].values()), Object.prototype.toString.call([].values().map(x => x))].join()`, "function,[object Array Iterator],[object Iterator Helper]"},
		{`try { new Iterator() } catch (e) { e.name }`, "TypeError"},
		{`class I extends Iterator {} new I() instanceof Iterator`, "true"},
		{`var closed = 0; var it = { next() { return { value: 1, done: false } }, return() { closed++; return {} }, __proto__: Iterator.prototype }; var m = it.map(x => x); m.next(); m.return(); closed`, "1"},
		{`try { [].values().take(-1) } catch (e) { e.name }`, "RangeError"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestTypedArrays(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`var a = new Uint8Array([1, 2, 300]); a[1] = -1; [a.length, a.join(), a[5], 5 in a, a.byteLength].join("|")`, "3|1,255,44||false|3"},
		{`var b = new ArrayBuffer(8); var f = new Float64Array(b); f[0] = 1.5; var d = new DataView(b); [d.getUint8(6), d.getFloat64(0, true)].join()`, "248,1.5"},
		{`var a = new Int16Array([5, -3, 10]); a.sort(); a.join() + "|" + a.map(x => x * 2).join() + "|" + Object.prototype.toString.call(a)`, "-3,5,10|-6,10,20|[object Int16Array]"},
		{`var a = new Float32Array(4); a.set([1, 2], 1); [...a.subarray(1, 3)].join() + "|" + Array.from(a.entries()).length`, "1,2|4"},
		{`var a = new Uint8ClampedArray([1.5, 2.5, 300, -5]); a.join()`, "2,2,255,0"},
		{`var a = new Float16Array([1/3, 65520, 1e-8]); a.join()`, "0.333251953125,Infinity,0"},
		{`var b = new ArrayBuffer(4, { maxByteLength: 16 }); var a = new Uint8Array(b); b.resize(8); a.length + "," + b.resizable`, "8,true"},
		{`var b = new ArrayBuffer(4); var c = b.transfer(8); [b.detached, b.byteLength, c.byteLength].join()`, "true,0,8"},
		{`var a = new Int8Array(2); a["-0"] = 5; a[1.5] = 6; Object.keys(a).join() + "|" + a["-0"] + "|" + Reflect.ownKeys(a).length`, "0,1|undefined|2"},
		{`try { Object.freeze(new Uint8Array(1)) } catch (e) { e.name }`, "TypeError"},
		{`class M extends Uint8Array {} var m = new M(2); [m instanceof Uint8Array, m.map(x => x) instanceof M, Uint8Array.BYTES_PER_ELEMENT].join()`, "true,true,1"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

func TestBigInt(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`[2n ** 64n, -7n / 2n, -7n % 2n, 1n << 70n, -9n >> 1n, 5n & -2n, ~0n, -(3n)].join()`, "18446744073709551616,-3,-1,1180591620717411303424,-5,4,-1,-3"},
		{`[typeof 1n, 1n == 1, 1n === 1, 2n > 1, 1n < "2", 0n ? 1 : 0, 10n == "10", String(255n)].join()`, "bigint,true,false,true,true,0,true,255"},
		{`[BigInt("0x10"), BigInt(" 12 "), BigInt(true), BigInt(1e21), (255n).toString(16), BigInt.asIntN(8, 255n), BigInt.asUintN(8, -1n)].join()`, "16,12,1,1000000000000000000000,ff,-1,255"},
		{`var r = []; for (var x of [() => 1n + 1, () => +1n, () => BigInt(1.5), () => JSON.stringify(1n), () => 1n >>> 0n, () => 1n / 0n]) try { x() } catch (e) { r.push(e.name) } r.join()`, "TypeError,TypeError,RangeError,TypeError,TypeError,RangeError"},
		{`var x = 5n; x++; x += 2n; [x, Number(x), new Map([[1n, "a"]]).get(1n), [1n, 2n].includes(2n), Object(3n) + 1n, {1n: 2}[1]].join()`, "8,8,a,true,4,2"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

// Math.random is seeded afresh for each runtime: pages that make ids or
// tokens from it mustn't get the same ones on every load.
func TestMathRandomSeeded(t *testing.T) {
	src := `var s = ""; for (var i = 0; i < 4; i++) s += Math.random() + ","; s`
	if a, b := eval(t, src), eval(t, src); a == b {
		t.Errorf("two runtimes gave the same sequence: %s", a)
	}
}

// A proxy whose target's prototype is the proxy (a chain the cycle
// check doesn't see through), or a chain of proxies too long, ends in a
// RangeError, as browsers' do (pages test for it), not Go's stack
// overflowing.
func TestProxyRecursion(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`var t = {}, p = new Proxy(t, {}); Object.setPrototypeOf(t, p);
try { p.x; "no" } catch (e) { e instanceof RangeError }`, "true"},
		{`var t = {}, p = new Proxy(t, {}); Object.setPrototypeOf(t, p);
try { "x" in p; "no" } catch (e) { e instanceof RangeError }`, "true"},
		{`var t = {}, p = new Proxy(t, {}); Object.setPrototypeOf(t, p);
try { p.x = 1; "no" } catch (e) { e instanceof RangeError }`, "true"},
		{`var p = {}; for (var i = 0; i < 100000; i++) p = new Proxy(p, {});
try { Object.keys(p); "no" } catch (e) { e instanceof RangeError }`, "true"},
		{`var p = function () { return 7 }; for (var i = 0; i < 100; i++) p = new Proxy(p, {}); p()`, "7"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s: got %s", c.src, got)
		}
	}
}

// An error's stack has the builtins' frames in it, named as V8 names
// them (the receiver's type, or "new"), but not its constructor's own.
func TestNativeFrames(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`var s; try { Object.create(function f() {}).toString() } catch (e) { s = e.stack } s.split("\n")[1]`, "    at Function.toString (<anonymous>)"},
		{`var s; try { Object.create(new Proxy(Math.random, {})).toString() } catch (e) { s = e.stack } s.split("\n")[1]`, "    at Object.toString (<anonymous>)"},
		{`var s; try { Math.random instanceof Math.random } catch (e) { s = e.stack } s.split("\n").slice(0, 2).join("|")`,
			"TypeError: Function has non-object prototype 'undefined' in instanceof check|    at [Symbol.hasInstance] (<anonymous>)"},
		{`var s; try { var p = new Proxy(Math.random, {}); p instanceof p } catch (e) { s = e.stack } s.split("\n")[1]`, "    at [Symbol.hasInstance] (<anonymous>)"},
		{`var s; function g() { [1].map(function h() { throw new Error("x") }) } try { g() } catch (e) { s = e.stack } s.split("\n").slice(1, 4).join("|")`,
			"    at h (test.js:1:52)|    at Array.map (<anonymous>)|    at g (test.js:1:27)"},
		{`new Error("x").stack.split("\n")[1]`, "    at test.js:1:1"},
		{`var s; try { new Promise(function () { throw new Error("y") }) } catch (e) {} new Promise(function (res) { s = new Error("z").stack }); s.split("\n")[2]`, "    at new Promise (<anonymous>)"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.src, got, c.want)
		}
	}
}
