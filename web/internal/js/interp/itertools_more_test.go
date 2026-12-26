package interp

import "testing"

// Iterator.prototype.join and includes, as V8's.
func TestIteratorJoinIncludes(t *testing.T) {
	const pre = `var log; function it(...a) { log = ""; return { __proto__: Iterator.prototype, next() { log += "n"; return a.length ? { value: a.shift(), done: false } : { done: true }; }, return() { log += "r"; return {}; } }; }
function thrown(f) { try { return f(); } catch (e) { return e.name + " " + log; } } `
	for _, c := range [][2]string{
		{`it(1, null, undefined, "a", [2, 3]).join()`, "1,,,a,2,3"},
		{`it(1, 2).join("é—")`, "1é—2"},
		{`it().join() === ""`, "true"},
		{`thrown(() => it(1).join(Symbol()))`, "TypeError r"},
		{`thrown(() => it(1, Symbol(), 3).join())`, "TypeError nnr"},
		{`it(1, 2, 3).includes(2) + log`, "truennr"},
		{`it(1).includes(2) + log`, "falsenn"},
		{`[it(NaN).includes(NaN), it(0).includes(-0), it(1, 2).includes(1, 1), it(1).includes(1, Infinity)].join()`, "true,true,false,false"},
		{`thrown(() => it(1).includes(1, "1"))`, "TypeError r"},
		{`thrown(() => it(1).includes(1, -1))`, "RangeError r"},
		{`thrown(() => it(1).includes(1, 1.5))`, "TypeError r"},
	} {
		if got := eval(t, pre+c[0]); got != c[1] {
			t.Errorf("%s: %s, want %s", c[0], got, c[1])
		}
	}
}
