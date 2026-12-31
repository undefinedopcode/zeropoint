package layout

import "testing"

// A row's item whose height is by its ratio has a definite one, for what's
// a percentage of it. Chrome's.
func TestFlexRatioPercent(t *testing.T) {
	p, doc := lay(t, page+`<div style="display:flex;width:100px"><div id=i style="flex:1 1 0%;height:100%;aspect-ratio:1/1"><div id=c style="height:100%"></div></div></div>`, 600)
	for _, id := range []string{"i", "c"} {
		if r, _ := p.RectOf(doc.ByID(id)); r[3] != 100 {
			t.Errorf("#%s is %v high; want 100", id, r[3])
		}
	}
}
