package layout

import "testing"

// What's placed by an anchor goes with it as what that's in scrolls, and
// is hidden when the anchor's scrolled out of view.
func TestFollowAnchor(t *testing.T) {
	src := page + `<style>body{margin:0}
#s{width:200px;height:100px;overflow:auto}
#a{anchor-name:--a}
#t{position:absolute;position-anchor:--a;left:anchor(left);top:anchor(bottom);width:40px;height:20px}
</style><div id=s><div style="height:30px"></div><div style="height:20px;padding-left:50px"><span id=a>x</span></div><div style="height:500px"></div></div><div id=t></div>`
	p, doc := lay(t, src, 400)
	a, b := doc.ByID("a"), doc.ByID("t")
	at := func() (dx, dy float32) {
		v := p.View(p, 0, 0, 300)
		ra, ok := v.Rect(a)
		rb, ok2 := v.Rect(b)
		if !ok || !ok2 {
			t.Fatal("no boxes")
		}
		return rb[0] - ra[0], rb[1] - ra[1] - ra[3]
	}
	if dx, dy := at(); !near(dx, 0) || !near(dy, 0) {
		t.Errorf("laid out %v, %v from under its anchor", dx, dy)
	}
	p.ScrollPut(doc.ByID("s"), [2]float32{0, 20}, true)
	if dx, dy := at(); !near(dx, 0) || !near(dy, 0) {
		t.Errorf("scrolled, %v, %v from under its anchor", dx, dy)
	}
	gone := func() bool {
		return p.View(p, 0, 0, 300).pt.gone(p.BoxOf(b))
	}
	if gone() {
		t.Error("hidden with its anchor in view")
	}
	p.ScrollPut(doc.ByID("s"), [2]float32{0, 200}, true)
	if !gone() {
		t.Error("shown with its anchor out of view")
	}
}

// An anchor that's transformed is where it shows.
func TestTurnedAnchor(t *testing.T) {
	src := page + `<style>body{margin:0}</style><div style="width:50px;height:50px;transform:scale(2);transform-origin:0 0;anchor-name:--a"></div>
<div id=t style="position:absolute;position-anchor:--a;left:anchor(right);top:anchor(bottom);width:10px;height:10px"></div>`
	p, doc := lay(t, src, 400)
	if b := p.BoxOf(doc.ByID("t")); !near(b.X, 100) || !near(b.Y, 100) {
		t.Errorf("at %v, %v, not 100, 100", b.X, b.Y)
	}
}

// What has an anchor is placed in all that scrolls.
func TestScrollRoom(t *testing.T) {
	src := page + `<div style="position:relative;overflow:hidden;width:80px;height:80px;padding:10px"><div style="width:180px;height:180px;position:relative;left:20px"><div style="anchor-name:--a"></div></div>
<div id=t style="position:absolute;position-anchor:--a;inset:0"></div><div id=u style="position:absolute;inset:0"></div></div>`
	p, doc := lay(t, src, 400)
	if b := p.BoxOf(doc.ByID("t")); !near(b.W, 200) || !near(b.H, 200) {
		t.Errorf("anchored: %v by %v, not 200 by 200", b.W, b.H)
	}
	if b := p.BoxOf(doc.ByID("u")); !near(b.W, 100) || !near(b.H, 100) {
		t.Errorf("not anchored: %v by %v, not 100 by 100", b.W, b.H)
	}
}
