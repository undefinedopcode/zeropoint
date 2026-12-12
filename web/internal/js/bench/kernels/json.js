// A JSON round trip of a small object graph.
function run(n) {
  let size = 0;
  for (let i = 0; i < n; i++) {
    const doc = { id: i, name: "row " + i, tags: ["a", "b", "c"], nested: { ok: i % 2 === 0, v: [i, i + 1, i + 2] } };
    const rows = [];
    for (let j = 0; j < 10; j++) rows.push(doc);
    const text = JSON.stringify({ rows: rows });
    const back = JSON.parse(text);
    size += back.rows.length + back.rows[3].nested.v[2] - i;
  }
  return size * 100 + n;
}
