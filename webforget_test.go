package zeropoint_test

import (
	"runtime"
	"testing"
	"time"
	"weak"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web"
)

// A window that has shown pages since closed keeps none of them, but for
// the last it showed, perhaps.
func TestWebClosedForgotten(t *testing.T) {
	th := zp.LightTheme
	h := zp.NewHarness(t, zp.Text("start"))
	var was []weak.Pointer[web.Zero]
	func() {
		for i := range 5 {
			z := web.NewZero(web.ZeroOptions{Scripts: true})
			z.LoadHTML(`<!doctype html><title>x</title><p>x <input id=i><img src="data:image/svg+xml,<svg xmlns='http://www.w3.org/2000/svg' width='9' height='9'/>"><script>setInterval(function(){}, 1e6)</script>`, "https://e.com/")
			z.WaitLoaded(2 * time.Second)
			h.Show(zp.Col(zp.WebView(&th, "page", z).Key(string(rune('a' + i))).W(zp.Px(800)).H(zp.Px(500)).Shrink(0)).Grow(1))
			h.Frame()
			h.Frame()
			h.Events()
			z.Close()
			h.Frame() // (one more, before the app takes it away)
			was = append(was, weak.Make(z))
		}
	}()
	h.Show(zp.Text("end"))
	h.Frame()
	left := 0
	for range 20 {
		runtime.GC()
		left = 0
		for _, w := range was {
			if w.Value() != nil {
				left++
			}
		}
		if left == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Errorf("%d of %d closed pages are still there", left, len(was))
	runtime.KeepAlive(h)
}
