package pics

import (
	"bytes"
	"encoding/binary"
	"image"
	"time"

	"golang.org/x/image/webp"

	"github.com/undefinedopcode/zeropoint/web/internal/avif"
)

// webpFile is a WebP, animated or not, or as much of one as there is.
type webpFile struct {
	w, h     int
	animated bool
	alpha    bool
	profile  bool
	plays    int
	frames   []webpFrame
}

type webpFrame struct {
	part
	delay time.Duration
	alph  []byte // its ALPH chunk's data
	typ   string // "VP8 " or "VP8L"
	data  []byte
	whole bool
}

func parseWebP(data []byte, done bool) (*webpFile, error) {
	if len(data) < 12 {
		return nil, ErrMore
	}
	if string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return nil, errBad
	}
	f := &webpFile{}
	still := webpFrame{}
	riffChunks(data[12:], func(typ string, b []byte, short bool) {
		switch typ {
		case "VP8X":
			if len(b) >= 10 {
				f.animated, f.alpha = b[0]&2 != 0, b[0]&0x10 != 0
				f.w, f.h = u24(b[4:])+1, u24(b[7:])+1
			}
		case "ICCP":
			f.profile = true
		case "ANIM":
			if len(b) >= 6 {
				f.plays = int(binary.LittleEndian.Uint16(b[4:]))
			}
		case "ANMF":
			if len(b) < 24 || !f.animated {
				return
			}
			fr := webpFrame{part: part{x: 2 * u24(b), y: 2 * u24(b[3:]), w: u24(b[6:]) + 1, h: u24(b[9:]) + 1, over: b[15]&2 == 0}}
			fr.delay = time.Duration(u24(b[12:])) * time.Millisecond
			if b[15]&1 != 0 {
				fr.dispose = background
			}
			riffChunks(b[16:], fr.chunk)
			fr.alpha = fr.alpha || f.alpha
			fr.whole = fr.whole && !short
			if fr.data != nil {
				f.frames = append(f.frames, fr)
			}
		default:
			if !f.animated {
				still.chunk(typ, b, short)
			}
		}
	})
	if !f.animated && still.data != nil {
		if w, h, ok := still.dims(); ok {
			f.w, f.h = w, h
			still.w, still.h = w, h
			f.frames = []webpFrame{still}
		}
	}
	if len(f.frames) == 0 {
		return nil, ErrMore
	}
	return f, nil
}

func u24(b []byte) int { return int(b[0]) | int(b[1])<<8 | int(b[2])<<16 }

// riffChunks calls fn with each chunk of b, the last as much of it as
// there is (short).
func riffChunks(b []byte, fn func(typ string, data []byte, short bool)) {
	for len(b) >= 8 {
		n := uint64(binary.LittleEndian.Uint32(b[4:]))
		typ, d := string(b[:4]), b[8:]
		if uint64(len(d)) < n {
			fn(typ, d, true)
			return
		}
		fn(typ, d[:n], false)
		b = d[min(uint64(len(d)), n+n&1):]
	}
}

func (fr *webpFrame) chunk(typ string, b []byte, short bool) {
	switch typ {
	case "ALPH":
		fr.alph, fr.alpha = b, true
	case "VP8 ", "VP8L":
		if fr.data != nil {
			return
		}
		fr.typ, fr.data, fr.whole = typ, b, !short
		if typ == "VP8L" && len(b) >= 5 {
			fr.alpha = b[4]&0x10 != 0 // (alpha_is_used)
		}
	}
}

// dims is the size a frame's picture says it is.
func (fr *webpFrame) dims() (w, h int, ok bool) {
	switch b := fr.data; {
	case fr.typ == "VP8 " && len(b) >= 10:
		return int(binary.LittleEndian.Uint16(b[6:]) & 0x3fff), int(binary.LittleEndian.Uint16(b[8:]) & 0x3fff), true
	case fr.typ == "VP8L" && len(b) >= 5:
		v := binary.LittleEndian.Uint32(b[1:])
		return int(v&0x3fff) + 1, int(v>>14&0x3fff) + 1, true
	}
	return 0, 0, false
}

