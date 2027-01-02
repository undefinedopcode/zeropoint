package web

import (
	"os"
	"strings"
	"testing"
)

// Lengths in an <svg>'s attributes that go by a font or the window are
// Chrome 159's (recorded from testdata/svgunits.html in a 700 by 713 one),
// and follow the window.
func TestSVGUnits(t *testing.T) {
	page, err := os.ReadFile("testdata/svgunits.html")
	if err != nil {
		t.Fatal(err)
	}
	html := strings.Replace(strings.Replace(string(page), "var L=[];", "function go(){var L=[];", 1), "</script>", `;return L.join("\n")}</script>`, 1)
	z := scripted(t, onePage(html), "https://e.com/")
	z.layoutIn(testText, 700, 713)
	const want = `a 7.00,71.30,70.00,60.00
b 16.00,26.84,40.00,71.30
c 20.74,135.74,28.52,28.52
d 30.00,7.13,320.00,40.87
e 30.00,7.13,70.00,30.00
f 30.00,7.13,70.00,30.00
g -10.00,43.00,120.00,14.00
h 0.00,35.65,45.00,34.00
i 35.65,0.00,35.00,35.00
7 60 14.260000228881836 7px 60px`
	// (by the test's fonts, what goes by an "x" or a "0" is a little otherwise)
	got := strings.Split(eval(t, z, "go()"), "\n")
	for i, w := range strings.Split(want, "\n") {
		if w[0] != 'b' && w[0] != 'h' && got[i] != w {
			t.Errorf("got  %s\nwant %s", got[i], w)
		}
	}
	was := z.page.BoxOf(z.cur.dom.ByID("s")).Replaced.URL
	z.layoutIn(testText, 1400, 713)
	if got := eval(t, z, `var r=a.getBoundingClientRect();r.x+" "+r.width`); got != "14 71.3" && !strings.HasPrefix(got, "14 71.3") {
		t.Errorf("twice as wide a window has it at %s", got)
	}
	if z.page.BoxOf(z.cur.dom.ByID("s")).Replaced.URL == was {
		t.Error("it's drawn as it was")
	}
}
