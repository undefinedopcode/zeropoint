package web

import (
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

// A page whose viewport hides its overflow, and an iframe with
// scrolling=no, aren't scrolled by the user, though scripts may.
func TestPinnedPages(t *testing.T) {
	for _, c := range []struct {
		css  string
		want float32
	}{{"", 1}, {"html { overflow: hidden }", 0}, {"body { overflow: hidden }", 0}, {"body { overflow-x: hidden }", 1}, {"html { overflow-y: clip; overflow-x: clip }", 0},
		{"html { overflow: auto } body { overflow: hidden; height: auto }", 1}} {
		z := scripted(t, &site{pages: map[string]string{"https://p.test/": `<!doctype html><style>` + c.css + `</style><div style="height:4000px">x</div><script></script>`}}, "https://p.test/")
		z.Pointer(zp.WebPointer{Action: zp.WebMove, X: 50, Y: 50})
		z.Wheel(0, 100, 0)
		z.stopGlide(nil)
		moved := z.bound(nil)[1] > 0 || z.gesture != nil && z.gesture.has
		if moved != (c.want > 0) {
			t.Errorf("%q: the wheel moved it: %v", c.css, moved)
		}
		if _, ok := z.pageBar(); ok != (c.want > 0) {
			t.Errorf("%q: a scrollbar: %v", c.css, ok)
		}
		if got := eval(t, z, "scrollTo(0, 70); scrollY"); got != "70" {
			t.Errorf("%q: a script scrolled it to %s", c.css, got)
		}
	}
}
