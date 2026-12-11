package sobek

import (
	"testing"
	"time"
)

// Loops of fields and elements give what their instructions one by one
// do (the output's the interpreter's, without them): getters, setters
// and frozen objects met partway, typed arrays of every kind.
func TestFieldLoops(t *testing.T) {
	v, err := New().RunString(`
var out = [];
function nb(n) {
  var bodies = [];
  for (var k = 0; k < 4; k++) bodies.push({ x: k * 1.5, y: -k, vx: 0.1 * k, vy: 0, m: k + 1 });
  var len = bodies.length, i, j;
  for (var s = 0; s < n; s++) {
    for (i = 0; i < len; i++) {
      var a = bodies[i];
      for (j = i + 1; j < len; j++) {
        var c = bodies[j], dx = a.x - c.x, dy = a.y - c.y;
        var d2 = dx * dx + dy * dy + 0.01, mag = 0.01 / (d2 * Math.sqrt(d2));
        a.vx -= dx * c.m * mag; a.vy -= dy * c.m * mag;
        c.vx += dx * a.m * mag; c.vy += dy * a.m * mag;
      }
    }
    for (i = 0; i < len; i++) { var d = bodies[i]; d.x += 0.01 * d.vx; d.y += 0.01 * d.vy; }
  }
  return bodies.map(function (b) { return b.x.toFixed(12) + "," + b.vy.toFixed(12); }).join(";");
}
out.push(nb(50));
function getset() {
  var log = [], objs = [];
  for (var k = 0; k < 8; k++) objs.push({ v: k, w: 0 });
  Object.defineProperty(objs[3], "v", { get: function () { log.push("g" + t); return 100; } });
  Object.defineProperty(objs[5], "w", { set: function (x) { log.push("s" + x + "/" + t); }, get: function () { return -1; } });
  var t = 0, o;
  for (var i = 0; i < objs.length; i++) { o = objs[i]; t = t + o.v * 2; o.w = t + 1; }
  return t + " " + log.join() + " " + objs.map(function (o) { return o.w; }).join();
}
out.push(getset());
function frozen() {
  "use strict";
  var objs = [];
  for (var k = 0; k < 8; k++) objs.push({ v: 0 });
  Object.freeze(objs[5]);
  var s = 0, o, i;
  try {
    for (i = 0; i < 8; i++) { s = s + i * 3; o = objs[i]; o.v = s; }
  } catch (e) {
    return s + "/" + i + "/" + e.name + "/" + objs.map(function (o) { return o.v; }).join();
  }
  return "none";
}
out.push(frozen());
function sloppyFrozen() {
  var o = Object.freeze({ v: 1 }), s = 0;
  for (var i = 0; i < 5; i++) { s = s + i; o.v = s; }
  return s + "/" + o.v;
}
out.push(sloppyFrozen());
function typed() {
  var kinds = [Int8Array, Uint8Array, Uint8ClampedArray, Int16Array, Uint16Array, Int32Array, Uint32Array, Float32Array, Float64Array];
  var vals = [0, -0, 1.5, -1.5, 255.5, 256, -129, 65537, 2147483648, -2147483649, 4294967297, 1e20, NaN, Infinity, -Infinity, 0.1];
  var r = [];
  for (var k = 0; k < kinds.length; k++) {
    var a = new kinds[k](vals.length + 2), v = 0;
    for (var i = 0; i < vals.length + 4; i++) { v = vals[i % vals.length] * 1; a[i] = v * 1; }
    var s = 0, z = 0;
    for (var i = 0; i < a.length; i++) { s = s + a[i] * 1; z = z + 1 / a[i]; }
    r.push(kinds[k].name + ":" + Array.prototype.join.call(a, ",") + ":" + s + ":" + z);
  }
  return r.join(" ");
}
out.push(typed());
function bigints() {
  var a = new BigInt64Array(4), e = "";
  try { for (var i = 0; i < 4; i++) { a[i] = i * 2; } } catch (x) { e = x.name + i; }
  return e + a.join();
}
out.push(bigints());
function lets(n) {
  const ints = new Int32Array(n);
  for (let i = 0; i < ints.length; i++) ints[i] = (i * 2654435761) | 0;
  const u8 = new Uint8Array(ints.buffer);
  let s = 0;
  for (let i = 0; i < u8.length; i += 7) s += u8[i];
  let t = 0;
  for (let i = 0; i < ints.length; i++) { t = (t + ints[i]) | 0; }
  return s + "/" + t + "/" + ints.subarray(3, 9).length;
}
out.push(lets(1000));
function matmul(n) {
  const a = new Float64Array(n * n), b = new Float64Array(n * n), c = new Float64Array(n * n);
  for (let i = 0; i < n * n; i++) { a[i] = (i % 17) * 0.5; b[i] = (i % 13) - 6; }
  for (let i = 0; i < n; i++)
    for (let k = 0; k < n; k++) {
      const aik = a[i * n + k];
      for (let j = 0; j < n; j++) c[i * n + j] += aik * b[k * n + j];
    }
  let s = 0;
  for (let i = 0; i < c.length; i++) s += c[i];
  return s;
}
out.push(matmul(12));
function arrays() {
  var a = [1, 2, 3, , 5, 6], s = 0;
  for (var i = 0; i < 8; i++) { s = s + (a[i] | 0) * 2; a[i] = s; }
  return s + "/" + a.join();
}
out.push(arrays());
function shadow() {
  var t = new Int16Array(6), s = 0;
  Object.defineProperty(t, "length", { value: 3 });
  for (var i = 0; i < t.length; i++) { t[i] = i + 1; s = s + t[i]; }
  return s + "/" + t.join();
}
out.push(shadow());
function adds() {
  var objs = [], s = 0;
  for (var k = 0; k < 6; k++) objs.push({});
  for (var i = 0; i < 6; i++) { var o = objs[i]; o.n = i * 1.5; s = s + o.n; }
  return s + "/" + JSON.stringify(objs);
}
out.push(adds());
function protoField() {
  function P() {} P.prototype.k = 2;
  var arr = [new P(), new P(), new P()], s = 0;
  arr[1].k = 10;
  for (var i = 0; i < 3; i++) { var o = arr[i]; s = s + o.k * 3; o.k = s; }
  return s + "/" + arr.map(function (o) { return o.k; }).join() + "/" + P.prototype.k;
}
out.push(protoField());
out.join(" | ");
`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), `0.103169663193,-0.264922837148;1.648034524421,-0.254548144194;3.160849547807,-0.167857370845;4.529553161136,0.319397809518 | 250 g6,s225/224 1,3,7,207,215,-1,237,251 | 45/5/TypeError/0,3,9,18,30,0,0,0 | 10/1 | Int8Array:0,0,1,-1,-1,0,127,1,0,-1,1,0,0,0,0,0,0,0:127:Infinity Uint8Array:0,0,1,255,255,0,127,1,0,255,1,0,0,0,0,0,0,0:895:Infinity Uint8ClampedArray:0,0,2,0,255,255,0,255,255,0,255,255,0,255,0,0,0,0:1787:Infinity Int16Array:0,0,1,-1,255,256,-129,1,0,-1,1,0,0,0,0,0,0,0:383:Infinity Uint16Array:0,0,1,65535,255,256,65407,1,0,65535,1,0,0,0,0,0,0,0:196991:Infinity Int32Array:0,0,1,-1,255,256,-129,65537,-2147483648,2147483647,1,1661992960,0,0,0,0,0,0:1662058879:Infinity Uint32Array:0,0,1,4294967295,255,256,4294967167,65537,2147483648,2147483647,1,1661992960,0,0,0,0,0,0:14546960767:Infinity Float32Array:0,0,1.5,-1.5,255.5,256,-129,65537,2147483648,-2147483648,4294967296,100000002004087730000,NaN,Infinity,-Infinity,0.10000000149011612,0,0:NaN:NaN Float64Array:0,0,1.5,-1.5,255.5,256,-129,65537,2147483648,-2147483649,4294967297,100000000000000000000,NaN,Infinity,-Infinity,0.1,0,0:NaN:NaN | TypeError00,0,0,0 | 73689/-101394068/6 | -288 | 34/2,6,12,12,22,34,34,34 | 6/1,2,3,0,0,0 | 22.5/[{"n":0},{"n":1.5},{"n":3},{"n":4.5},{"n":6},{"n":7.5}] | 42/6,36,42/2`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A field loop stops for the interrupt.
func TestFieldLoopInterrupt(t *testing.T) {
	r := New()
	time.AfterFunc(50*time.Millisecond, func() { r.Interrupt("stop") })
	_, err := r.RunString(`(function () { var a = new Float64Array(8), o = {v: 0}; for (var i = 0; i < 1e300; i++) { a[i & 7] = i * 0.5; o.v = a[3] + 1 } })()`)
	if _, ok := err.(*InterruptedError); !ok {
		t.Fatalf("got %v, want the interrupt", err)
	}
}
