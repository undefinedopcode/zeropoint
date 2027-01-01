package web

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// A click a key makes is the key's interaction, the click a label passes on
// is none, and the first input is the first press or key, in the timeline.
func TestInteractions(t *testing.T) {
	z := scripted(t, onePage(`<button id=b>b</button><label id=l for=c>label</label><input type=checkbox id=c>
<script>var L=[];for(const n of ["keydown","click","pointerdown"])addEventListener(n,()=>{for(var t=performance.now()+20;performance.now()<t;);},true);
new PerformanceObserver(l=>L.push(...l.getEntries())).observe({type:"event",durationThreshold:16})</script>`), "https://e.com/")
	z.relayout()
	eval(t, z, `b.focus();1`)
	z.Key(zp.WebKey{Key: zp.KeyEnter, Text: "\r", Pressed: true})
	z.Key(zp.WebKey{Key: zp.KeyEnter})
	z.Settle(testText, 800, 600, 300*time.Millisecond)
	x, y := centre(t, z, "l")
	for _, a := range []zp.WebPointerAction{zp.WebMove, zp.WebPress, zp.WebRelease} {
		z.Pointer(zp.WebPointer{Action: a, Button: zp.ButtonLeft, X: x, Y: y})
	}
	z.Settle(testText, 800, 600, 300*time.Millisecond)
	got := eval(t, z, `var ids={};L.filter(e=>/^(keydown|click|pointerdown)$/.test(e.name)).map(e=>e.name+":"+(e.target?e.target.id:"")+(e.interactionId?(ids[e.interactionId]=ids[e.interactionId]||Object.keys(ids).length+1):0)).join()+" "+performance.getEntriesByType("first-input").map(e=>e.name)+" "+c.checked`)
	if want := "keydown:b1,click:b1,pointerdown:l2,click:l2,click:c0 keydown true"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
