package layout

import "testing"

// A box in a position-area is aligned in it, auto margins or not.
func TestAreaAligned(t *testing.T) {
	src := page + `<style>body{margin:0}#c{position:relative;width:600px;height:500px}
#an{position:absolute;left:300px;top:300px;width:40px;height:30px;anchor-name:--a}
.p{position:absolute;position-anchor:--a;width:50px;height:20px}</style><div id=c><div id=an></div>
<div class=p id=a style="position-area:left;margin:auto;inset:0"></div>
<div class=p id=b style="position-area:left;place-self:center"></div>
<div class=p id=d style="position-area:top;inset:10px 20px"></div>
<div class=p id=e style="position-area:left;right:10px;top:4px"></div>
<div class=p id=f style="position-area:center;place-self:end;inset:3px"></div>
<div class=p id=g style="position-area:left;place-self:unsafe center;width:900px"></div></div>`
	p, doc := lay(t, src, 700)
	for id, want := range map[string][2]float32{"a": {250, 305}, "b": {125, 240}, "d": {295, 270}, "e": {240, 4}, "f": {287, 307}, "g": {-300, 240}} {
		b := p.BoxOf(doc.ByID(id))
		if !near(b.X, want[0]) || !near(b.Y, want[1]) {
			t.Errorf("%s at %g,%g, not %g,%g", id, b.X, b.Y, want[0], want[1])
		}
	}
}

// A button with nothing in it stands on its content box's bottom edge.
func TestEmptyButtonBaseline(t *testing.T) {
	p, doc := lay(t, page+`<style>button{border:solid 15px;margin:25px;height:40px;padding:0}</style><div><i id=i style="display:inline-block;width:1px;height:1px"></i><button id=a></button></div>`, 700)
	i, a := p.BoxOf(doc.ByID("i")), p.BoxOf(doc.ByID("a"))
	if d := i.Y + i.H - a.Y; !near(d, 25) {
		t.Errorf("its baseline's %g down it, not 25", d)
	}
}