func (f *webpFile) track() Track {
	t := Track{Animated: f.animated}
	if f.animated {
		t.Repeat = f.plays - 1 // (0: for ever)
	}
	for _, fr := range f.frames {
		t.Frames = append(t.Frames, fr.delay)
	}
	return t
}

func (f *webpFile) size() (w, h int) { return f.w, f.h }
func (f *webpFile) part(i int) part  { return f.frames[i].part }

func (f *webpFile) pixels(i int, partial bool) (*image.NRGBA, int, error) {
	img, err := f.frames[i].decode()
	if err != nil {
		return nil, 0, err
	}
	fr := f.frames[i]
	if b := img.Bounds(); b.Dx() != fr.w || b.Dy() != fr.h {
		return nil, 0, errBad
	}
	return WebPRGB(img), fr.h, nil
}

// yuv is a still's own planes: one compressed with loss, with no alpha
// or profile.
func (f *webpFile) yuv() *avif.YUV {
	if f.animated || f.profile || f.frames[0].typ != "VP8 " || f.frames[0].alph != nil {
		return nil
	}
	img, err := f.frames[0].decode()
	if err != nil {
		return nil
	}
	yc, ok := img.(*image.YCbCr)
	if !ok {
		return nil
	}
	y := fromYCbCr(yc)
	if y != nil {
		y.Primaries, y.Transfer, y.Matrix = 6, 6, 6
	}
	return y
}

// decode decodes a frame as a WebP of its own.
func (fr *webpFrame) decode() (image.Image, error) {
	if !fr.whole {
		return nil, ErrMore
	}
	w, h, ok := fr.dims()
	if !ok || w*h > maxPixels {
		return nil, errBad
	}
	b := []byte("RIFF\x00\x00\x00\x00WEBP")
	add := func(typ string, d []byte) {
		b = binary.LittleEndian.AppendUint32(append(b, typ...), uint32(len(d)))
		b = append(b, d...)
		if len(d)&1 != 0 {
			b = append(b, 0)
		}
	}
	if fr.alph != nil && fr.typ == "VP8 " {
		x := []byte{0x10, 0, 0, 0, byte(w - 1), byte((w - 1) >> 8), 0, byte(h - 1), byte((h - 1) >> 8), 0}
		add("VP8X", x)
		add("ALPH", fr.alph)
	}
	add(fr.typ, fr.data)
	binary.LittleEndian.PutUint32(b[4:], uint32(len(b)-8))
	return webp.Decode(bytes.NewReader(b))
}

// WebPRGB is a decoded WebP's picture as NRGBA. A VP8 one is BT.601
// studio-range YCbCr, which image's YCbCr colour model (JPEG's: full
// range) would show washed out.
func WebPRGB(img image.Image) *image.NRGBA {
	switch m := img.(type) {
	case *image.YCbCr:
		return studioRGBA(m, nil)
	case *image.NYCbCrA:
		return studioRGBA(&m.YCbCr, m)
	}
	return NRGBA(img)
}

// studioRGBA is yc (with a's alpha, if any) as NRGBA, its YCbCr taken
// as BT.601 studio range.
func studioRGBA(yc *image.YCbCr, a *image.NYCbCrA) *image.NRGBA {
	b := yc.Rect
	out := image.NewNRGBA(b)
	clamp := func(v int32) uint8 { return uint8(max(0, min(255, (v+512)>>10))) }
	for y := b.Min.Y; y < b.Max.Y; y++ {
		row := out.Pix[(y-b.Min.Y)*out.Stride:]
		for x := b.Min.X; x < b.Max.X; x++ {
			Y := (int32(yc.Y[yc.YOffset(x, y)]) - 16) * 1192 // (1.164, in 1024ths)
			ci := yc.COffset(x, y)
			cb, cr := int32(yc.Cb[ci])-128, int32(yc.Cr[ci])-128
			p := row[4*(x-b.Min.X):]
			p[0] = clamp(Y + 1634*cr)
			p[1] = clamp(Y - 401*cb - 832*cr)
			p[2] = clamp(Y + 2066*cb)
			p[3] = 255
			if a != nil {
				p[3] = a.A[a.AOffset(x, y)]
			}
		}
	}
	return out
}
