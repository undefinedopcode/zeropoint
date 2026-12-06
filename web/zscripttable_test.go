package web

import "testing"

// Tables' rows, sections and cells, as collections and by index, and the
// methods that add and take them away.
func TestScriptTables(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>
<table id="t"><caption>c</caption><tfoot><tr id="f"><td>f</td></tr></tfoot>
<thead><tr id="h"><th>h</th></tr></thead>
<tbody><tr id="a"><td>a1</td><td id="a2">a2</td></tr><tr id="b"><td>b</td></tr></tbody></table>
<textarea id="ta" rows="4"></textarea>`), "https://e.com/")
	for _, c := range []struct{ src, want string }{
		{`var t = document.getElementById("t"); [...t.rows].map(r => r.id).join()`, "h,a,b,f"},
		{`t.rows instanceof HTMLCollection && t.tBodies.length === 1 && t.tHead.id === "" && t.tFoot.rows[0].id`, "f"},
		{`[t.caption.textContent, t.tBodies[0].rows.length, document.getElementById("a").cells.length].join()`, "c,2,2"},
		{`["h", "a", "b", "f"].map(id => document.getElementById(id).rowIndex + "/" + document.getElementById(id).sectionRowIndex).join()`, "0/0,1/0,2/1,3/0"},
		{`document.getElementById("a2").cellIndex + "," + document.createElement("td").cellIndex + "," + document.createElement("tr").rowIndex`, "1,-1,-1"},
		{`document.getElementById("ta").rows`, "4"},
		{`var r = t.insertRow(2); r.id = "n"; r.insertCell().textContent = "x"; r.insertCell(0).textContent = "y";
		  [[...t.rows].map(r => r.id).join(), r.parentNode.localName, r.textContent].join("|")`, "h,a,n,b,f|tbody|yx"},
		{`t.insertRow().id = "end"; t.deleteRow(1); [...t.rows].map(r => r.id).join()`, "h,n,b,f,end"}, // (after the last row, in the tfoot)
		{`var err = ""; try { t.insertRow(99) } catch (e) { err = e.name } err`, "IndexSizeError"},
		{`var u = document.createElement("table"); u.insertRow(0).insertCell(); [u.innerHTML, u.createTHead() === u.tHead, u.firstChild.localName].join("|")`,
			"<tbody><tr><td></td></tr></tbody>|true|thead"},
		{`Object.getOwnPropertyDescriptor(HTMLTableElement.prototype, "rows") !== undefined && typeof HTMLTableRowElement.prototype.insertCell`, "function"},
	} {
		if got := eval(t, z, c.src); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.src, got, c.want)
		}
	}
}
