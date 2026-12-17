package js

import "testing"

// Atomics on unshared integer typed arrays, as V8 has them (results and
// messages recorded from node).
func TestAtomics(t *testing.T) {
	r := New()
	for src, want := range map[string]string{
		`var a = new Uint8Array([100]); Atomics.add(a, 0, 300) + "|" + a[0]`:                       "100|144",
		`var a = new Int8Array([100]); Atomics.sub(a, 0, 1e20) + "|" + a[0]`:                       "100|100",
		`var a = new Int16Array([-1]); Atomics.compareExchange(a, 0, -1, 9) + "|" + a[0]`:          "-1|9",
		`var a = new Uint8Array([255]); Atomics.compareExchange(a, 0, 4294967295, 9) + "|" + a[0]`: "255|9",
		`var a = new Uint32Array([1]); Atomics.sub(a, 0, 2) + "|" + a[0]`:                          "1|4294967295",
		`var a = new BigInt64Array([100n]); Atomics.xor(a, 0, 2n**70n - 1n) + "|" + a[0]`:          "100|-101",
		`Atomics.store(new Int32Array(1), 0, 3.9)`:                                                 "3",
		`Atomics.notify(new Int32Array(1), 0)`:                                                     "0",
		`[Atomics.isLockFree(4), Atomics.isLockFree(3)].join()`:                                    "true,false",
		`Object.prototype.toString.call(Atomics)`:                                                  "[object Atomics]",
		`try { Atomics.add(1) } catch (e) { e.message }`:                                           "1 is not an integer typed array.",
		`try { Atomics.load(new Float64Array(1), 0) } catch (e) { e.message }`:                     "[object Float64Array] is not an integer typed array.",
		`try { Atomics.load(new Int32Array(1), 1) } catch (e) { e.name + ": " + e.message }`:       "RangeError: Invalid atomic access index",
		`try { Atomics.wait(new Int32Array(1), 0, 0) } catch (e) { e.message }`:                    "[object Int32Array] is not a shared typed array.",
		`try { Atomics.notify(new Float32Array(1), 0) } catch (e) { e.message }`:                   "[object Float32Array] is not an int32 or BigInt64 typed array.",
		`try { Atomics.pause(1.5) } catch (e) { e.message }`:                                       "Atomics.pause argument must be undefined or an integer",
	} {
		if got := run(t, r, src); got != want {
			t.Errorf("%s\n got  %s\n want %s", src, got, want)
		}
	}
}
