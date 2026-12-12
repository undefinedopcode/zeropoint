// A numeric loop: integer and float arithmetic, bit operations.
function run(n) {
  let s = 0, f = 0.5;
  for (let i = 0; i < n; i++) {
    s = (s + i * i) % 1000003;
    s ^= (i << 3) & 0xffff;
    f = f * 1.0000001 + Math.sqrt(i) * 1e-9;
  }
  return s + Math.floor(f);
}
