package media

import (
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"

	"github.com/go-avkit/h265"
	"github.com/undefinedopcode/zeropoint/web/internal/media/h264"
)

// nalDecoder is a decoder of samples of NAL units (MP4's: each after its
// length), with a configuration record to start: H.264's (h264.Decoder)
// or H.265's (hevcDecoder).
type nalDecoder interface {
	DecodeConfig(b []byte) (lengthSize int, err error)
	Tag(t any)
	DecodeSample(b []byte, lengthSize int) error
	Frame() (*h264.Frame, bool)
	Flush()
	Reset()
}

// hevcDecoder decodes H.265 (github.com/go-avkit/h265) as h264.Decoder
// does H.264: frames in the order they're shown, 8-bit 4:2:0 (deeper
// samples rounded to 8 bits; 4:2:2 and 4:4:4 chroma averaged down; a
// monochrome picture's chroma grey), each with the tag of the sample it
// came from. (Its color isn't read from the stream: HD is taken as
// BT.709, else BT.601.) A picture is finished when the next one starts
// (the decoder has no end of an access unit but the stream's end), so
// each comes out a sample late at best: WebCodecs' optimizeForLatency
// can't be had.
type hevcDecoder struct {
	d      *h265.Decoder
	params []h265.Unit // the hvcC's parameter sets, decoded first
	fed    bool
	tag    any
	tags   map[uint64]any
	next   uint64
	out    []*h264.Frame
}

// hevcOptions bound what a stream can have the decoder allocate: an 8K
// picture, its decoded picture buffer at most 512 MiB.
var hevcOptions = h265.Options{Limits: h265.Limits{MaxPixels: 8192 * 4320, MaxDPBBytes: 512 << 20}}

func newHEVCDecoder() *hevcDecoder {
	return &hevcDecoder{d: h265.NewDecoder(hevcOptions), tags: map[uint64]any{}}
}

// DecodeConfig reads an hvcC (ISO/IEC 14496-15 8.3.3): the size of the
// samples' NAL units' lengths, and the parameter sets.
func (h *hevcDecoder) DecodeConfig(b []byte) (int, error) {
	if len(b) < 23 || b[0] != 1 {
		return 0, ErrUnsupported
	}
	lengthSize := int(b[21]&3) + 1
	if lengthSize == 3 {
		return 0, ErrUnsupported
	}
	var units []byte // (the parameter sets, after 4-byte lengths)
	n, p := int(b[22]), b[23:]
	for range n {
		if len(p) < 3 {
			return 0, ErrUnsupported
		}
		count := int(binary.BigEndian.Uint16(p[1:]))
		p = p[3:]
		for range count {
			if len(p) < 2 {
				return 0, ErrUnsupported
			}
			l := int(binary.BigEndian.Uint16(p))
			if len(p) < 2+l {
				return 0, ErrUnsupported
			}
			units = binary.BigEndian.AppendUint32(units, uint32(l))
			units = append(units, p[2:2+l]...)
			p = p[2+l:]
		}
	}
	us, err := h265.SplitLengthPrefixed(units, 4)
	if err != nil {
		return 0, ErrUnsupported
	}
	h.params, h.fed = us, false
	return lengthSize, nil
}

func (h *hevcDecoder) Tag(t any) { h.tag = t }

// DecodeSample decodes a sample's NAL units (each after its length).
func (h *hevcDecoder) DecodeSample(b []byte, lengthSize int) (err error) {
	us, err := h265.SplitLengthPrefixed(b, lengthSize)
	if err != nil {
		return err
	}
	defer func() {
		// (the decoder's checked against hostile streams, but a stream
		// that still trips it is an error here, not a crash)
		if x := recover(); x != nil {
			h.d = h265.NewDecoder(hevcOptions)
			h.fed = false
			err = fmt.Errorf("h265: %v", x)
		}
	}()
	if !h.fed {
		h.fed = true
		for _, u := range h.params {
			h.d.Decode(u)
		}
	}
	h.next++
	h.tags[h.next] = h.tag
	for _, u := range us {
		u.Tag = h.next
		outs, e := h.d.Decode(u)
		h.take(outs)
		if e != nil && err == nil {
			err = e
		}
	}
	return err
}

func (h *hevcDecoder) Frame() (*h264.Frame, bool) {
	if len(h.out) == 0 {
		return nil, false
	}
	f := h.out[0]
	h.out = h.out[1:]
	return f, true
}

// Flush has the pictures held back for reordering come out.
func (h *hevcDecoder) Flush() {
	outs, _ := h.d.Flush()
	h.take(outs)
}

// Reset forgets the stream (its parameter sets are decoded again).
func (h *hevcDecoder) Reset() {
	h.d = h265.NewDecoder(hevcOptions)
	h.fed, h.out, h.tags = false, nil, map[uint64]any{}
}

