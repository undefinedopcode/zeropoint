package webpenc

import (
	"bytes"
	"image"
	"image/color"
	"testing"

	"golang.org/x/image/webp"
)

// What's encoded decodes (by x/image's decoder) to about the picture,
// with its alpha.
func TestEncode(t *testing.T) {
	for _, alpha := range []uint8{255, 128} {
		img := image.NewNRGBA(image.Rect(0, 0, 37, 21))
		for y := range 21 {
			for x := range 37 {
				c := color.NRGBA{200, 40, 30, alpha}
				if x > 18 {
					c = color.NRGBA{20, 90, 220, alpha}
				}
				img.SetNRGBA(x, y, c)
			}
		}
		data, err := Encode(img, 0.9)
		if err != nil {
			t.Fatal(err)
		}
		got, err := webp.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("alpha %d: decode: %v", alpha, err)
		}
		if b := got.Bounds(); b.Dx() != 37 || b.Dy() != 21 {
			t.Fatalf("size %v", b)
		}
		for _, p := range [][2]int{{4, 4}, {30, 15}} {
			want := img.NRGBAAt(p[0], p[1])
			c := studio(got, p[0], p[1])
			d := func(a, b uint8) int { return max(int(a)-int(b), int(b)-int(a)) }
			if d(c.R, want.R) > 12 || d(c.G, want.G) > 12 || d(c.B, want.B) > 12 || d(c.A, want.A) > 1 {
				t.Errorf("alpha %d at %v: %v, want %v", alpha, p, c, want)
			}
		}
	}
}

// studio is the decoded picture's colour at (x, y), its YCbCr taken as
// VP8 has it (BT.601, studio range: as browsers show WebP).
func studio(img image.Image, x, y int) color.NRGBA {
	var yc *image.YCbCr
	a := uint8(255)
	switch m := img.(type) {
	case *image.YCbCr:
		yc = m
	case *image.NYCbCrA:
		yc, a = &m.YCbCr, m.A[m.AOffset(x, y)]
	default:
		return color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
	}
	Y := float64(yc.Y[yc.YOffset(x, y)]) - 16
	cb := float64(yc.Cb[yc.COffset(x, y)]) - 128
	cr := float64(yc.Cr[yc.COffset(x, y)]) - 128
	c := func(v float64) uint8 { return uint8(max(0, min(255, v+0.5))) }
	return color.NRGBA{c(1.164*Y + 1.596*cr), c(1.164*Y - 0.392*cb - 0.813*cr), c(1.164*Y + 2.017*cb), a}
}
