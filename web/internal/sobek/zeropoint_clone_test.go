package sobek

import "testing"

func TestStructuredClone(t *testing.T) {
	r := New()
	r.Set("clone", func(c FunctionCall) Value {
		v, err := r.StructuredClone(c.Argument(0), nil)
		if err != nil {
			panic(r.NewTypeError("DataCloneError: " + err.Error()))
		}
		return v
	})
	for _, c := range []struct{ src, want string }{
		{`clone(1) + clone("s") + clone(null) + clone(undefined) + clone(2n)`, "1snullundefined2"},
		{`const d = new Date(5); const e = clone(d); (e !== d) + " " + (e instanceof Date) + " " + e.getTime()`, "true true 5"},
		{`isNaN(clone(new Date(NaN)).getTime())`, "true"},
		{`const m = clone(new Map([[1, {a: 1}], ["k", [2]]])); (m instanceof Map) + " " + m.get(1).a + " " + m.get("k")[0]`, "true 1 2"},
		{`const s = clone(new Set([1, "x"])); (s instanceof Set) + " " + [...s].join()`, "true 1,x"},
		{`const o = {a: 1}; o.self = o; const c = clone(o); (c !== o) + " " + (c.self === c)`, "true true"},
		{`const x = {}; const c = clone([x, x]); c[0] === c[1]`, "true"},
		{`const r = clone(/a.b/gsv); r.source + " " + r.flags + " " + r.lastIndex`, "a.b gsv 0"},
		{`const b = new Uint8Array([1, 2, 3, 4]); const v = clone(b.subarray(1, 3)); (v instanceof Uint8Array) + " " + v.join() + " " + v.byteOffset + " " + v.buffer.byteLength`, "true 2,3 1 4"},
		{`const buf = new ArrayBuffer(8); const c = clone({a: new Int16Array(buf), b: new DataView(buf, 2)}); (c.a.buffer === c.b.buffer) + " " + c.b.byteOffset`, "true 2"},
		{`const e = clone(new RangeError("bad", {cause: 7})); (e instanceof RangeError) + " " + e.message + " " + e.cause`, "true bad 7"},
		{`const n = clone(new Number(3)); typeof n + " " + (n instanceof Number) + " " + (n + 1)`, "object true 4"},
		{`class K { constructor() { this.v = 1; } m() {} } const c = clone(new K()); (c instanceof K) + " " + c.v + " " + (Object.getPrototypeOf(c) === Object.prototype)`, "false 1 true"},
		{`const a = [1, , 3]; const c = clone(a); c.length + " " + (1 in c) + " " + c[2]`, "3 false 3"},
		{`const c = clone({__proto__: null, x: 1, ["__proto__"]: 5}); Object.getPrototypeOf(c) === Object.prototype && c.x === 1 && Object.getOwnPropertyDescriptor(c, "__proto__").value === 5`, "true"},
		{`const o = {get g() { return 9; }}; Object.defineProperty(o, "h", {value: 1}); const c = clone(o); c.g + " " + ("h" in c)`, "9 false"},
		{`try { clone(() => 1); "no" } catch (e) { e.message }`, "DataCloneError: () => 1 could not be cloned."},
		{`try { clone({s: Symbol("q")}); "no" } catch (e) { e.message }`, "DataCloneError: Symbol(q) could not be cloned."},
		{`try { clone(new WeakMap()); "no" } catch (e) { e.message }`, "DataCloneError: #<WeakMap> could not be cloned."},
		{`try { clone(new Proxy({}, {})); "no" } catch (e) { e.message }`, "DataCloneError: #<Object> could not be cloned."},
		{`try { clone({get x() { throw new RangeError("g"); }}); "no" } catch (e) { e.name }`, "RangeError"},
	} {
		v, err := r.RunString("{" + c.src + "}")
		got := ""
		if err != nil {
			got = "error: " + err.Error()
		} else {
			got = v.String()
		}
		if got != c.want {
			t.Errorf("%s\n got %q\nwant %q", c.src, got, c.want)
		}
	}
}
