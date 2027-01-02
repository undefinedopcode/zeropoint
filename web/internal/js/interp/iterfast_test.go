package interp

import "testing"

// Iterators stepped without a call or a result object do as those with.
func TestIteratorsStepped(t *testing.T) {
	for _, c := range [][2]string{
		{`var m = new Map([[1, 2], [3, 4]]), o = []; for (const [k, v] of m) o.push(k + v); for (const k of m.keys()) o.push(k); for (const v of m.values()) o.push(v); for (const e of m) o.push(e.length); o.join()`, "3,7,1,3,2,4,2,2"},
		{`var s = new Set([5, 6]), o = []; for (const v of s) { o.push(v); if (v < 9) s.add(v + 2) } for (const [a, b] of s.entries()) o.push(a === b); o.join()`, "5,6,7,8,9,10,true,true,true,true,true,true"},
		{`var m = new Map([[1, 1]]), it = m[Symbol.iterator](), o = []; var [a] = it; o.push(a.join("")); o.push(it.next().done, it.next().value); m.set(2, 2); o.push(it.next().done); o.join()`, "11,true,,true"},
		{`var m = new Map([[1, 1]]), p = Object.getPrototypeOf(m.keys()), was = p.next, n = 0; p.next = function () { n++; return was.call(this) }; for (const e of m); var r = [n]; p.next = was; for (const e of m); r.push(n); r.join()`, "2,2"},
		{`var it = new Map([[1, 2]]).keys(); it.next = new Set().keys().next; try { for (const x of { [Symbol.iterator]: () => it }); "no" } catch (e) { e.constructor.name }`, "TypeError"},
		{`var closed = 0, p = Object.getPrototypeOf([].values()); p.return = function () { closed++; return {} }; var [a] = [1, 2]; for (const x of [1, 2]) break; delete p.return; closed`, "2"},
		{`var was = Array.prototype[Symbol.iterator]; Array.prototype[Symbol.iterator] = function* () { yield 9 }; var [a] = [1]; Array.prototype[Symbol.iterator] = was; var [b] = [1]; a + "," + b`, "9,1"},
		{`var x = { length: 2, 0: "a", 1: "b", [Symbol.iterator]: [][Symbol.iterator] }; [...x].join() + (([p, q]) => p + q)(x)`, "a,bab"},
		{`String.prototype[Symbol.iterator] = [][Symbol.iterator]; var [a, b] = "xy"; a + b`, "xy"},
		{`var r = /(?<y>\d)(z)?/d.exec("a1"); Object.keys(r).join() + r.index + r.input + r.groups.y + (r[2] === undefined) + r.indices[0] + r.indices.groups.y`, "0,1,2,index,input,groups,indices1a11true1,21,2"},
	} {
		if got := eval(t, c[0]); got != c[1] {
			t.Errorf("%s\n%s, not %s", c[0], got, c[1])
		}
	}
}
