//go:build !sobek

package web

import (
	"fmt"
	"runtime"
	"testing"
	"time"
	"weak"
)

// A same-origin frame that reloads again and again doesn't keep its old
// windows: each closed window's realm is retired, collected, and its id
// reused (so the realm table stays the size of what's live between
// collections).
func TestFrameReloadRetiresRealms(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/":      `<!doctype html><body><iframe id=f></iframe>`,
		"https://a.com/inner": `<!doctype html><body><script>var big = []; for (var i = 0; i < 2000; i++) big.push({i: i})</script><p>inner</p>`,
	})
	z.Settle(testText, 800, 600, time.Second)
	var closed []weak.Pointer[scriptEnv]
	for i := 0; i < 40; i++ {
		eval(t, z, fmt.Sprintf(`document.getElementById("f").src = "/inner?%d"; 1`, i))
		z.Settle(testText, 800, 600, 300*time.Millisecond)
		runtime.GC() // (an id is free once its realm's collected)
		for _, f := range z.frames {
			if x := f.child.liveScripts(); x != nil {
				closed = append(closed, weak.Make(x))
			}
		}
	}
	closed = closed[:len(closed)-1] // (the frame's window now)
	for i := 0; i < 3; i++ {
		runtime.GC()
	}
	alive := 0
	for _, w := range closed {
		if w.Value() != nil {
			alive++
		}
	}
	if alive > 2 {
		t.Errorf("%d of %d closed windows still alive", alive, len(closed))
	}
	if n := z.liveScripts().vm.Engine().RealmCount(); n > 8 {
		t.Errorf("realm table holds %d after 40 reloads", n)
	}
}