func (h *hevcDecoder) take(outs []h265.Output) {
	for _, o := range outs {
		if o.Picture == nil || o.Picture.Components == 0 {
			continue
		}
		f := hevcFrame(o.Picture)
		f.Tag = h.tags[o.Tag]
		delete(h.tags, o.Tag)
		h.out = append(h.out, f)
	}
	// (tags of samples that made no picture: dropped once well behind)
	for k := range h.tags {
		if k+64 < h.next {
			delete(h.tags, k)
		}
	}
}

// hevcFrame is a picture as an 8-bit 4:2:0 frame (an 8-bit 4:2:0
// picture's planes as they are).
func hevcFrame(p *h265.DecodedPicture) *h264.Frame {
	y := p.Planes[0]
	w, hh := y.Width, y.Height
	f := &h264.Frame{Width: w, Height: hh, Matrix: 2}
	cw, ch := (w+1)/2, (hh+1)/2
	if p.Is8() && p.Components == 3 && p.Planes[1].Width == cw && p.Planes[1].Height == ch {
		f.Y, f.YStride = y.Pix8, y.Stride
		f.Cb, f.Cr, f.CStride = p.Planes[1].Pix8, p.Planes[2].Pix8, p.Planes[1].Stride
		if p.Planes[2].Stride != f.CStride {
			f.Cr = to8(p.Planes[2], 8, cw, ch, 1, 1, f.CStride)
		}
		return f
	}
	f.Y, f.YStride = to8(y, p.BitDepth[0], w, hh, 1, 1, w), w
	f.CStride = cw
	if p.Components < 3 {
		f.Cb, f.Cr = make([]byte, cw*ch), make([]byte, cw*ch)
		for i := range f.Cb {
			f.Cb[i], f.Cr[i] = 128, 128
		}
		return f
	}
	c := p.Planes[1]
	fx, fy := max(1, (2*c.Width+w/2)/w), max(1, (2*c.Height+hh/2)/hh) // (source samples to a 4:2:0 one, across and down)
	f.Cb = to8(c, p.BitDepth[1], cw, ch, fx, fy, cw)
	f.Cr = to8(p.Planes[2], p.BitDepth[2], cw, ch, fx, fy, cw)
	return f
}

// to8 is a plane as w×h 8-bit samples, rows stride apart: each the mean
// of the fx×fy source samples it covers, rounded to 8 bits.
func to8(pl h265.Plane, depth, w, h, fx, fy, stride int) []byte {
	out := make([]byte, stride*h)
	shift := uint(max(0, depth-8))
	round := uint32(0)
	if shift > 0 {
		round = 1 << (shift - 1)
	}
	at := func(x, y int) uint32 {
		if pl.Pix8 != nil {
			return uint32(pl.Pix8[y*pl.Stride+x])
		}
		return uint32(pl.Pix16[y*pl.Stride+x])
	}
	for r := range h {
		for c := range w {
			var sum, n uint32
			for dy := range fy {
				for dx := range fx {
					sx, sy := c*fx+dx, r*fy+dy
					if sx < pl.Width && sy < pl.Height {
						sum += at(sx, sy)
						n++
					}
				}
			}
			if n > 0 {
				out[r*stride+c] = byte(min(255, ((sum+n/2)/n+round)>>shift))
			}
		}
	}
	return out
}

// hevcCodec checks an hev1 or hvc1 codec string (ISO/IEC 14496-15 E.3):
// [A-C]profile.compatibility.(L|H)level[.constraints…]: Main, Main 10
// and Main Still Picture are what's decoded.
func hevcCodec(s string) error {
	f := strings.Split(s, ".")
	if len(f) < 4 || len(f) > 9 {
		return ErrCodec
	}
	prof := strings.TrimLeft(f[0], "ABCabc")
	if len(f[0])-len(prof) > 1 {
		return ErrCodec
	}
	p, err := strconv.Atoi(prof)
	if err != nil || p < 0 || p > 31 {
		return ErrCodec
	}
	if _, err := strconv.ParseUint(f[1], 16, 32); err != nil {
		return ErrCodec
	}
	if len(f[2]) < 2 || !strings.ContainsRune("LHlh", rune(f[2][0])) {
		return ErrCodec
	}
	if _, err := strconv.Atoi(f[2][1:]); err != nil {
		return ErrCodec
	}
	for _, c := range f[3:] {
		if _, err := strconv.ParseUint(c, 16, 8); err != nil || len(c) > 2 {
			return ErrCodec
		}
	}
	if p < 1 || p > 3 {
		return ErrUnsupported
	}
	return nil
}

// isHEVC says whether a codecs string (lower case) is H.265 that's played.
func isHEVC(c string) bool {
	if c == "hvc1" || c == "hev1" {
		return true
	}
	if !strings.HasPrefix(c, "hvc1.") && !strings.HasPrefix(c, "hev1.") {
		return false
	}
	return hevcCodec(c[5:]) == nil
}
