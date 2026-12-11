package web

import "testing"

// A page's runaway recursion throws a RangeError it can catch, as in a
// browser: a polyfill of a later API (here, history.state wrapped as a
// Navigation API polyfill does) may end its getters' recursion so.
func TestCallDepthRangeError(t *testing.T) {
	z := scripted(t, onePage(`<script>
var d = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(history), "state");
Object.defineProperty(history, "originalState", d);
Object.defineProperty(history, "state", { get() { return lookup(); } });
function read() { try { return history.state; } catch (e) { return e instanceof RangeError ? "stopped" : "other"; } }
function lookup() { return history.originalState ?? read(); }
var got = read();
</script>`), "https://e.com/")
	if v := eval(t, z, `got`); v != "stopped" {
		t.Errorf("got %q, want the recursion stopped by a RangeError", v)
	}
}
