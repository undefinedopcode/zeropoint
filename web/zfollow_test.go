package web

import "testing"

// A menu opened on a page that's been scrolled opens under its button, and
// stays there.
func TestPopoverScrolledPage(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body{margin:0;height:3000px}#b{position:absolute;top:900px;left:100px;width:100px;height:30px}
#m{position-area:bottom span-right;margin:0;border:0;padding:0;width:120px;height:60px}</style>
<button id=b popovertarget=m>menu</button><div id=m popover>items</div><script>scrollTo(0,800);b.click()</script>`), "https://e.com/")
	const at = `(()=>{const r=m.getBoundingClientRect(),q=b.getBoundingClientRect();return [r.x-q.x,r.y-q.bottom,q.y].map(Math.round).join()})()`
	if got := eval(t, z, at); got != "0,0,100" {
		t.Errorf("opened at %s, not 0,0,100", got)
	}
	eval(t, z, `scrollTo(0,850)`)
	if got := eval(t, z, at); got != "0,0,50" {
		t.Errorf("scrolled, it's at %s, not 0,0,50", got)
	}
}
