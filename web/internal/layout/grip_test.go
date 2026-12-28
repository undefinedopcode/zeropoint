package layout

import "testing"

// A box's scrollbar and grip are over what's in it, layers too, and
// under what's over the box.
func TestBarsOverLayers(t *testing.T) {
	for _, c := range []struct {
		in, after string
		bar       bool
	}{
		{"", "", true},
		{"position:relative", "", true},
		{"position:relative;z-index:3", "", true},
		{"position:relative", "position:absolute;left:0;top:0;width:100px;height:100px", false},
		{"position:relative;z-index:3", "position:absolute;left:0;top:0;width:100px;height:100px;z-index:4", false},
	} {
		p, doc := lay(t, page+`<div id=s style="width:100px;height:100px;overflow:auto;resize:both"><div style="height:300px;`+c.in+`"></div></div><div style="`+c.after+`"></div>`, 400)
		_, _, bar := p.At(97, 20, 0)
		if (bar != nil) != c.bar || bar != nil && (bar.Node != doc.ByID("s") || bar.Grip) {
			t.Errorf("%q, %q: bar %+v", c.in, c.after, bar)
		}
		if _, _, g := p.At(95, 95, 0); (g != nil && g.Grip) != c.bar {
			t.Errorf("%q, %q: grip %+v", c.in, c.after, g)
		}
	}
}
