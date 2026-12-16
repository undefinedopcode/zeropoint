// Package webpenc encodes WebP images, lossy: the picture a VP8 key
// frame (go-vpx's encoder) at a quality, and its alpha, when it has any,
// uncompressed (the ALPH chunk).
package webpenc

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"math"

	"github.com/gtsteffaniak/go-vpx/pkg/govpx"
)

// Encode encodes img at quality (0 to 1; others: 0.8).
func Encode(img *image.NRGBA, quality float64) ([]byte, error) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if w <= 0 || h <= 0 || w > 16383 || h > 16383 {
		return nil, errors.New("webp: bad size")
	}
	if !(quality >= 0 && quality <= 1) {
		quality = 0.8
	}
	q := int(math.Round((1 - quality) * 63))
	e, err := govpx.NewVP8Encoder(govpx.EncoderOptions{Width: w, Height: h, FPS: 1,
		RateControlMode: govpx.RateControlQ, CQLevel: q, TargetBitrateKbps: 100000, MinQuantizer: q, MaxQuantizer: q, QuantizerRangeSet: true,
		Deadline: govpx.DeadlineGoodQuality, KeyFrameInterval: 1})
	if err != nil {
		return nil, err
	}
	defer e.Close()
	yuv, hasAlpha := toYUV(img, w, h)
	buf := make([]byte, w*h*3+4096)
	r, err := e.EncodeInto(buf, yuv, 0, 1, govpx.EncodeForceKeyFrame)
	if err != nil {
		return nil, err
	}
	if len(r.Data) == 0 {
		return nil, errors.New("webp: no frame")
	}
	var body bytes.Buffer
	body.WriteString("WEBP")
	if hasAlpha {
		x := make([]byte, 10)
		x[0] = 0x10 // (alpha)
		put24(x[4:], w-1)
		put24(x[7:], h-1)
		chunk(&body, "VP8X", x)
		a := make([]byte, 1, 1+w*h) // (no filtering, not compressed)
		for y := range h {
			row := img.Pix[(y)*img.Stride:]
			for i := range w {
				a = append(a, row[4*i+3])
			}
		}
		chunk(&body, "ALPH", a)
	}
	chunk(&body, "VP8 ", r.Data)
	out := make([]byte, 8, 8+body.Len())
	copy(out, "RIFF")
	binary.LittleEndian.PutUint32(out[4:], uint32(body.Len()))
	return append(out, body.Bytes()...), nil
}

func chunk(b *bytes.Buffer, fourcc string, data []byte) {
	var h [8]byte
	copy(h[:], fourcc)
	binary.LittleEndian.PutUint32(h[4:], uint32(len(data)))
	b.Write(h[:])
	b.Write(data)
	if len(data)%2 == 1 {
		b.WriteByte(0)
	}
}

func put24(b []byte, v int) { b[0], b[1], b[2] = byte(v), byte(v>>8), byte(v>>16) }

// toYUV is img as VP8's 4:2:0 (BT.601, studio range); whether any of it
// isn't opaque.
func toYUV(img *image.NRGBA, w, h int) (govpx.Image, bool) {
	cw, ch := (w+1)/2, (h+1)/2
	Y, U, V := make([]byte, w*h), make([]byte, cw*ch), make([]byte, cw*ch)
	alpha := false
	at := func(x, y int) (r, g, b float64) {
		p := img.Pix[y*img.Stride+4*x:]
		return float64(p[0]), float64(p[1]), float64(p[2])
	}
	for y := range h {
		for x := range w {
			r, g, b := at(x, y)
			if img.Pix[y*img.Stride+4*x+3] != 255 {
				alpha = true
			}
			Y[y*w+x] = clamp(16 + 0.2568*r + 0.5041*g + 0.0979*b)
		}
	}
	for cy := range ch {
		for cx := range cw {
			var r, g, b float64
			n := 0.0
			for dy := range 2 {
				for dx := range 2 {
					x, y := 2*cx+dx, 2*cy+dy
					if x < w && y < h {
						rr, gg, bb := at(x, y)
						r, g, b, n = r+rr, g+gg, b+bb, n+1
					}
				}
			}
			r, g, b = r/n, g/n, b/n
			U[cy*cw+cx] = clamp(128 - 0.1482*r - 0.2910*g + 0.4392*b)
			V[cy*cw+cx] = clamp(128 + 0.4392*r - 0.3678*g - 0.0714*b)
		}
	}
	return govpx.Image{Width: w, Height: h, Y: Y, U: U, V: V, YStride: w, UStride: cw, VStride: cw}, alpha
}

func clamp(v float64) byte {
	return byte(max(0, min(255, math.Round(v))))
}
