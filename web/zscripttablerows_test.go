package web

import "testing"

// insertRow and deleteRow with no index act on the last of rows, found from
// the end: in the tfoot if it has any, a tbody or the table, the thead.
func TestLastRow(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><p id=p></p><script>
const out = [];
for (const s of ["", "<tbody>", "<tr>", "<thead><tr>", "<thead><tr><tbody>", "<tfoot><tr><tbody><tr>", "<tfoot><tbody><tr>", "<tbody><tr><tbody>", "<tbody><tr><tr><tbody><tr>",
	"<tfoot><tr><tfoot>", "<thead><tr><tr><thead>", "<caption>c<colgroup><col>", "<tbody><tr><td><table><tr></table>"]) {
	for (const way of ["insertRow", "deleteRow"]) {
		const a = document.createElement("div"); a.innerHTML = "<table>" + s + "</table>";
		const b = a.cloneNode(true), t = a.firstChild, u = b.firstChild, n = u.rows.length;
		const made = t[way](-1);
		if (way == "insertRow") { const m = u.insertRow(n); if (!made || [...t.rows].indexOf(made) != [...u.rows].indexOf(m)) out.push("where"); }
		else if (n) u.deleteRow(n - 1);
		if (a.innerHTML != b.innerHTML) out.push(way + " " + s + ": " + a.innerHTML + " not " + b.innerHTML);
	}
}
const T = document.createElement("table"); // moved about by hand
const tr = T.insertRow(); T.append(tr); T.createTFoot().insertRow(); T.insertRow(); T.append(document.createElement("tr")); T.insertRow(-1).id = "x"; T.tFoot.deleteRow(-1);
out.push(T.innerHTML);
try { T.insertRow(9) } catch (e) { out.push(e.name) }
try { HTMLTableElement.prototype.insertRow.call(document.body) } catch (e) { out.push(e.name) }
p.textContent = out.join("; ");
</script>`), "https://e.com/")
	want := `<tbody></tbody><tr></tr><tfoot><tr></tr><tr></tr></tfoot><tr></tr>; IndexSizeError; TypeError`
	if got := z.cur.dom.ByID("p").TextContent(); got != want {
		t.Errorf("%s\nnot\n%s", got, want)
	}
}
