//go:build linux

package angle

import (
	"os"
	"strings"
	"testing"
	"unsafe"
)

// To run these, fetch a build (scripts/angle/fetch.sh) or set
// ZEROPOINT_ANGLE_DIR to one's directory; without ANGLE they're skipped.
func need(t *testing.T) {
	t.Helper()
	if !Available() {
		t.Skip("no ANGLE:", start())
	}
	t.Logf("ANGLE over %s", Backend())
}

func pixel(f []byte, w, x, y int) [4]byte {
	i := 4 * (y*w + x)
	return [4]byte{f[i], f[i+1], f[i+2], f[i+3]}
}

// A triangle drawn over a clear, read back top first; then the buffer
// resized; for WebGL 1 and 2.
func TestDrawAndFrame(t *testing.T) {
	need(t)
	for _, v := range []int{1, 2} {
		c, err := New(Options{Version: v, Alpha: true, Depth: true, Antialias: true}, 40, 20)
		if err != nil {
			t.Fatal(err)
		}
		vsrc, fsrc := "attribute vec2 p; void main() { gl_Position = vec4(p, 0.0, 1.0); }",
			"precision mediump float; void main() { gl_FragColor = vec4(1.0, 0.0, 0.0, 1.0); }"
		var prog uint32
		var status int32
		c.Sync(func() {
			sh := func(kind uint32, src string) uint32 {
				s := CreateShader(kind)
				ShaderSourceString(s, src)
				CompileShader(s)
				return s
			}
			prog = CreateProgram()
			AttachShader(prog, sh(VERTEX_SHADER, vsrc))
			AttachShader(prog, sh(FRAGMENT_SHADER, fsrc))
			BindAttribLocation(prog, 0, CString("p"))
			LinkProgram(prog)
			GetProgramiv(prog, LINK_STATUS, unsafe.Pointer(&status))
		})
		if status != 1 {
			t.Fatalf("WebGL %d: not linked", v)
		}
		// The top half: y from 0 to 1 in clip space.
		tri := []float32{-1, 0, 3, 0, -1, 2}
		c.Do(func() {
			var buf uint32
			GenBuffers(1, unsafe.Pointer(&buf))
			BindBuffer(ARRAY_BUFFER, buf)
			BufferData(ARRAY_BUFFER, 4*len(tri), unsafe.Pointer(&tri[0]), STATIC_DRAW)
			VertexAttribPointer(0, 2, FLOAT, false, 0, nil)
			EnableVertexAttribArray(0)
			UseProgram(prog)
			ClearColor(0, 0, 1, 0.5)
			Clear(COLOR_BUFFER_BIT)
			DrawArrays(TRIANGLES, 0, 3)
			PixelStorei(PACK_ALIGNMENT, 1) // the page's, kept
		})
		f := make([]byte, 4*40*20)
		c.Frame(f, true)
		if p := pixel(f, 40, 20, 3); p != [4]byte{255, 0, 0, 255} {
			t.Errorf("WebGL %d: top %v, not red", v, p)
		}
		// (Cleared as given: with premultipliedAlpha the page's colours
		// are taken as premultiplied, as browsers take them.)
		if p := pixel(f, 40, 20, 16); p != [4]byte{0, 0, 255, 128} {
			t.Errorf("WebGL %d: bottom %v, not the clear colour", v, p)
		}
		f2 := make([]byte, len(f))
		c.Frame(f2, false)
		if p := pixel(f2, 40, 20, 16); p != [4]byte{0, 0, 128, 128} {
			t.Errorf("WebGL %d: bottom, not premultiplied, %v", v, p)
		}
		var align int32
		var e uint32
		c.Sync(func() {
			GetIntegerv(PACK_ALIGNMENT, unsafe.Pointer(&align))
			e = GetError()
		})
		if align != 1 || e != NO_ERROR {
			t.Errorf("WebGL %d: after a frame, pack alignment %d, error 0x%x", v, align, e)
		}
		c.Resize(10, 30)
		if w, h := c.Size(); w != 10 || h != 30 {
			t.Errorf("size %d×%d", w, h)
		}
		f = make([]byte, 4*10*30)
		c.Frame(f, true)
		if p := pixel(f, 10, 5, 5); p != [4]byte{} {
			t.Errorf("WebGL %d: resized, %v, not clear", v, p)
		}
		if c.Lost() {
			t.Errorf("WebGL %d: lost", v)
		}
		c.Close()
	}
}

// Two contexts keep their own state; calls queue until something waits.
func TestTwoContexts(t *testing.T) {
	need(t)
	a, err := New(Options{Version: 2, Alpha: true}, 4, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := New(Options{Version: 2}, 4, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	a.Do(func() { ClearColor(1, 0, 0, 1); Clear(COLOR_BUFFER_BIT) })
	b.Do(func() { ClearColor(0, 1, 0, 0); Clear(COLOR_BUFFER_BIT) })
	fa, fb := make([]byte, 64), make([]byte, 64)
	a.Frame(fa, true)
	b.Frame(fb, true)
	if p := pixel(fa, 4, 1, 1); p != [4]byte{255, 0, 0, 255} {
		t.Errorf("a: %v", p)
	}
	if p := pixel(fb, 4, 1, 1); p != [4]byte{0, 255, 0, 255} {
		t.Errorf("b (no alpha: opaque): %v", p)
	}
}

// Revision is the one scripts/angle/pin builds and fetches.
func TestRevisionPinned(t *testing.T) {
	b, err := os.ReadFile("../../../scripts/angle/pin")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "\nrevision="+Revision+"\n") {
		t.Errorf("scripts/angle/pin doesn't pin revision %s", Revision)
	}
}
