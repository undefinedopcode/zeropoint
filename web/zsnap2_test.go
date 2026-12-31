package web

import "testing"

// A container snaps as it's laid out, follows what it's snapped to when
// that moves, and starts at its scroll-initial-target.
func TestSnapAgain(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><style>
#s, #i { width: 200px; height: 200px; overflow: hidden; position: relative }
#s { scroll-snap-type: both mandatory }
#s div, #i div { position: absolute }
.big { width: 2000px; height: 2000px }
.t { width: 100px; height: 100px; scroll-snap-align: start }
</style>
<div id=s><div class=big></div><div class=t id=a style="left: 100px; top: 100px"></div><div class=t id=b style="left: 500px; top: 500px"></div></div>
<div id=i><div class=big></div><div style="left: 300px; top: 400px; width: 9px; height: 9px; scroll-initial-target: nearest"></div></div>`), "https://e.com/")
	for _, c := range [][2]string{
		{`s.scrollLeft + " " + s.scrollTop`, "100 100"},
		{`a.style.top = "300px"; s.scrollLeft + " " + s.scrollTop`, "100 300"},
		{`a.style.transform = "translate(10px, 20px)"; s.scrollLeft + " " + s.scrollTop`, "110 320"},
		{`s.scrollTo(490, 480); s.scrollLeft + " " + s.scrollTop`, "500 500"},
		{`i.scrollLeft + " " + i.scrollTop`, "300 400"},
		{`i.scrollTo(5, 6); i.firstChild.style.width = "1000px"; i.scrollLeft + " " + i.scrollTop`, "5 6"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %s, want %s", c[0], got, c[1])
		}
	}
}
