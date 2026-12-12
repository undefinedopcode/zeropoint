// Property-heavy object code: small objects made, read and written,
// two shapes at one site.
function vec(x, y, z) { return { x: x, y: y, z: z }; }
function tagged(x, y, z) { return { tag: 1, x: x, y: y, z: z }; }
function run(n) {
  let acc = vec(0, 0, 0), sum = 0;
  for (let i = 0; i < n; i++) {
    const v = (i & 1) ? vec(i, i + 1, i + 2) : tagged(i, i * 2, 3);
    acc.x += v.x; acc.y += v.y; acc.z += v.z;
    v.w = v.x + v.y;
    sum += v.w % 7;
  }
  return (acc.x + acc.y + acc.z + sum) % 10000019;
}
