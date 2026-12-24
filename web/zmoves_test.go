package web

import (
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// The pointer's moves come to the page as in browsers: many while it's
// busy are one, telling of all; and a press has them go before it.
func TestThreadMovesMerged(t *testing.T) {
	w := newThreadWindow(t, `<!doctype html><title>m</title><body style="margin:0;height:300px"><script>
var log = [], n = 0, moved = 0, all = [];
onpointermove = function (e) { var c = e.getCoalescedEvents(); n++; moved += e.movementX;
  c.forEach(function (x) { all.push(x.clientX); if (!(x instanceof PointerEvent) || !x.isTrusted || x.target !== e.target) all.push("bad"); });
  log.push("move" + e.clientX); };
onpointerdown = function (e) { log.push("down" + e.clientX + ":" + e.getCoalescedEvents().length); };
</script>`)
	w.until(t, 5*time.Second, "loaded", func() bool { return w.state.Title == "m" })
	w.settle()
	move := func(x float32) {
		w.z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: 50, Time: time.Now()})
	}
	move(10)
	w.settle()
	w.z.postQuiet(func() { time.Sleep(60 * time.Millisecond) }) // a busy page
	time.Sleep(10 * time.Millisecond)
	for x := float32(11); x <= 50; x++ {
		move(x)
	}
	w.z.Pointer(zp.WebPointer{Action: zp.WebPress, X: 50, Y: 50, Time: time.Now()})
	got := ""
	w.z.call(10*time.Second, func() {
		got = eval(t, w.z, `log.join() + " " + n + " " + moved + " " + all.length + " " + all[0] + " " + all[40]`)
	})
	if want := "move10,move50,down50:0 2 50 41 10 50"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if strings.Contains(got, "bad") {
		t.Error("the events aren't as the move is")
	}

	// One that's rested has the first at once, and the last isn't lost.
	w.z.Pointer(zp.WebPointer{Action: zp.WebRelease, X: 50, Y: 50, Time: time.Now()})
	w.z.call(10*time.Second, func() { eval(t, w.z, `log = [], n = 0, ""`) })
	time.Sleep(3 * moveEvery)
	for x := float32(100); x < 200; x++ {
		move(x)
		time.Sleep(time.Millisecond)
	}
	w.until(t, 5*time.Second, "at the last", func() bool {
		w.z.th.mu.Lock()
		defer w.z.th.mu.Unlock()
		return w.z.th.move == nil
	})
	w.z.call(10*time.Second, func() { got = eval(t, w.z, `log[0] + " " + log[log.length - 1] + " " + (n < 40)`) })
	if want := "move100 move199 true"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
