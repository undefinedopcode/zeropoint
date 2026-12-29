package web

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// Number fields step by keys and their buttons, told of as Chrome's.
func TestNumberField(t *testing.T) {
	z := scripted(t, onePage(`<body style="margin:0"><input id=q type=number value=5 step=2 min=1 max=8><br><input id=r type=number value=0.1 step=0.1><script>
var L=[];for(const t of ["mousedown","focus","beforeinput","input","change","mouseup","click"])document.addEventListener(t,e=>L.push(t+(e.data?" "+e.data:"")+" "+e.target.value),true);
function log(){var s=L.join("|");L=[];return s}</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, 50*time.Millisecond)
	is := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s:\n got %s\nwant %s", what, got, want)
		}
	}
	id := func(n string) string { return z.fieldAt(z.cur.dom.ByID(n)).id }
	key := func(n string, k zp.Key) { z.ControlKey(id(n), zp.WebKey{Key: k, Pressed: true}) }
	eval(t, z, "q.focus();log()")
	key("q", zp.KeyUp)
	is("up", eval(t, z, "log()"), "beforeinput 7 5|input 7|change 7")
	key("q", zp.KeyUp)
	is("up at the most", eval(t, z, "log()"), "beforeinput 7 7")
	key("q", zp.KeyDown)
	is("down", eval(t, z, "log()"), "beforeinput 5 7|input 5|change 5")
	eval(t, z, "r.focus()")
	key("r", zp.KeyUp)
	key("r", zp.KeyUp)
	is("tenths", eval(t, z, "log();r.value"), "0.3")
	eval(t, z, "r.stepUp();0")
	is("stepUp", eval(t, z, "r.value"), "0.4")

	p, _ := z.fieldPlace(z.cur.dom.ByID("q"))
	at := func(a zp.WebPointerAction, y float32) {
		z.Pointer(zp.WebPointer{Action: a, Button: zp.ButtonLeft, X: p.CX + p.CW - 7, Y: p.CY + y, Control: id("q"), Held: a == zp.WebMove})
	}
	at(zp.WebMove, 3)
	at(zp.WebPress, 3)
	at(zp.WebRelease, 3)
	is("button", eval(t, z, "log()"), "mousedown 5|focus 5|beforeinput 7 5|input 7|mouseup 7|change 7|click 7")
	at(zp.WebMove, p.CH-3)
	at(zp.WebPress, p.CH-3)
	for end := time.Now().Add(5 * time.Second); eval(t, z, "q.value") != "1" && time.Now().Before(end); {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
	}
	at(zp.WebRelease, p.CH-3)
	is("held", eval(t, z, "log()"), "mousedown 7|beforeinput 5 7|input 5|beforeinput 3 5|input 3|beforeinput 1 3|input 1|mouseup 1|change 1|click 1")
	is("cancelled", eval(t, z, `q.addEventListener("beforeinput",e=>e.preventDefault());log()`), "")
	at(zp.WebPress, 3)
	at(zp.WebRelease, 3)
	is("cancelled", eval(t, z, "log()"), "mousedown 1|beforeinput 3 1|mouseup 1|click 1")
}
