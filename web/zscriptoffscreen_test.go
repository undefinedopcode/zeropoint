package web

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

// A canvas's control transferred to a worker: what the worker draws
// (2D, and WebGL) is what the placeholder shows; the placeholder can't
// have a context or be resized, and the OffscreenCanvas sent is
// detached.
func TestTransferControlToOffscreen(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<body><canvas id=a width=40 height=30></canvas><canvas id=b width=20 height=10></canvas><script>
			var log = [];
			var a = document.getElementById("a"), b = document.getElementById("b");
			var oa = a.transferControlToOffscreen(), ob = b.transferControlToOffscreen();
			log.push(String(oa), oa.width, oa.height);
			try { a.getContext("2d"); } catch (e) { log.push(e.name); }
			try { a.width = 5; } catch (e) { log.push(e.name); }
			try { a.transferControlToOffscreen(); } catch (e) { log.push(e.name); }
			var w = new Worker("w.js");
			w.onmessage = function (e) { log.push(e.data); };
			w.onerror = function (e) { log.push("error " + e.message); };
			w.postMessage({a: oa, b: ob}, [oa, ob]);
			log.push("sent " + oa.width);
			try { w.postMessage(oa, [oa]); } catch (e) { log.push(e.name); }
			function pixel(c, x, y) {
				var t = document.createElement("canvas");
				t.width = c.width; t.height = c.height;
				var x2 = t.getContext("2d");
				x2.drawImage(c, 0, 0);
				return Array.from(x2.getImageData(x, y, 1, 1).data).join(",");
			}
		</script>`,
		"https://e.com/w.js": `onmessage = function (e) {
				var a = e.data.a, b = e.data.b;
				var c = a.getContext("2d");
				c.fillStyle = "red";
				c.fillRect(0, 0, 40, 30);
				a.width = 160;
				c.fillStyle = "blue";
				c.fillRect(0, 0, 160, 30);
				var gl = b.getContext("webgl");
				if (gl) {
					gl.clearColor(0, 1, 0, 1);
					gl.clear(gl.COLOR_BUFFER_BIT);
				}
				postMessage("drew " + (gl ? "gl" : "nogl") + " " + (gl && gl.canvas === b) + " " + (c.canvas === a));
			};`,
	}}
	z := scripted(t, s, "https://e.com/")
	hasGL := runtime.GOOS == "linux" // (zwebgl_other.go)
	for end := time.Now().Add(10 * time.Second); ; {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		if strings.Contains(eval(t, z, `log.join()`), "drew") && eval(t, z, `a.width`) == "160" && (!hasGL || eval(t, z, `pixel(b, 5, 5)`) != "0,0,0,0") {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("never drew: %s\n%s", eval(t, z, `log.join(" | ")`), strings.Join(z.Console(), "\n"))
		}
		time.Sleep(10 * time.Millisecond)
	}
	got := eval(t, z, `log.join(" | ")`)
	want := "[object OffscreenCanvas] | 40 | 30 | InvalidStateError | InvalidStateError | InvalidStateError | sent 0 | DataCloneError | drew gl true true"
	if !hasGL {
		want = strings.Replace(want, "gl true", "nogl null", 1)
	}
	if got != want {
		t.Errorf("log:\n%s\nwant\n%s", got, want)
	}
	if p := eval(t, z, `pixel(a, 150, 10)`); p != "0,0,255,255" {
		t.Errorf("the 2D placeholder shows %s", p)
	}
	if p := eval(t, z, `pixel(b, 5, 5)`); hasGL && p != "0,255,0,255" {
		t.Errorf("the WebGL placeholder shows %s", p)
	}
}
