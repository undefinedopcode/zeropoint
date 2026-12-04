package web

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

func framed(t *testing.T, pages map[string]string) *Zero {
	t.Helper()
	return scripted(t, &site{pages: pages}, "https://a.com/")
}

func onlyFrame(t *testing.T, z *Zero) *zframe {
	t.Helper()
	if len(z.frames) != 1 {
		t.Fatalf("%d frames", len(z.frames))
	}
	for _, f := range z.frames {
		return f
	}
	return nil
}

// A cross-origin iframe loads its own document, which runs its own
// scripts in its own runtime; the iframe's load event fires in the page.
func TestFrameLoads(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body style="margin:0"><script>var mine = "parent";</script>
<iframe id=f src="https://b.com/f" style="border:0;width:200px;height:100px" onload="window.loaded = (window.loaded || 0) + 1"></iframe>`,
		"https://b.com/f": `<!doctype html><body><p id=p>in the frame</p><script>document.title = location.href + " " + typeof mine;</script>`,
	})
	f := onlyFrame(t, z)
	if f.w != 200 || f.h != 100 {
		t.Errorf("frame size %vx%v", f.w, f.h)
	}
	if got := eval(t, f.child, `document.title`); got != "https://b.com/f undefined" {
		t.Errorf("frame: %q", got)
	}
	if got := eval(t, z, `String(window.loaded)`); got != "1" {
		t.Errorf("load events: %s", got)
	}
}

// srcdoc is the frame's document; src changing navigates the frame;
// the iframe gone closes its frame.
func TestFrameSourcesAndRemoval(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/":  `<!doctype html><body><iframe id=f srcdoc="<p id=p>from srcdoc</p>"></iframe>`,
		"https://a.com/2": `<!doctype html><title>two</title>`,
	})
	f := onlyFrame(t, z)
	if got := eval(t, f.child, `document.getElementById("p").textContent`); got != "from srcdoc" {
		t.Errorf("srcdoc: %q", got)
	}
	eval(t, z, `var f = document.getElementById("f"); f.removeAttribute("srcdoc"); f.src = "/2"; ""`)
	z.Settle(testText, 800, 600, 2*time.Second)
	if got := eval(t, onlyFrame(t, z).child, `document.title`); got != "two" {
		t.Errorf("after src: %q", got)
	}
	child := onlyFrame(t, z).child
	eval(t, z, `document.getElementById("f").remove(); ""`)
	z.Settle(testText, 800, 600, 2*time.Second)
	if len(z.frames) != 0 {
		t.Errorf("%d frames after removal", len(z.frames))
	}
	if child.js != nil && !child.js.closed {
		t.Error("the frame's scripts weren't closed")
	}
}

// A frame doesn't load the page it's in (a loop), and sandbox without
// allow-scripts runs no scripts.
func TestFrameLoopAndSandbox(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/":  `<!doctype html><body><iframe src="https://a.com/#again"></iframe><iframe sandbox src="https://b.com/s"></iframe>`,
		"https://b.com/s": `<!doctype html><body><script>document.title = "ran"</script>`,
	})
	if len(z.frames) != 2 {
		t.Fatalf("%d frames", len(z.frames))
	}
	for _, f := range z.frames {
		switch f.el.Attr("src") {
		case "https://a.com/#again":
			if got := eval(t, f.child, `String(document.getElementsByTagName("iframe").length)`); got != "0" {
				t.Error("the page loaded itself in a frame")
			}
		default:
			if f.child.js != nil {
				t.Error("a sandboxed frame has scripts")
			}
		}
	}
}

// Pointer and keys over a frame go to the frame's document, in its
// coordinates, and not to the page.
func TestFrameInput(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body style="margin:0"><div style="height:50px"></div>
<iframe src="https://b.com/i" style="border:0;margin-left:20px;width:300px;height:200px"></iframe>
<script>var heard = []; document.addEventListener("click", function () { heard.push("click"); }); document.addEventListener("keydown", function () { heard.push("key"); });</script>`,
		"https://b.com/i": `<!doctype html><body style="margin:0"><button id=b style="width:100px;height:40px">b</button><script>
var log = [];
document.addEventListener("click", function (e) { log.push("click " + e.clientX + "," + e.clientY + " " + e.target.id); });
document.addEventListener("keydown", function (e) { log.push("key " + e.key); });
</script>`,
	})
	f := onlyFrame(t, z)
	now := time.Now()
	for _, a := range []zp.WebPointerAction{zp.WebMove, zp.WebPress, zp.WebRelease} {
		z.Pointer(zp.WebPointer{Action: a, Button: zp.ButtonLeft, X: 30, Y: 60, Time: now})
	}
	z.Key(zp.WebKey{Key: zp.Key('q'), Text: "q", Pressed: true})
	z.Settle(testText, 800, 600, time.Second)
	if got := eval(t, f.child, `log.join("; ")`); got != "click 10,10 b; key q" {
		t.Errorf("frame heard: %q", got)
	}
	if got := eval(t, z, `heard.join()`); got != "" {
		t.Errorf("page heard: %q", got)
	}
	// A press in the page takes the keyboard back.
	z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: 5, Y: 5, Time: now})
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: 5, Y: 5, Time: now})
	z.Key(zp.WebKey{Key: zp.Key('w'), Text: "w", Pressed: true})
	if got := eval(t, z, `heard.join()`); got != "click,key" {
		t.Errorf("page heard after: %q", got)
	}
}
