package layout

import (
	"fmt"
	"strings"
	"testing"
)

// Which borders a collapsed table's edges get, columns' and groups' too,
// and what the cells and the table make room for.
func TestCollapsedEdges(t *testing.T) {
	edges := func(p *Page, b *Box) string {
		tg := b.tg
		var sb strings.Builder
		row := func(es []gridEdge) {
			for _, e := range es {
				sb.WriteString(fmt.Sprintf("%g", e.width()))
			}
			sb.WriteByte(' ')
		}
		for r := 0; r <= len(tg.rows); r++ {
			row(tg.hz[r*tg.ncols : (r+1)*tg.ncols])
			if r < len(tg.rows) {
				row(tg.vt[r*(tg.ncols+1) : (r+1)*(tg.ncols+1)])
			}
		}
		return strings.TrimSpace(sb.String())
	}
	for _, c := range []struct{ src, want string }{
		{`<colgroup span=2 style="border:3px solid"></colgroup><tr><td><td><td>`, "330 3030 330"},
		{`<col span=2 style="border:3px solid"><tr><td><td><td>`, "330 3330 330"},
		{`<colgroup style="border:3px solid"><col span=2 style="border:1px solid"></colgroup><tr><td><td><td>`, "330 3130 330"},
		{`<tr><td colspan=2 style="border:1px solid"><tr style="border:2px solid"><td><td>`, "11 101 22 202 22"},
		{`<tr><td rowspan=2><td><tr style="border:2px solid"><td><td>`, "000 0000 022 2002 222"},
		{`<tr><td style="border:1px solid"><td style="border:1px hidden">`, "10 100 10"},
	} {
		p, doc := lay(t, page+`<style>table{border-collapse:collapse}</style><table id=t>`+c.src+`</table>`, 400)
		if got := edges(p, p.BoxOf(doc.ByID("t"))); got != c.want {
			t.Errorf("%s:\n %s, want\n %s", c.src, got, c.want)
		}
	}
}
