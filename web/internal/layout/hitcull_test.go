package layout

import "testing"

// What's scaled to nothing isn't under the pointer, and hit tests that
// pass over what's away from the point find what all of it gives.
func TestHitCulled(t *testing.T) {
	p, doc := lay(t, page+`<div id=a style="height:100px">a</div>
<div style="position:absolute;top:0;left:0;width:200px;height:200px;transform:scale(0)">gone</div>
<div id=b style="position:absolute;top:300px;left:50px;width:40px;height:40px;transform:rotate(45deg)"><i id=c style="position:absolute;left:100px;top:0;width:20px;height:20px">c</i></div>
<div style="overflow:hidden;height:50px"><p id=d style="margin:0;height:400px">d</p></div>`, 600)
	if n, _ := p.Hit(20, 20, 0); n != doc.ByID("a") {
		t.Errorf("under what's scaled to nothing: %v", n)
	}
	p.check = true
	for y := float32(0); y < 500; y += 7 {
		for x := float32(0); x < 600; x += 7 {
			p.Hit(x, y, 0)
			p.HitAll(x, y, 0)
		}
	}
	seen := false
	for y := float32(300); y < 480; y += 3 {
		for x := float32(50); x < 250; x += 3 {
			n, _ := p.Hit(x, y, 0)
			seen = seen || n == doc.ByID("c")
		}
	}
	if !seen {
		t.Error("what sticks out of a turned box isn't hit")
	}
}
