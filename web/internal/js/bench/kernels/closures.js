// Closure-heavy calls: closures made in a loop and called through
// higher-order helpers.
function counter(start) { let c = start; return () => ++c; }
function twice(f, x) { return f(f(x)); }
function run(n) {
  let total = 0;
  for (let i = 0; i < n; i++) {
    const next = counter(i);
    next();
    total = (total * 7 + twice(x => x + next() - 2, i)) % 1000003;
  }
  return total;
}
