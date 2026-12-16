package web

import (
	"testing"
	"time"
)

// element.animate: what it shows steps with the frames; its timing model
// (pausing, seeking, finishing) and promises and events go as scripts
// see them.
func TestWebAnimations(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin: 0"><div id=d style="width: 100px; height: 10px"></div><script>
var log = [], d = document.getElementById("d");
</script>`), "https://e.com/")
	t0 := time.Now().Add(time.Second)
	frame := func(ms int) {
		z.frameNow = t0.Add(time.Duration(ms) * time.Millisecond)
		z.relayout()
	}
	frame(0)
	eval(t, z, `window.a = d.animate([{opacity: 0, width: "100px"}, {opacity: 1, width: "300px"}], {duration: 1000, fill: "forwards"});
a.ready.then(() => log.push("ready")); a.finished.then(() => log.push("finished")); a.onfinish = e => log.push("onfinish:" + e.currentTime);
log.push(a.playState + ":" + a.pending); ""`)
	frame(0)
	frame(500)
	near(t, "opacity halfway", float64(styleOf(z, "d").Opacity), 0.5)
	if w := z.page.Places()[z.cur.dom.ByID("d")].W; w < 195 || w > 205 {
		t.Errorf("width halfway: %v", w)
	}
	if got := eval(t, z, `[Math.round(a.currentTime), a.playState, a.effect.getComputedTiming().progress, d.getAnimations().length, getComputedStyle(d).opacity].join("|")`); got != "500|running|0.5|1|0.5" {
		t.Errorf("halfway: %s", got)
	}
	frame(1100)
	frame(1150)
	near(t, "opacity filled", float64(styleOf(z, "d").Opacity), 1)
	if got := eval(t, z, `log.push(a.playState + ":" + a.currentTime); log.join(",")`); got != "running:true,ready,finished,onfinish:1000,finished:1000" {
		t.Errorf("log: %s", got)
	}

	// Paused, seeked, cancelled.
	eval(t, z, `window.b = d.animate({opacity: [1, 0]}, 1000); b.pause(); b.currentTime = 250; ""`)
	frame(1200)
	frame(1300)
	near(t, "seeked, paused", float64(styleOf(z, "d").Opacity), 0.75)
	if got := eval(t, z, `b.playState + "|" + b.currentTime`); got != "paused|250" {
		t.Errorf("paused: %s", got)
	}
	eval(t, z, `b.finished.catch(e => log.push("cancel:" + e.name)); b.cancel(); ""`)
	frame(1400)
	frame(1450)
	near(t, "cancelled", float64(styleOf(z, "d").Opacity), 1) // (a still fills)
	if got := eval(t, z, `[b.playState, b.currentTime, log[log.length - 1]].join("|")`); got != "idle||cancel:AbortError" {
		t.Errorf("cancelled: %s", got)
	}

	// Replaced: a later filling animation of the same property removes an
	// earlier one; commitStyles writes its values into the style.
	eval(t, z, `window.c = d.animate({opacity: [0, 0.4], width: ["10px", "50px"]}, {duration: 100, fill: "forwards"}); a.onremove = () => log.push("removed"); ""`)
	frame(1500)
	frame(1700)
	frame(1750)
	near(t, "replacing", float64(styleOf(z, "d").Opacity), 0.4)
	if got := eval(t, z, `c.commitStyles(); [a.replaceState, log[log.length - 1], d.style.opacity, d.style.width, document.getAnimations().length].join("|")`); got != "removed|removed|0.4|50px|1" {
		t.Errorf("replaced: %s", got)
	}
	// Bad input throws.
	if got := eval(t, z, `var errs = []; for (const f of [() => d.animate([{opacity: 0, offset: 0.8}, {opacity: 1, offset: 0.2}]),
  () => d.animate({opacity: [0, 1]}, {duration: -1}), () => d.animate({opacity: [0, 1]}, {easing: "nope"})]) {
  try { f(); errs.push("none"); } catch (e) { errs.push(e.name); } }
errs.join(",")`); got != "TypeError,TypeError,TypeError" {
		t.Errorf("errors: %s", got)
	}
}
