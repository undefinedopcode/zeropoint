package pics

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand"
	"testing"
)

// shownRows is how many rows from the top aren't clear.
func shownRows(m *image.NRGBA) (n int) {
	for n < m.Rect.Dy() && m.Pix[n*m.Stride+3] != 0 {
		n++
	}
	return n
}

// A picture cut short, or with its checksums wrong, is as much of it as
// there is, exact as far as it goes, and never a crash.
func TestMend(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 80, 64))
	for y := range 64 {
		for x := range 80 {
			src.SetNRGBA(x, y, color.NRGBA{uint8(x * 3), uint8(y * 4), uint8(x * y), 255})
		}
	}
	var p, j bytes.Buffer
	png.Encode(&p, src)
	jpeg.Encode(&j, src, &jpeg.Options{Quality: 95})
	for _, c := range []struct {
		name string
		data []byte
	}{{"png", p.Bytes()}, {"jpeg", j.Bytes()}} {
		whole, _, err := image.Decode(bytes.NewReader(c.data))
		if err != nil {
			t.Fatal(err)
		}
		last := -1
		for _, at := range []int{50, 70, 90, 100} {
			m, f, ok := Mend(c.data[:len(c.data)*at/100])
			if !ok || f != c.name || m.Rect != src.Rect {
				t.Fatalf("%s cut at %d%%: %v %s", c.name, at, ok, f)
			}
			n := shownRows(m)
			if n <= last && last < 64 || at == 100 && n != 64 {
				t.Errorf("%s cut at %d%% shows %d rows, less of it %d", c.name, at, n, last)
			}
			last = n
			for y := range n {
				if got, want := m.NRGBAAt(40, y), color.NRGBAModel.Convert(whole.At(40, y)); got != want {
					t.Fatalf("%s cut at %d%%: row %d is %v, not %v", c.name, at, y, got, want)
				}
			}
		}
		if _, _, ok := Mend(c.data[:20]); ok {
			t.Errorf("%s: 20 bytes of it are a picture", c.name)
		}
		rnd := rand.New(rand.NewSource(1))
		for range 400 {
			b := bytes.Clone(c.data[:rnd.Intn(len(c.data))])
			for range rnd.Intn(6) {
				if len(b) > 0 {
					b[rnd.Intn(len(b))] = byte(rnd.Intn(256))
				}
			}
			Mend(b)
		}
	}
	// (the image data's checksum wrong, and the chunk's)
	b := bytes.Clone(p.Bytes())
	i := bytes.Index(b, []byte("IEND")) - 4
	b[i-1] ^= 1
	b[i-5] ^= 1
	if _, err := png.Decode(bytes.NewReader(b)); err == nil {
		t.Error("the test's PNG isn't damaged")
	}
	if m, _, ok := Mend(b); !ok || shownRows(m) != 64 {
		t.Error("a PNG with wrong checksums isn't shown")
	}
}
