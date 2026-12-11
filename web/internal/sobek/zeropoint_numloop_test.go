package sobek

import (
	"testing"
	"time"
)

// Number loops give what their instructions one by one do (the output's
// the interpreter's, without them), and fall back for what isn't a
// number: a string, an argument not passed, ints past 2^53.
func TestNumLoops(t *testing.T) {
	v, err := New().RunString(`
var out = [];
function hash(n) {
  var h = 2166136261 >>> 0, x = 123456789;
  for (var i = 0; i < n; i++) {
    x ^= x << 13; x ^= x >>> 17; x ^= x << 5;
    h ^= (x & 255);
    h = (h + (h << 1) + (h << 4) + (h << 7) + (h << 8) + (h << 24)) >>> 0;
  }
  return h;
}
out.push(hash(1000), hash(0), hash(), hash("3"));
function lets(n) {
  let s = 0, z = 1;
  for (let i = 0; i < n; i++) { s = s + i * 0.5; z = z * -1 * 0; }
  return [s, Object.is(z, -0), 1 / z];
}
out.push(lets(10).join(), lets(0).join());
function floats(n) {
  var a = 0.1, b = 0, c = 0;
  for (var i = n; i > 0; i--) { a = a * 1.5 - i / 3; b = b + a % 7; c = c / 0; }
  return [a, b, c].join();
}
out.push(floats(20), floats(-1));
function strs(n) {
  var s = "a", t = 0;
  for (var i = 0; i < n; i++) { s = s + 1; t = t + 2 * i; }
  return s + "/" + t;
}
out.push(strs(5));
function big(n) {
  var i = 9007199254740990, k = 0;
  for (; i < n; i++) { k = k + 1 * 2; }
  return i + "/" + k + "/" + (typeof i);
}
out.push(big(9007199254740992));
function nan(n) {
  var x = 0, y = 0;
  for (var i = 0; i != n; i++) { x = x + NaN; y = (y + 1) | 0; }
  return x + "/" + y + "/" + i;
}
out.push(nan(4));
function mod(n) {
  var x = 7, y = -0;
  for (var i = 0; i <= n; i++) { x = (x * 31 + i) % 1000; y = -y - 0; }
  return x + "/" + Object.is(y, -0);
}
out.push(mod(9), mod(10));
function shifts(n) {
  var a = 1, b = -1, c = 0;
  for (var i = 0; i < n; i++) { a = a << i; b = b >> (i & 3); c = (c - 1) >>> (i - 40); a = ~a + i; }
  return [a, b, c].join();
}
out.push(shifts(70));
function args(a, b) {
  var s = 0;
  for (var i = 0; i < a; i++) { s = s + b * i; }
  return s;
}
out.push(args(10, 3), args(10), args(5, 2.5));
function nested(n) {
  var t = 0;
  for (var i = 0; i < n; i++) {
    for (var j = 0; j < i; j++) { t = (t * 3 + j) & 0xffff; }
  }
  return t;
}
out.push(nested(30));
function* gen(n) {
  var s = 0;
  for (var i = 0; i < n; i++) { s = (s * 7 + i) | 0; }
  yield s;
  for (var i = 0; i < n; i++) { s = (s * 5 + i) | 0; }
  yield s;
}
out.push([...gen(100)].join());
function arrows(n) {
  var s = 0;
  var f = () => s;
  for (var i = 0; i < n; i++) { s = s + i; }
  return f();
}
out.push(arrows(10));
function gate(a, n) {
  var r = 0;
  for (var i = 0; i < n; i++) {
    r = (r + i) | 0;
    if (i === a) { r = r + "!"; }
  }
  return r;
}
out.push(gate(3, 12), gate(0, 2));
out.join(" ");
`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "3449733258 2166136261 2166136261 2467259587 22.5,false,Infinity 0,false,1 -39571.88842128119,-72.96526384356666,NaN 0.1,0,0 a11111/20 9007199254740992/4/number NaN/4/4 252/true 822/false 781284,-1,0 135 NaN 25 34288 2056712818,-832717880 45 56 0"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A number loop stops for the interrupt.
func TestNumLoopInterrupt(t *testing.T) {
	r := New()
	time.AfterFunc(50*time.Millisecond, func() { r.Interrupt("stop") })
	_, err := r.RunString(`var x = 1; (function () { var y = 1; for (var i = 0; i < 1e300; i++) { y = (y * 3 + i) | 0 } x = y })()`)
	if _, ok := err.(*InterruptedError); !ok {
		t.Fatalf("got %v, want the interrupt", err)
	}
}
