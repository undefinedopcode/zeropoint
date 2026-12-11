package sobek

import "testing"

// Arguments objects only read aren't made, and read the same.
func TestArgsUnmade(t *testing.T) {
	r := New()
	v, err := r.RunString(`
var out = [];
function sum() { var t = 0; for (var i = 0; i < arguments.length; i++) t += arguments[i]; return t; }
function mapped(a, b) { a = 10; var r = [arguments[0], arguments[1], arguments[2], arguments.length]; b = 20; r.push(arguments[1]); return r.join("/"); }
function past(a) { var i = 3, k = "callee", l = "length"; return [arguments[i], typeof arguments[k], arguments[l], arguments[-1]].join("/"); }
function strict0() { "use strict"; var t = 0; for (var i = 0; i < arguments.length; i++) t += arguments[i]; return t; }
function strict1(a) { "use strict"; a = 9; var z = 0; return [arguments[z], arguments.length].join("/"); }
function tdz() { var r; try { r = arguments[q]; } catch (e) { r = e.name } let q = 0; return r + arguments[q]; }
out.push(sum(1, 2, 3), sum(), mapped(1), mapped(1, 2, 3), past(1), past(1, 2, 3, 4), strict0(4, 5), strict1(1, 2), tdz(7));
Object.prototype[5] = "proto";
var n = 0;
Object.defineProperty(Object.prototype, 6, {get() { n++; return "g" }, configurable: true});
function far() { var i = 5, j = 6; return arguments[i] + arguments[j] + arguments.length; }
out.push(far(1), n);
delete Object.prototype[5]; delete Object.prototype[6];
out.join(" ")`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "6 0 10///1/ 10/2/3/3/20 /function/1/ 4/function/4/ 9 1/2 ReferenceError7 protog1 1"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// They're not made.
	p, _ := Compile("", `function sum() { var t = 0; for (var i = 0; i < arguments.length; i++) t += arguments[i]; return t; }`, false)
	for _, ins := range p.code {
		if nf, ok := ins.(*newFunc); ok {
			for _, c := range nf.prg.code {
				if _, ok := c.(createArgsMapped); ok {
					t.Errorf("sum's arguments are made")
				}
			}
		}
	}
}

// A function whose stash would be only for its unmade arguments object
// is stashless, its arguments on the stack: it does as it did (the
// output's the interpreter's, with a stash).
func TestArgsStashless(t *testing.T) {
	v, err := New().RunString(`
var out = [];
function sum() { var t = 0; for (var i = 0; i < arguments.length; i++) t += arguments[i]; return t; }
out.push(sum(), sum(1), sum(1, 2, 3), sum.apply(null, [4, 5, 6, 7]), sum.call(null, "a", 1), sum(...[1, 2], 3));
function past() { return [arguments[5], arguments[-1], arguments[1.5], arguments["0"], arguments[0], arguments.length].join("/"); }
out.push(past(9, 8), past());
function strictish() { "use strict"; var s = ""; for (var i = arguments.length - 1; i >= 0; i--) s += arguments[i]; return s + typeof this; }
out.push(strictish(1, 2, 3), strictish.call(5, "x"));
function sloppyThis() { return typeof this + arguments.length + (this === undefined); }
out.push(sloppyThis.call(5, 1), sloppyThis.call(undefined));
function rec() { if (arguments.length === 0) return 0; var a = []; for (var i = 1; i < arguments.length; i++) a.push(arguments[i]); return arguments[0] + rec.apply(null, a); }
out.push(rec(1, 2, 3, 4, 5));
function thrower() { if (arguments.length > 2) throw new Error("many " + arguments[2]); return arguments[0]; }
try { out.push(thrower(1), thrower(1, 2, 3)); } catch (e) { out.push(e.message); }
function withCatch() { try { return arguments[0] + undefinedThing; } catch (e) { return e.name + arguments.length; } }
out.push(withCatch(1, 2));
function withInner() { var f = function () { return 1; }; return arguments[0] + f(); }
out.push(withInner(10));
function locals() { var a = 1, b = 2; let c = 3; const d = arguments.length; for (let i = 0; i < arguments.length; i++) { a += arguments[i] * b + c; } return a + d; }
out.push(locals(1, 2, 3), locals());
function globalsUse() { return Math.max(arguments[0], arguments[1]) + JSON.stringify([arguments.length]); }
out.push(globalsUse(3, 7));
var g = 0; function assignsGlobal() { g = arguments.length; undeclared_zz = arguments[0]; return g; }
out.push(assignsGlobal(4, 5), typeof undeclared_zz, undeclared_zz);
function nestedLoop() { var t = 0; for (var i = 0; i < arguments.length; i++) for (var j = 0; j < arguments.length; j++) t += arguments[i] * arguments[j]; return t; }
out.push(nestedLoop(1, 2, 3));
function deep(n) { return n > 0 ? deep(n - 1) + varargs(n, n) : 0; } function varargs() { return arguments.length + arguments[0]; }
out.push(deep(50));
function errStack() { return new Error("x").stack.split("\n").length > 0; }
out.push(errStack(1));
out.join(" ");
`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "0 1 6 22 0a1 6 ///9/9/2 /////0 321undefined xnumber object1false object0false 15 many 3 ReferenceError2 11 25 1 7[2] 2 number 4 36 1375 true"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// An arrow reads its function's arguments (from its stash): upstream,
// the first read of one from an arrow left it on the stack, and the
// arrow read its own frame there.
func TestArrowArguments(t *testing.T) {
	v, err := New().RunString(`
var r = [];
function w1() { var f = () => arguments.length; return f(); } r.push(w1(1, 2, 3));
function w2() { var f = () => arguments[0]; return f(); } r.push(w2(7));
function w3(x) { var f = () => arguments.length + x; return f(); } r.push(w3(1, 2, 3));
function w4() { "use strict"; var f = () => arguments.length; return f(); } r.push(w4(1, 2));
function w5(a) { var f = () => { a = 9; return arguments[0]; }; return f(); } r.push(w5(1));
function w6(a) { var f = () => () => arguments[1]; return f()(); } r.push(w6(1, 5));
function w7() { return [1, 2].map(x => x + arguments[0]).join(); } r.push(w7(10));
function w8() { var g = () => arguments; return g() === arguments; } r.push(w8());
function w9() { var t = 0; var f = () => { for (var i = 0; i < arguments.length; i++) t += arguments[i]; }; f(); return t; } r.push(w9(1, 2, 3));
var o = { m() { return (() => arguments.length)(); } }; r.push(o.m(1, 2, 3, 4));
r.join(" ");
`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "3 7 4 2 9 5 11,12 true 6 4"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
