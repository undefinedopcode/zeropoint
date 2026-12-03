package sobek

import "testing"

// runAsync runs src, whose last statement leaves a promise, and returns
// what it settles to (or "rejected: ...").
func runAsync(t *testing.T, src string) string {
	t.Helper()
	vm := New()
	v, err := vm.RunString(src)
	if err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	p, ok := v.Export().(*Promise)
	if !ok {
		t.Fatalf("%s: not a promise: %v", src, v)
	}
	switch p.State() {
	case PromiseStateFulfilled:
		return p.Result().String()
	case PromiseStateRejected:
		return "rejected: " + p.Result().String()
	}
	return "pending"
}

func TestAsyncGenerators(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		// The basics: yields, awaits, for await, the result.
		{`async function* g() { yield 1; yield await Promise.resolve(2); yield Promise.resolve(3); return 4; }
		  (async () => { const out = []; for await (const x of g()) out.push(x); return out.join(); })()`, "1,2,3"},
		{`async function* g() { yield 1; return 4; }
		  (async () => { const it = g(); const a = await it.next(), b = await it.next(), c = await it.next(); return [a.value, a.done, b.value, b.done, c.value, c.done].join(); })()`, "1,false,4,true,,true"},
		// next() before the last settles: queued, answered in order.
		{`async function* g() { await null; yield "a"; await null; yield "b"; }
		  (async () => { const it = g(); const ps = [it.next(), it.next(), it.next()]; return (await Promise.all(ps)).map(r => r.value + ":" + r.done).join(); })()`, "a:false,b:false,undefined:true"},
		// Values sent in by next().
		{`async function* g() { const x = yield 1; const y = yield x * 2; return x + y; }
		  (async () => { const it = g(); await it.next("ignored"); const a = await it.next(10); const b = await it.next(5); return [a.value, b.value, b.done].join(); })()`, "20,15,true"},
		// Exceptions: thrown out, thrown in, caught inside.
		{`async function* g() { yield 1; throw new Error("boom"); }
		  (async () => { const out = []; try { for await (const x of g()) out.push(x); } catch (e) { out.push(e.message); } return out.join(); })()`, "1,boom"},
		{`async function* g() { try { yield 1; } catch (e) { yield "caught " + e; } }
		  (async () => { const it = g(); await it.next(); return (await it.throw("x")).value; })()`, "caught x"},
		{`async function* g() { yield Promise.reject(new Error("rej")); }
		  (async () => { try { await g().next(); return "no"; } catch (e) { return e.message; } })()`, "rej"},
		// return(): finally blocks run (and may await); after it, done.
		{`let log = []; async function* g() { try { yield 1; yield 2; } finally { await null; log.push("fin"); } }
		  (async () => { const it = g(); await it.next(); const r = await it.return(7); const n = await it.next(); return [r.value, r.done, n.done, log].join(); })()`, "7,true,true,fin"},
		{`async function* g() { try { yield 1; } finally { yield "in finally"; } }
		  (async () => { const it = g(); await it.next(); const r = await it.return(7); const s = await it.next(); return [r.value, r.done, s.value, s.done].join(); })()`, "in finally,false,7,true"},
		{`async function* g() { yield 1; }
		  (async () => { const it = g(); const r = await it.return(Promise.resolve(9)); return [r.value, r.done].join(); })()`, "9,true"},
		// break out of for await calls return().
		{`let closed = false; async function* g() { try { yield 1; yield 2; } finally { closed = true; } }
		  (async () => { for await (const x of g()) break; return closed; })()`, "true"},
		// yield*: async and sync iterables, the result, return passed on.
		{`async function* inner() { yield 1; yield 2; return "r"; }
		  async function* outer() { const r = yield* inner(); yield r; yield* [3, 4]; }
		  (async () => { const out = []; for await (const x of outer()) out.push(x); return out.join(); })()`, "1,2,r,3,4"},
		{`let fin = false; async function* inner() { try { yield 1; yield 2; } finally { fin = true; } }
		  async function* outer() { yield* inner(); }
		  (async () => { const it = outer(); await it.next(); const r = await it.return(5); return [r.value, r.done, fin].join(); })()`, "5,true,true"},
		// Methods, classes, this and arguments, prototypes.
		{`const o = { n: 3, async *count() { for (let i = 0; i < this.n; i++) yield i; } };
		  (async () => { const out = []; for await (const x of o.count()) out.push(x); return out.join(); })()`, "0,1,2"},
		{`class S { constructor(xs) { this.xs = xs; } async *[Symbol.asyncIterator]() { yield* this.xs; } }
		  (async () => { const out = []; for await (const x of new S(["a", "b"])) out.push(x); return out.join(); })()`, "a,b"},
		{`async function* g() { yield arguments.length; }
		  (async () => (await g(1, 2, 3).next()).value)()`, "3"},
		{`async function* g() {}
		  const AGF = Object.getPrototypeOf(g), AGP = Object.getPrototypeOf(g.prototype), it = g();
		  Promise.resolve([AGF[Symbol.toStringTag], AGP[Symbol.toStringTag], Object.getPrototypeOf(it) === g.prototype,
		    it[Symbol.asyncIterator]() === it, typeof AGF.constructor, String(new AGF.constructor("yield 1"))].join())`,
			"AsyncGeneratorFunction,AsyncGenerator,true,true,function,async function* anonymous(\n) {\nyield 1\n}"},
		{`async function* g() {} try { new g(); Promise.resolve("constructed") } catch (e) { Promise.resolve(e.name) }`, "TypeError"},
		// Errors in parameters throw at the call.
		{`async function* g(a = (() => { throw new Error("param"); })()) {} try { g(); Promise.resolve("no") } catch (e) { Promise.resolve(e.message) }`, "param"},
		// throw() before it starts: rejects, and it's done.
		{`async function* g() { yield 1; }
		  (async () => { const it = g(); try { await it.throw(new Error("early")); } catch (e) { const n = await it.next(); return e.message + " " + n.done; } })()`, "early true"},
	} {
		if got := runAsync(t, c.src); got != c.want {
			t.Errorf("%s\n got %q\nwant %q", c.src, got, c.want)
		}
	}
}
