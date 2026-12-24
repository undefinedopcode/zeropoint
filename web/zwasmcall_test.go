package web

import (
	"testing"
	"time"
)

// wasmCalls is a page with a module that exports add(a, b) and loop(n),
// which sums f(n) + … + f(1), f being the page's.
const wasmCalls = `<!doctype html><script>
var inst, depth = 0, f = x => x + 1;
WebAssembly.instantiate(new Uint8Array([0,97,115,109,1,0,0,0, 1,12,2,96,2,127,127,1,127,96,1,127,1,127, 2,7,1,1,109,1,102,0,1, 3,3,2,0,1,
  7,14,2,3,97,100,100,0,1,4,108,111,111,112,0,2,
  10,37,2,7,0,32,0,32,1,106,11, 27,1,1,127,3,64,32,0,16,0,32,1,106,33,1,32,0,65,1,107,34,0,13,0,11,32,1,11]),
  { m: { f: x => f(x) } }).then(r => { inst = r.instance.exports; });
function calls(n) { var s = 0, add = inst.add; for (var i = 0; i < n; i++) s = add(s, i); return s; }
</script>`

func wasmCallPage(t testing.TB) *Zero {
	z := NewZero(ZeroOptions{Fetcher: onePage(wasmCalls), Scripts: true})
	t.Cleanup(z.Close)
	z.Load("https://e.com/")
	z.WaitLoaded(2 * time.Second)
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		if s, _ := z.js.evalString("String(!!inst)"); s == "true" {
			return z
		}
	}
	t.Fatal("no module")
	return nil
}

// Calls into a module and out of it, one within another, and with what
// they throw, give what they should.
func TestWasmCalls(t *testing.T) {
	z := wasmCallPage(t)
	for _, c := range [][2]string{
		{`calls(1000)`, "499500"},
		{`inst.add("7", 2.9)`, "9"}, {`inst.add(2147483647, 1)`, "-2147483648"}, {`inst.add()`, "0"},
		{`inst.add({ valueOf: () => inst.add(1, 2) }, { valueOf: () => inst.add(10, 20) })`, "33"},
		{`inst.loop(4)`, "14"},
		{`f = x => x > 1 ? inst.loop(x - 1) : 1; inst.loop(4)`, "8"},
		{`f = x => { if (x == 2) throw new RangeError("two"); return x; }; try { inst.loop(3) } catch (e) { e.name + e.message }`, "RangeErrortwo"},
		{`f = x => "0x10"; inst.loop(2)`, "32"},
		{`f = x => { try { inst.add({ valueOf() { throw 5; } }, 1) } catch (e) { return e; } }; inst.loop(2)`, "10"},
		{`inst.add(3, 4)`, "7"},
	} {
		if got := eval(t, z, `String(eval(`+"`"+c[0]+"`"+`))`); got != c[1] {
			t.Errorf("%s: %s, not %s", c[0], got, c[1])
		}
	}
}

func BenchmarkWasmCall(b *testing.B) {
	z := wasmCallPage(b)
	for _, c := range [][2]string{{"in", "calls(1000)"}, {"out", "inst.loop(1000)"}} {
		b.Run(c[0], func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := z.js.evalString(c[1]); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
