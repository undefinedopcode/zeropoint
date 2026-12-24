var out = [], vals = [0, -0, 1, -1, 1.5, 2.5, -1.5, 127, 128, 255, 256, -129, 65535, 65536, 2147483647, -2147483648, 2147483648, 4294967295, 4294967296, 1e20, -1e20, NaN, Infinity, -Infinity, 0.1, 1e-50, "7", "x", null, undefined, true, "0x10", { valueOf: function () { return 9.5; } }];
[Int8Array, Uint8Array, Uint8ClampedArray, Int16Array, Uint16Array, Int32Array, Uint32Array, Float32Array, Float64Array].forEach(function (T) {
  var b = new ArrayBuffer(40), a = new T(b, 8, 2), all = new Uint8Array(b);
  out.push(T.name + ":" + vals.map(function (v) { a[1] = v; return (Object.is(a[1], -0) ? "-0" : String(a[1])) + (a[0] === 0 ? "" : "!"); }).join());
  a[2] = 5; a[-1] = 5; a[1.5] = 5; a["-0"] = 5;
  out.push([a[2], a[-1], a[1.5], a["-0"], a[-0], 2 in a, Object.keys(a).join("/"), all[8 + 2 * T.BYTES_PER_ELEMENT]].join());
  var p = Object.create(a); p[1] = 3; p[7] = 3; out.push([p[1], p.hasOwnProperty(1), p[7]].join());
  try { a[0] = 1n; out.push("no throw"); } catch (e) { out.push(e.name); }
  try { a[9] = { valueOf: function () { out.push("asked"); return 1; } }; } catch (e) { out.push(e.name); }
});
var g = new BigInt64Array(1); g[0] = -5n; out.push(String(g[0])); try { g[0] = 1; } catch (e) { out.push(e.name); }
var rb = new ArrayBuffer(4, { maxByteLength: 8 }), r = new Uint8Array(rb); r[5] = 1; rb.resize(8); r[5] = 2; out.push([r[5], r.length].join()); rb.resize(2); r[1] = 4; r[3] = 4; out.push([r[1], r[3], r.length].join());
var d = new ArrayBuffer(8), q = new Int32Array(d); q[1] = 3; d.transfer(); q[1] = 4; out.push([q[1], q.length].join());
var o = { get 0() { return "got"; } }; out.push(o[0]); var s = new String("abc"); out.push(s[1]); var args = (function () { arguments[0] = 5; return arguments[0]; })(1); out.push(args);
out.join("\n")
