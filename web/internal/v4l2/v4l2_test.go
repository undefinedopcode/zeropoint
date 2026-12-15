//go:build linux

package v4l2

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"testing"
	"time"
)

// YUYV's limited-range BT.601: black, white, and red.
func TestYUYV(t *testing.T) {
	src := []byte{16, 128, 235, 128, 81, 90, 81, 240}
	got := YUYVToRGBA(src, 4, 1)
	want := []byte{0, 0, 0, 255, 255, 255, 255, 255, 255, 0, 0, 255, 255, 0, 0, 255}
	for i := range want {
		if d := int(got[i]) - int(want[i]); d < -2 || d > 2 {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

// A Motion-JPEG frame without Huffman tables decodes as the JPEG it
// came from (whose tables were the standard ones).
func TestMJPEGWithoutTables(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 32, 16))
	for y := range 16 {
		for x := range 32 {
			img.Set(x, y, color.RGBA{uint8(x * 8), uint8(y * 16), 200, 255})
		}
	}
	var b bytes.Buffer
	jpeg.Encode(&b, img, &jpeg.Options{Quality: 90})
	full := b.Bytes()
	i := bytes.Index(full, stdDHT)
	if i < 0 {
		t.Fatal("the encoder's tables aren't stdDHT")
	}
	bare := append(append([]byte{}, full[:i]...), full[i+len(stdDHT):]...)
	if hasDHT(bare) || !hasDHT(full) {
		t.Fatal("hasDHT")
	}
	a, err := jpeg.Decode(bytes.NewReader(full))
	if err != nil {
		t.Fatal(err)
	}
	m, err := DecodeMJPEG(bare)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(toRGBA(a), toRGBA(m)) {
		t.Fatal("decoded differently")
	}
	// (and toRGBA's YCbCr path agrees with image/color's)
	ra, rb := toRGBA(a), make([]byte, 0, 32*16*4)
	for y := range 16 {
		for x := range 32 {
			r, g, bl, _ := a.At(x, y).RGBA()
			rb = append(rb, byte(r>>8), byte(g>>8), byte(bl>>8), 255)
		}
	}
	if !bytes.Equal(ra, rb) {
		t.Fatal("toRGBA differs from image/color")
	}
}

// The machine's cameras, opened: only with ZP_REAL_CAPTURE=1 (it turns
// a camera on).
func TestRealCamera(t *testing.T) {
	if os.Getenv("ZP_REAL_CAPTURE") != "1" {
		t.Skip("ZP_REAL_CAPTURE=1 opens the machine's cameras")
	}
	cams := List()
	if len(cams) == 0 {
		t.Skip("no cameras")
	}
	for _, c := range cams {
		t.Logf("%s %s %q: %v", c.ID, c.Path, c.Label, c.Modes)
		m := c.Modes[len(c.Modes)-1]
		for _, x := range c.Modes {
			if x.Width == 640 && x.Height == 480 {
				m = x
			}
		}
		for _, x := range c.Modes {
			if x.Width == 1280 && x.Height == 720 {
				m = x
			}
		}
		cap, err := Open(c.Path, m)
		if err != nil {
			t.Errorf("%s: %v", c.Path, err)
			continue
		}
		// (from the first picture: a camera can take a while to start)
		opened := time.Now()
		w, h, px, err := cap.Frame()
		if err != nil {
			t.Errorf("first frame: %v", err)
			cap.Close()
			continue
		}
		t.Logf("  first picture after %v", time.Since(opened).Round(time.Millisecond))
		start := time.Now()
		n := 0
		for time.Since(start) < 2*time.Second {
			w, h, px, err = cap.Frame()
			if err != nil {
				t.Errorf("frame: %v", err)
				break
			}
			n++
		}
		cap.Close()
		sum := 0
		for i := 0; i < len(px); i += 4 {
			sum += int(px[i]) + int(px[i+1]) + int(px[i+2])
		}
		t.Logf("  %v: %d frames in 2s, %dx%d, mean %.1f", m, n, w, h, float64(sum)/float64(max(1, len(px)/4*3)))
		if w != m.Width || h != m.Height || n < 5 {
			t.Errorf("%s: %dx%d, %d frames", c.Path, w, h, n)
		}
	}
}
