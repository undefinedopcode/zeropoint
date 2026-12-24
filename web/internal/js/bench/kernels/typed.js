// Typed arrays by index, as code that shares memory with WebAssembly, or
// draws pixels, uses them.
var bytes = new Uint8Array(4096), clamped = new Uint8ClampedArray(4096);
var ints = new Int32Array(bytes.buffer), floats = new Float32Array(1024), doubles = new Float64Array(1024);

function run(n) {
  bytes.fill(0);
  var sum = 0, i;
  for (i = 0; i < n; i++) {
    var k = i & 4095;
    bytes[k] = bytes[k] + i;
    clamped[k] = i - 100;
  }
  for (i = 0; i < n; i++) {
    var j = i & 1023;
    ints[j] = ints[j] ^ (i * 7);
    floats[j] = i * 0.5;
    doubles[j] = floats[j] + 0.25;
  }
  for (i = 0; i < 1024; i++) sum = (sum + ints[i] + doubles[i] + clamped[i]) % 1000003;
  return sum;
}
