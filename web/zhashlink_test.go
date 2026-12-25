package web

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// A click on <a href="#">, a person's or a script's, goes to the top of
// the page, which isn't loaded again; a second adds nothing to the
// history (all as in Chrome, but for location.href, which leaves out the
// "#").
func TestEmptyFragmentLink(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0;height:3000px"><div style="height:500px"></div>
<a id=p href="#" style="display:block;height:40px">x</a><a id=q href="#" onclick="return false">y</a>
<script>var log = []; addEventListener("hashchange", () => log.push("hash")); addEventListener("popstate", () => log.push("pop"));</script>`), "https://e.com/")
	settle := func() {
		z.Settle(testText, 800, 600, time.Second)
		time.Sleep(50 * time.Millisecond)
		z.Settle(testText, 800, 600, time.Second)
	}
	is := func(what, want string) {
		t.Helper()
		if got := eval(t, z, `[window.same, location.href, scrollY, history.length, log.join()].join(" ")`); got != want {
			t.Errorf("%s: %s, want %s", what, got, want)
		}
	}
	eval(t, z, "window.same = 1; scrollTo(0, 300)")
	settle()
	z.Pointer(zp.WebPointer{Action: zp.WebPress, X: 5, Y: 210})
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, X: 5, Y: 210})
	settle()
	is("clicked", "1 https://e.com/ 0 2 pop,hash")
	eval(t, z, "scrollTo(0, 300); q.click()")
	settle()
	is("prevented", "1 https://e.com/ 300 2 pop,hash")
	eval(t, z, "p.click()")
	settle()
	is("by a script", "1 https://e.com/ 0 2 pop,hash,pop")
}
