//go:build linux && !sobek

package web

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Painting reads a WebGL canvas without waiting: the bitmap gets the read
// a task later, and a synchronous read (toDataURL's) taken meanwhile
// isn't overwritten by the older one finishing after it.
func TestWebGLAsyncFrames(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><canvas id=c width=8 height=8></canvas><script>
var gl = document.getElementById("c").getContext("webgl");
function fill(r, g, b) { gl.clearColor(r, g, b, 1); gl.clear(gl.COLOR_BUFFER_BIT); }</script>`), "https://e.com/")
	e := z.js
	ce := e.canvas(e.nodeOf(e.vm.Global().Get("c")), true)
	px := func() string {
		p := ce.bmp.Pix
		return fmt.Sprint(p[0], p[1], p[2], p[3])
	}
	settle := func() {
		for i := 0; i < 300 && (e.glReads.Load() != 0 || e.pending()); i++ {
			e.pump(false)
			time.Sleep(2 * time.Millisecond)
		}
		e.pump(false)
	}
	eval(t, z, `fill(0, 1, 0)`)
	ce.pixels()
	settle()
	if got := px(); got != "0 255 0 255" {
		t.Errorf("painted frame: %s, want green", got)
	}
	eval(t, z, `fill(1, 0, 0)`)
	ce.pixels() // (red being read)
	eval(t, z, `fill(0, 0, 1)`)
	if !strings.HasPrefix(eval(t, z, `document.getElementById("c").toDataURL()`), "data:image/png") {
		t.Fatal("no toDataURL")
	}
	settle()
	if got := px(); got != "0 0 255 255" {
		t.Errorf("after toDataURL and the older read: %s, want blue", got)
	}
	ce.pixels()
	settle()
	if got := px(); got != "0 0 255 255" {
		t.Errorf("painted again: %s, want blue", got)
	}
}
