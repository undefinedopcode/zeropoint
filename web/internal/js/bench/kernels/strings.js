// String building: concatenation, templates, join, slicing.
function run(n) {
  let s = "", parts = [];
  for (let i = 0; i < n; i++) {
    s += i.toString(36);
    parts.push(`item-${i}:${s.length}`);
  }
  const joined = parts.join(",");
  let h = 0;
  for (let i = 0; i < joined.length; i += 7) h = (h * 31 + joined.charCodeAt(i)) % 1000003;
  return h + s.slice(-3).length + joined.length;
}
