package sobek

import "testing"

// Function.prototype.call and apply as the call instruction does them
// (zeropoint_callapply.go) give what they would.
func TestCallApply(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"this and arguments", `
function f(a, b) { "use strict"; return [this, a, b, arguments.length].join() }
[f.call(1, 2, 3), f.call(4), f.call(), f.apply(5, [6, 7]), f.apply(8), f.apply(9, null), f.apply(10, {length: 2, 0: "x", 1: "y"})].join("|")`,
			"1,2,3,2|4,,,0|,,,0|5,6,7,2|8,,,0|9,,,0|10,x,y,2"},
		{"sloppy this", `
function f() { return this === globalThis }
function g() { return typeof this }
[f.call(), f.call(null), f.apply(undefined, []), g.call(1), g.apply("s")].join()`, "true,true,true,object,object"},
		{"holes and arguments", `
function n() { return Array.prototype.map.call(arguments, function (x) { return x === undefined ? "u" : x }).join("") }
function fwd() { return n.apply(null, arguments) }
[n.apply(null, [1, , 3]), fwd(4, 5, 6), n.call(null, ...[7, 8])].join()`, "1u3,456,78"},
		{"native, bound and arrow targets", `
var arrow = () => typeof this, bound = function (a, b) { return this.k + a + b }.bind({k: 1}, 2);
[Math.max.apply(Math, [1, 5, 3]), Array.prototype.slice.call("abc").join(""), String.fromCharCode.apply(null, [104, 105]),
 bound.call({k: 100}, 3), bound.apply(null, [4]), arrow.call(5)].join()`, "5,abc,hi,6,7,object"},
		{"errors", `
class C {}
var out = [];
try { C.call({}) } catch (e) { out.push(e.constructor.name) }
try { Function.prototype.call.call(1) } catch (e) { out.push(e.constructor.name) }
try { (function () {}).apply(null, 1) } catch (e) { out.push(e.constructor.name) }
try { (function () { throw new Error("in") }).call() } catch (e) { out.push(e.message) }
var get = 0, al = {get length() { get++; return 1 }, 0: "z"};
out.push((function (a) { return a }).apply(null, al), get);
out.join()`, "TypeError,TypeError,TypeError,in,z,1"},
		{"generators and deep", `
function* gen(a) { yield a; yield this.v }
var it = gen.call({v: 2}, 1);
function rec(k) { return k ? rec.call(null, k - 1) + rec.apply(null, [k - 1]) : 1 }
[it.next().value, it.next().value, rec(10)].join()`, "1,2,1024"},
		{"call and apply called through", `
var call = Function.prototype.call, apply = Function.prototype.apply;
function id(x) { return this + ":" + x }
[call.call(id, "a", "b"), apply.call(id, "c", ["d"]), call.apply(id, ["e", "f"])].join()`, "a:b,c:d,e:f"},
	} {
		t.Run(c.name, func(t *testing.T) {
			v, err := New().RunString(c.src)
			if err != nil {
				t.Fatal(err)
			}
			if got := v.String(); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
