package web

import (
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

// requestFullscreen from a press puts the element in fullscreen (its
// promise, fullscreenchange, :fullscreen, the window's effect), and
// exitFullscreen takes it out; without a press it's refused. (The
// promise settles before the event, as in browsers.)
func TestFullscreen(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>#d:fullscreen { color: rgb(1, 2, 3) }</style>
<div id=d style="width:50px;height:20px">x</div><script>
var log = [];
document.addEventListener("fullscreenchange", function (e) { log.push("change:" + e.target.id + ":" + e.bubbles + e.composed); });
document.addEventListener("fullscreenerror", function (e) { log.push("error:" + e.target.id); });
var d = document.getElementById("d");
d.requestFullscreen().then(function () { log.push("ok"); }, function (e) { log.push("rejected:" + e.name); });
</script>`), "https://e.com/")
	waitFor(t, z, "log.length >= 2")
	if got := eval(t, z, "log.join(' ')"); got != "rejected:TypeError error:d" {
		t.Fatalf("without a press: %s", got)
	}
	z.userActivated()
	eval(t, z, `log = []; d.requestFullscreen().then(function () { log.push("ok:" + (document.fullscreenElement === d) + ":" + getComputedStyle(d).color + ":" + getComputedStyle(d).position); })`)
	waitFor(t, z, "log.length >= 2")
	if got := eval(t, z, "log.join(' ')"); got != "ok:true:rgb(1, 2, 3):fixed change:d:truetrue" {
		t.Fatalf("with a press: %s", got)
	}
	on := false
	for _, ef := range z.effects {
		if f, ok := ef.(zp.WebFullscreen); ok {
			on = f.On
		}
	}
	if !on {
		t.Errorf("no WebFullscreen{On} effect: %v", z.effects)
	}
	eval(t, z, `log = []; document.exitFullscreen().then(function () { log.push("exited:" + document.fullscreenElement); })`)
	waitFor(t, z, "log.length >= 2")
	if got := eval(t, z, "log.join(' ')"); got != "exited:null change:d:truetrue" {
		t.Fatalf("exit: %s", got)
	}
}
