package web

import "testing"

// TestMarkersInert presses a scroll marker and a scroll button where one
// thing or another is inert: a marker goes by its group and the container,
// not by the element it's for, as in Chrome.
func TestMarkersInert(t *testing.T) {
	for _, c := range []struct{ css, js, marker, button string }{
		{"", "", "500", "true"},
		{"", "target.inert = true", "500", "true"},
		{"", "q.inert = true", "500", "true"},
		{"#q{interactivity:inert}", "", "500", "true"},
		{"", "scroller.inert = true", "0", "false"},
		{"#scroller{interactivity:inert}", "", "0", "false"},
		{"", "w.inert = true", "0", "false"},
		{".item::scroll-marker{interactivity:inert}", "", "0", "true"},
		{"#scroller::scroll-marker-group{interactivity:inert}.item::scroll-marker{interactivity:auto}", "", "0", "true"},
		{"#scroller{interactivity:inert}#scroller::scroll-marker-group{interactivity:auto}", "", "0", "false"},
		{"#scroller::scroll-button(down){interactivity:inert}", "", "500", "false"},
		{"#target{interactivity:inert}.item::scroll-marker{interactivity:inherit}", "", "500", "true"},
	} {
		z := scripted(t, onePage(`<!doctype html><style>body{margin:0}#scroller{width:100px;height:100px;overflow-y:scroll;scroll-marker-group:before}#scroller::scroll-marker-group{height:100px}.item{height:100px}.item::scroll-marker{content:"X";display:block;width:20px;height:20px}#scroller::scroll-button(down){content:"v";position:fixed;left:200px;top:0;width:20px;height:20px}#filler{height:400px}`+c.css+
			`</style><div id=w><div id=scroller><div class=item></div><div id=filler></div><div id=q><div id=target class=item></div></div></div></div><script>`+c.js+`</script>`), "https://e.com/")
		press(z, 10, 30)
		if got := eval(t, z, `String(scroller.scrollTop)`); got != c.marker {
			t.Errorf("%s %s: the marker scrolls to %s, want %s", c.css, c.js, got, c.marker)
		}
		z.EvalScript(`scroller.scrollTop = 0`)
		press(z, 205, 5)
		if got := eval(t, z, `String(scroller.scrollTop > 0)`); got != c.button {
			t.Errorf("%s %s: the button scrolls: %s, want %s", c.css, c.js, got, c.button)
		}
	}
}
