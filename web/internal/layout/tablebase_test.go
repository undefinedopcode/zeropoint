package layout

import "testing"

// A row's baseline is that of the cells with lines, and a table's is its
// first row's; a table's no narrower than what's in it, whatever it says.
func TestTableBaselines(t *testing.T) {
	pg, doc := lay(t, `<!doctype html><style>*{margin:0;padding:0;vertical-align:baseline}table{border-spacing:0}td{width:10px}</style>
<table><tr><td id=a style="padding:50px 0 100px"></td><td id=b><div style="height:7px"></div><p id=p>x</p></td></tr></table>
<div style="width:min-content" id=o><div style="display:table;width:30px;border:0 solid;border-width:0 10px"><div style="width:60px;height:9px"></div></div></div>`, 600)
	b, p := boxOf(t, pg, doc, "b"), boxOf(t, pg, doc, "p")
	if d := p.Y - b.Y; d != 7 {
		t.Errorf("the text is %v down its cell, want 7", d)
	}
	if o := boxOf(t, pg, doc, "o"); o.W != 80 {
		t.Errorf("round a table: %v wide, want 80", o.W)
	}
}
