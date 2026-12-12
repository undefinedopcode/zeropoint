// Arrays: push, then map, filter and reduce with callbacks.
function run(n) {
  const a = [];
  for (let i = 0; i < n; i++) a.push(i);
  const b = a.map(x => x * 2).filter(x => x % 3 === 0);
  return b.reduce((s, x) => s + x, 0) % 1000000007 + a.length - n;
}
