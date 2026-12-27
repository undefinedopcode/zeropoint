package web

import (
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

// lockAsked takes the page's effects as the toolkit does: whether it
// asked for the pointer lock (on), or let it go (off).
func lockAsked(z *Zero) (on, off bool) {
	var s zp.WebState
	z.Update(&s)
	for _, e := range s.Effects {
		if l, ok := e.(zp.WebPointerLock); ok {
			on, off = on || l.On, off || !l.On
		}
	}
	return
}

func TestPointerLock(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0"><div id=a style="height:100px"></div><div id=b style="height:100px"></div><script>
var L=[];"mousemove mousedown mouseup click wheel".split(" ").forEach(function(k){document.addEventListener(k,function(e){L.push(k+"@"+e.target.id+" "+e.clientX+","+e.clientY+(k==="mousemove"?" "+e.movementX+","+e.movementY+"/"+e.getCoalescedEvents:""))})});
document.addEventListener("pointermove",function(e){L.push("co"+e.getCoalescedEvents().length)});
document.onpointerlockchange=function(){L.push("change "+(document.pointerLockElement&&document.pointerLockElement.id))};
document.onpointerlockerror=function(){L.push("error")};
function lock(el){el.requestPointerLock().then(function(){L.push("ok")},function(e){L.push(e.name)})}
function take(){var s=L.join("; ").replace(/\/undefined/g,"");L=[];return s}</script>`), "https://e.com/")
	want := func(what, w string) {
		t.Helper()
		eval(t, z, "1")
		if got := eval(t, z, "take()"); got != w {
			t.Errorf("%s: %s\nnot %s", what, got, w)
		}
	}
	eval(t, z, "lock(a)")
	waitJS(t, z, "L.length>1")
	want("without a press", "error; NotAllowedError")

	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: 50, Y: 150})
	z.Pointer(zp.WebPointer{Action: zp.WebPress, X: 50, Y: 150})
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, X: 50, Y: 150})
	eval(t, z, "take(); lock(a)")
	if on, _ := lockAsked(z); !on {
		t.Fatal("the toolkit wasn't asked for the lock")
	}
	z.PointerLock(zp.WebLocked)
	waitJS(t, z, "L.length>1")
	want("locked", "ok; change a")

	z.Pointer(zp.WebPointer{Action: zp.WebMove, Relative: true, DX: 3.75, DY: -2, X: 50, Y: 150})
	z.Pointer(zp.WebPointer{Action: zp.WebMove, Relative: true, DX: 1.25, DY: 0, X: 50, Y: 150})
	z.Pointer(zp.WebPointer{Action: zp.WebPress, X: 50, Y: 150})
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, X: 50, Y: 150})
	z.Scroll(zp.WebScroll{DY: 10})
	want("held", "co1; mousemove@a 50,150 3,-2; co1; mousemove@a 50,150 2,0; mousedown@a 50,150; mouseup@a 50,150; click@a 50,150; wheel@a 50,150")

	eval(t, z, "lock(b)")
	z.PointerLock(zp.WebLocked)
	waitJS(t, z, "L.length>1")
	want("another element", "ok; change b")
	z.Key(zp.WebKey{Key: zp.KeyEscape, Pressed: true})
	waitJS(t, z, "L.length>0")
	want("Escape", "change null")
	if _, off := lockAsked(z); !off {
		t.Error("the toolkit has the lock still")
	}

	eval(t, z, "lock(b)")
	z.PointerLock(zp.WebLocked)
	waitJS(t, z, "L.length>1")
	eval(t, z, "take(); b.remove()")
	waitJS(t, z, "L.length>0")
	want("removed", "change null")
}

func TestScreenWakeLock(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><p>x`), "https://e.com/")
	awake := func() bool {
		var s zp.WebState
		z.Update(&s)
		return s.KeepAwake
	}
	if awake() {
		t.Error("kept on before it's asked")
	}
	eval(t, z, `var L=[],k; navigator.wakeLock.request().then(function(s){ k = s; s.onrelease = function(){ L.push("gone " + s.released) } }); 1`)
	waitJS(t, z, "!!k")
	if !awake() || eval(t, z, "k.type + k.released") != "screenfalse" {
		t.Error("not kept on")
	}
	z.SetVisible(false)
	waitJS(t, z, "L.length>0")
	if got := eval(t, z, "L.join()"); awake() || got != "gone true" {
		t.Errorf("hidden: awake %v, %s", awake(), got)
	}
	eval(t, z, `navigator.wakeLock.request().catch(function(e){ L.push(e.name) }); 1`)
	waitJS(t, z, "L.length>1")
	if got := eval(t, z, "L[1]"); got != "NotAllowedError" {
		t.Errorf("asked while hidden: %s", got)
	}
}
