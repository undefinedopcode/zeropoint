package web

import (
	"testing"
	"time"
)

// What goes by a scroller moves as the user scrolls it, and the page asks
// for no frames while they don't: by scripts or by styles alone.
func TestScrollTimelineScrolled(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body { margin: 0; height: 2600px }
@keyframes k { from { width: 0px } to { width: 200px } }
#a { position: fixed; height: 10px; background: red; animation: k linear; animation-timeline: scroll(root) }
</style><div id=a></div><div id=b></div><script>
b.animate({ marginLeft: ['0px', '100px'] }, { timeline: new ScrollTimeline() });
var ws = '[getComputedStyle(a).width, getComputedStyle(b).marginLeft].join()';
</script>`), "https://e.com/")
	for _, c := range []struct {
		y    float32
		want string
	}{{0, "0px,0px"}, {500, "50px,25px"}, {1000, "100px,50px"}, {200, "20px,10px"}} {
		z.scrollTo(c.y)
		z.Settle(testText, 800, 600, time.Second)
		if got := eval(t, z, `eval(ws)`); got != c.want {
			t.Errorf("at %v: %s, want %s", c.y, got, c.want)
		}
		z.Settle(testText, 800, 600, time.Second)
		if z.moving {
			t.Errorf("at %v: it asks for frames though nothing moves", c.y)
		}
	}
	woken := 0
	z.Notify(func() { woken++ })
	for range 10 {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
	}
	if woken > 2 {
		t.Errorf("woken %d times while idle", woken)
	}
}
