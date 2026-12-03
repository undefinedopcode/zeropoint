package sobek

import (
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestWeakRefCollects(t *testing.T) {
	r := New()
	var mu sync.Mutex
	var pending []func() error
	r.SetFinalizationScheduler(func(f func() error) {
		mu.Lock()
		pending = append(pending, f)
		mu.Unlock()
	})
	run := func(src string) string {
		t.Helper()
		v, err := r.RunString(src)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		return v.String()
	}
	run(`
		var log = [];
		var reg = new FinalizationRegistry(h => log.push(h));
		var kept = {k: 1};
		var refs = (() => {
			const a = {a: 1}, s = Symbol("s");
			reg.register(a, "a");
			reg.register(kept, "kept");
			const gone = {}; reg.register(gone, "unregistered", gone); reg.unregister(gone);
			return [new WeakRef(a), new WeakRef(kept), new WeakRef(s)];
		})();
		// Within the job deref keeps it.
		String(refs[0].deref().a);
	`)
	deadline := time.Now().Add(5 * time.Second)
	for run(`String(refs[0].deref())`) != "undefined" || run(`String(refs[2].deref())`) != "undefined" {
		if time.Now().After(deadline) {
			t.Fatal("a WeakRef's target was never collected")
		}
		runtime.GC()
		time.Sleep(10 * time.Millisecond)
	}
	if got := run(`refs[1].deref().k`); got != "1" {
		t.Errorf("held target: %s", got)
	}
	for run(`log.join()`) != "a" {
		if time.Now().After(deadline) {
			t.Fatalf("finalization: %s", run(`log.join()`))
		}
		runtime.GC()
		time.Sleep(10 * time.Millisecond)
		mu.Lock()
		jobs := pending
		pending = nil
		mu.Unlock()
		for _, f := range jobs {
			if err := f(); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestWeakRefAPI(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`const o = {}; const w = new WeakRef(o); (w.deref() === o) + " " + Object.prototype.toString.call(w)`, "true [object WeakRef]"},
		{`try { new WeakRef(1); "no" } catch (e) { e.name }`, "TypeError"},
		{`try { new WeakRef(Symbol.for("x")); "no" } catch (e) { e.name }`, "TypeError"},
		{`try { WeakRef({}); "no" } catch (e) { e.name }`, "TypeError"},
		{`const f = new FinalizationRegistry(() => {}); const t = {}; f.register({}, 1, t); f.unregister(t) + " " + f.unregister(t)`, "true false"},
		{`try { const o = {}; new FinalizationRegistry(() => {}).register(o, o); "no" } catch (e) { e.name }`, "TypeError"},
		{`try { new FinalizationRegistry(1); "no" } catch (e) { e.name }`, "TypeError"},
	} {
		if got := runJS(t, "{"+c.src+"}"); got != c.want {
			t.Errorf("%s\n got %q\nwant %q", c.src, got, c.want)
		}
	}
}
