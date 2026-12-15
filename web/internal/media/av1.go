package media

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/go-avkit/av1"
	"github.com/go-avkit/av1/header"
	"github.com/go-avkit/av1/obu"
	"github.com/gtsteffaniak/go-vpx/pkg/govpx"
)

// av1Decoder decodes AV1 (github.com/go-avkit/av1) as the VP8 and VP9
// decoders do: a temporal unit (a WebM block, an MP4 sample: OBUs in
// the low-overhead format) at a time, its pictures as 8-bit I420. Deeper
// samples are rounded to 8 bits; 4:2:2 and 4:4:4 chroma is averaged
// down to 4:2:0; a monochrome picture's chroma is grey.
type av1Decoder struct {
	d    av1.Decoder
	out  []govpx.Image
	next int
	// head: the configuration's OBUs (an av1C's, after its four bytes),
	// decoded first, and again after a reset
	head []byte
	fed  bool
	// the sequence header's color: matrix_coefficients, and full range
	matrix int
	full   bool
}

// newAV1Decoder makes a decoder, given the stream's av1C (or none).
func newAV1Decoder(av1C []byte) *av1Decoder {
	a := &av1Decoder{}
	if len(av1C) > 4 && av1C[0] == 0x81 {
		a.head = av1C[4:]
	}
	return a
}

func (a *av1Decoder) Decode(tu []byte) (err error) {
	a.out, a.next = a.out[:0], 0
	if !a.fed && len(a.head) > 0 {
		a.fed = true
		a.Decode(a.head) // (a sequence header on its own: no pictures)
		a.out, a.next = a.out[:0], 0
	}
	a.color(tu)
	defer func() {
		// (the decoder's checked against hostile streams, but a stream
		// that still trips it is an error here, not a crash)
		if x := recover(); x != nil {
			a.d = av1.Decoder{}
			err = fmt.Errorf("av1: %v", x)
		}
	}()
	pics, err := a.d.Decode(tu)
	if err != nil {
		return err
	}
	for _, p := range pics {
		a.out = append(a.out, to420(p))
	}
	return nil
}

// color reads the sequence header's color config, if tu has one.
func (a *av1Decoder) color(tu []byte) {
	units, err := obu.ParseSection5(tu, obu.Limits{})
	if err != nil {
		return
	}
	for _, u := range units {
		if u.Type != obu.TypeSequenceHeader {
			continue
		}
		var hd header.Decoder
		if res, err := hd.Decode(u); err == nil && res.Seq != nil {
			a.matrix, a.full = int(res.Seq.Color.MatrixCoefficients), res.Seq.Color.ColorRange
		}
	}
}

func (a *av1Decoder) NextFrame() (govpx.Image, bool) {
	if a.next >= len(a.out) {
		return govpx.Image{}, false
	}
	a.next++
	return a.out[a.next-1], true
}

func (a *av1Decoder) Reset() { a.d, a.out, a.next, a.fed = av1.Decoder{}, nil, 0, false }

// to420 is p as 8-bit I420.
func to420(p av1.Picture) govpx.Image {
	w, h := p.Width, p.Height
	cw, ch := (w+1)/2, (h+1)/2
	img := govpx.Image{Width: w, Height: h, Y: make([]byte, w*h), U: make([]byte, cw*ch), V: make([]byte, cw*ch),
		YStride: w, UStride: cw, VStride: cw}
	shift := uint(p.BitDepth - 8)
	round := uint16(0)
	if shift > 0 {
		round = 1 << (shift - 1)
	}
	px := func(v uint16) byte {
		v = (v + round) >> shift
		if v > 255 {
			v = 255
		}
		return byte(v)
	}
	y := p.Planes[0]
	for r := range h {
		row := y.Pix[r*y.Stride:]
		for c := range w {
			img.Y[r*w+c] = px(row[c])
		}
	}
	for k, dst := range [][]byte{img.U, img.V} {
		if p.NumPlanes < 3 {
			for i := range dst {
				dst[i] = 128
			}
			continue
		}
		pl := p.Planes[k+1]
		// (each 4:2:0 sample: the mean of the source samples it covers)
		fx, fy := 2>>p.SubX, 2>>p.SubY
		pw, ph := (w+p.SubX)>>p.SubX, (h+p.SubY)>>p.SubY
		for r := range ch {
			for c := range cw {
				var sum, n uint32
				for dy := range fy {
					for dx := range fx {
						sx, sy := c*fx+dx, r*fy+dy
						if sx < pw && sy < ph {
							sum += uint32(pl.Pix[sy*pl.Stride+sx])
							n++
						}
					}
				}
				if n > 0 {
					dst[r*cw+c] = px(uint16((sum + n/2) / n))
				}
			}
		}
	}
	return img
}

// av1Codec checks an av01.P.LLT.DD[.M.CCC.cp.tc.mc.F] codec string
// (AV1's ISOBMFF binding, Codecs Parameter String): profile 0, 1 or 2,
// a level, tier M or H, and 8, 10 or 12 bits.
func av1Codec(s string) error {
	f := strings.Split(s, ".")
	if len(f) != 3 && len(f) != 4 && len(f) != 8 && len(f) != 9 {
		return ErrCodec
	}
	num := func(x string, n int) (int, bool) {
		if len(x) != n {
			return 0, false
		}
		v, err := strconv.Atoi(x)
		return v, err == nil
	}
	profile, ok := num(f[0], 1)
	if !ok {
		return ErrCodec
	}
	if len(f[1]) != 3 || f[1][2] != 'M' && f[1][2] != 'H' {
		return ErrCodec
	}
	level, ok := num(f[1][:2], 2)
	if !ok {
		return ErrCodec
	}
	depth, ok := num(f[2], 2)
	if !ok || depth != 8 && depth != 10 && depth != 12 {
		return ErrCodec
	}
	if len(f) > 3 {
		// monochrome, chroma subsampling and position: 0 or 1, three
		// digits
		if m, ok := num(f[3], 1); !ok || m > 1 {
			return ErrCodec
		}
	}
	if len(f) > 4 {
		if _, ok := num(f[4], 3); !ok {
			return ErrCodec
		}
		for _, x := range f[5:8] {
			if _, ok := num(x, 2); !ok {
				return ErrCodec
			}
		}
		if len(f) == 9 {
			if r, ok := num(f[8], 1); !ok || r > 1 {
				return ErrCodec
			}
		}
	}
	if profile > 2 || level > 23 && level != 31 {
		return ErrUnsupported
	}
	return nil
}

// isAV1 says whether a codecs string (lower case) is AV1 that's played.
func isAV1(c string) bool {
	return strings.HasPrefix(c, "av01.") && av1Codec(strings.ToUpper(c[5:])) == nil
}
