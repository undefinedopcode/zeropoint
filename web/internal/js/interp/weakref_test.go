package interp

import (
	"runtime"
	"testing"
	"time"
)

func TestWeakRef(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`var o = {}; var w = new WeakRef(o); [w.deref() === o, Object.prototype.toString.call(w)].join()`, "true,[object WeakRef]"},
		{`var r = []; for (var x of [() => new WeakRef(1), () => new WeakRef(Symbol.for("x")), () => WeakRef({})]) try { x() } catch (e) { r.push(e.name) } r.join()`, "TypeError,TypeError,TypeError"},
		{`var f = new FinalizationRegistry(() => {}); var t = {}; f.register({}, 1, t); [f.unregister(t), f.unregister(t), typeof new WeakRef(Symbol()).deref()].join()`, "true,false,symbol"},
		{`try { new FinalizationRegistry(() => {}).register(globalThis, globalThis) } catch (e) { e.name }`, "TypeError"},
	} {
		if got := eval(t, c.src); got != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}

// A registry's cleanup runs, as a job, once its target is collected.
func TestFinalizationCleanup(t *testing.T) {
	rt := New()
	if _, err := rt.RunScript("a.js", `var done = []; var reg = new FinalizationRegistry(h => done.push(h)); for (var i = 0; i < 100; i++) reg.register({}, "gone")`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		runtime.GC()
		time.Sleep(time.Millisecond)
	}
	if err := rt.RunJobs(); err != nil {
		t.Fatal(err)
	}
	v, err := rt.RunScript("c.js", `done.length > 90 && done[0]`)
	if err != nil {
		t.Fatal(err)
	}
	if got := show(rt, v); got != "gone" {
		t.Errorf("cleanup: got %q, want gone", got)
	}
}
