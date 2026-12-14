package media

import (
	"encoding/binary"
	"io"

	"github.com/hajimehoshi/go-mp3"
)

// mp3Stream is MPEG audio (layer III). The decoder is given the
// resource as a plain reader (with a seeker it would read it all for its
// length first): the length comes from the Xing or VBRI header, else
// from the bitrate once the size is known, and seeking reopens it where
// the time should be (by the Xing table of contents, else in proportion).
type mp3Stream struct {
	b       *Buffer
	start   int64 // the first frame
	rate    int
	bitrate int     // of the first frame (bits a second)
	frames  int64   // samples (each channel), from the Xing or VBRI header
	bytes   int64   // (the Xing header's)
	audio   int64   // the first frame of sound (after a Xing frame)
	spf     int     // samples a frame
	delay   int     // samples to drop at the start (the encoder's and decoder's delay)
	total   int64   // samples to give in all (less the delay and padding), if known
	out     int64   // samples given (each channel)
	offsets []int64 // where each frame starts, as far as a seek has looked
	toc     []byte
	dec     *mp3.Decoder
	buf     []byte
	blocks
}

// mp3Header parses a frame header: its sample rate, bitrate, length,
// samples, and the offset its side information ends at.
func mp3Header(h []byte) (rate, bitrate, length, samples, side int, ok bool) {
	if len(h) < 4 || h[0] != 0xff || h[1]&0xe0 != 0xe0 {
		return
	}
	ver := (h[1] >> 3) & 3 // 3 MPEG-1, 2 MPEG-2, 0 MPEG-2.5
	layer := (h[1] >> 1) & 3
	bi, ri := int(h[2]>>4), int((h[2]>>2)&3)
	if ver == 1 || layer != 1 || bi == 0 || bi == 15 || ri == 3 {
		return
	}
	rates := [3]int{44100, 48000, 32000}
	rate = rates[ri]
	if ver == 2 {
		rate /= 2
	} else if ver == 0 {
		rate /= 4
	}
	v1 := []int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320}
	v2 := []int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160}
	mono := h[3]>>6 == 3
	pad := int(h[2]>>1) & 1
	if ver == 3 {
		bitrate = v1[bi] * 1000
		samples = 1152
		length = 144*bitrate/rate + pad
		side = 4 + 32
		if mono {
			side = 4 + 17
		}
	} else {
		bitrate = v2[bi] * 1000
		samples = 576
		length = 72*bitrate/rate + pad
		side = 4 + 17
		if mono {
			side = 4 + 9
		}
	}
	return rate, bitrate, length, samples, side, true
}

func openMP3(b *Buffer, start int64) (Stream, error) {
	r := b.NewReader()
	first := make([]byte, 192)
	n, _ := r.ReadAt(first, start)
	first = first[:n]
	rate, bitrate, flen, samples, side, ok := mp3Header(first)
	if !ok {
		return nil, ErrUnsupported
	}
	// (529: the decoder's own delay)
	s := &mp3Stream{b: b, start: start, audio: start, rate: rate, bitrate: bitrate, spf: samples, delay: 529}
	padding := 0
	if x := first[min(side, len(first)):]; len(x) >= 8 && (string(x[:4]) == "Xing" || string(x[:4]) == "Info") {
		s.audio = start + int64(flen) // (the Xing frame is silence)
		flags := binary.BigEndian.Uint32(x[4:])
		x = x[8:]
		if flags&1 != 0 && len(x) >= 4 {
			s.frames = int64(binary.BigEndian.Uint32(x))
			x = x[4:]
		}
		if flags&2 != 0 && len(x) >= 4 {
			s.bytes = int64(binary.BigEndian.Uint32(x))
			x = x[4:]
		}
		if flags&4 != 0 && len(x) >= 100 {
			s.toc = append([]byte(nil), x[:100]...)
			x = x[100:]
		}
		if flags&8 != 0 && len(x) >= 4 {
			x = x[4:]
		}
		// LAME's tag: the encoder's delay and padding.
		if len(x) >= 24 && (string(x[:4]) == "LAME" || string(x[:4]) == "Lavc" || string(x[:4]) == "Lavf") {
			d := x[21:24]
			s.delay += int(d[0])<<4 | int(d[1]>>4)
			padding = int(d[1]&15)<<8 | int(d[2])
		}
		s.frames *= int64(samples) // (now samples)
	} else if len(first) >= 36+26 && string(first[36:40]) == "VBRI" {
		s.audio = start + int64(flen)
		s.bytes = int64(binary.BigEndian.Uint32(first[36+10:]))
		s.frames = int64(binary.BigEndian.Uint32(first[36+14:])) * int64(samples)
	}
	if s.frames > 0 {
		s.total = max(0, s.frames-int64(s.delay)-int64(padding))
	}
	if err := s.reopen(s.audio); err != nil {
		return nil, err
	}
	s.reset(s.delay * 2)
	return s, nil
}

func (s *mp3Stream) reopen(off int64) error {
	r := s.b.NewReader()
	r.off = off
	d, err := mp3.NewDecoder(readOnly{r})
	if err != nil {
		return ErrUnsupported
	}
	s.dec = d
	if d.SampleRate() > 0 {
		s.rate = d.SampleRate()
	}
	return nil
}

func (s *mp3Stream) Rate() int     { return s.rate }
func (s *mp3Stream) Channels() int { return 2 } // (the decoder gives stereo)

func (s *mp3Stream) Duration() float64 {
	if s.total > 0 {
		return float64(s.total) / float64(s.rate)
	}
	size, done := s.b.Progress()
	if !done || s.bitrate == 0 {
		return nan
	}
	return float64(size-s.start) * 8 / float64(s.bitrate)
}

// frame decodes a frame's worth.
func (s *mp3Stream) frame() ([]float32, error) {
	{
		if cap(s.buf) < 4608 {
			s.buf = make([]byte, 4608)
		}
		n, err := io.ReadFull(s.dec, s.buf[:4608])
		n &^= 3
		out := make([]float32, n/2)
		for i := range out {
			out[i] = float32(int16(binary.LittleEndian.Uint16(s.buf[2*i:]))) / 32768
		}
		if err == io.ErrUnexpectedEOF {
			err = io.EOF
		}
		if len(out) > 0 && err == io.EOF {
			err = nil // (the next call says EOF)
		}
		return out, err
	}
}

func (s *mp3Stream) Read(p []float32) (int, error) {
	if s.total > 0 {
		left := (s.total - s.out) * 2
		if left <= 0 {
			return 0, io.EOF
		}
		if int64(len(p)) > left {
			p = p[:left]
		}
	}
	n, err := s.decoded(p)
	s.out += int64(n / 2)
	return n, err
}

func (s *mp3Stream) decoded(p []float32) (int, error) {
	return s.read(p, 2, func() ([]float32, error) {
		return s.frame()
	})
}

func (s *mp3Stream) Seek(t float64) error {
	s.out = int64(max(0, t*float64(s.rate)))
	// The frame the time is in (counting the delay), and two before it:
	// a frame's data may begin in the frames before (the bit reservoir),
	// and its first half overlaps the frame before, so what those give is
	// dropped.
	j := s.out + int64(s.delay)
	k := max(0, j/int64(s.spf)-2)
	off, ok := s.frameOffset(k)
	if !ok {
		s.reset(0)
		s.blocks.end = true // (past the end)
		return nil
	}
	s.reset(int(j-k*int64(s.spf)) * 2)
	return s.reopen(off)
}

// frameOffset is where frame k of the sound starts, found by walking the
// frame headers from the first (each found kept).
func (s *mp3Stream) frameOffset(k int64) (int64, bool) {
	if len(s.offsets) == 0 {
		s.offsets = []int64{s.audio}
	}
	r := s.b.NewReader()
	h := make([]byte, 4)
	for int64(len(s.offsets)) <= k {
		off := s.offsets[len(s.offsets)-1]
		if n, _ := r.ReadAt(h, off); n < 4 {
			return 0, false
		}
		_, _, l, _, _, ok := mp3Header(h)
		if !ok || l <= 0 {
			return 0, false
		}
		s.offsets = append(s.offsets, off+int64(l))
	}
	return s.offsets[k], true
}
