package media

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"

	"github.com/tphakala/go-opus/opus"
)

// opusStream is Opus in Ogg (mono or stereo: channel mapping family 0),
// at 48kHz. Its time is the granule position less the pre-skip; a seek
// finds the page before (less 80ms for the decoder to settle) by
// bisection, and decodes from there.
type opusStream struct {
	b       *Buffer
	o       *oggReader
	dec     *opus.Decoder
	ch      int
	preskip int64
	gain    float32
	dataOff int64
	pos     int64 // the granule position of the next sample decoded
	total   int64 // the last granule position, once known
	pcm     []int16
	blocks
}

func openOpus(b *Buffer) (Stream, error) {
	o := &oggReader{r: b.NewReader()}
	head, _, err := o.packet()
	if err != nil || len(head) < 19 || !bytes.HasPrefix(head, []byte("OpusHead")) {
		return nil, ErrUnsupported
	}
	ch := int(head[9])
	if head[18] != 0 || ch < 1 || ch > 2 {
		return nil, ErrUnsupported // (multichannel mappings: not yet)
	}
	if _, _, err := o.packet(); err != nil { // OpusTags
		return nil, ErrUnsupported
	}
	dec, err := opus.NewDecoder(48000, ch)
	if err != nil {
		return nil, ErrUnsupported
	}
	s := &opusStream{b: b, o: o, dec: dec, ch: ch, preskip: int64(binary.LittleEndian.Uint16(head[10:])),
		gain: float32(math.Pow(10, float64(int16(binary.LittleEndian.Uint16(head[16:])))/(20*256))), dataOff: o.off,
		pcm: make([]int16, 5760*ch)}
	s.reset(int(s.preskip) * ch)
	return s, nil
}

func (s *opusStream) Rate() int     { return 48000 }
func (s *opusStream) Channels() int { return s.ch }

func (s *opusStream) Duration() float64 {
	if s.total == 0 {
		if _, done := s.b.Progress(); !done {
			return nan
		}
		g, err := lastGranule(s.b.NewReader())
		if err != nil || g <= 0 {
			return nan
		}
		s.total = g
	}
	return float64(max(0, s.total-s.preskip)) / 48000
}

func (s *opusStream) Read(p []float32) (int, error) {
	return s.read(p, s.ch, func() ([]float32, error) {
		pkt, last, err := s.o.packet()
		if err != nil {
			return nil, err
		}
		n, err := s.dec.Decode(pkt, s.pcm)
		if err != nil {
			return []float32{}, nil // (a bad packet: on to the next)
		}
		if last && s.o.eos && s.o.granule > s.pos {
			n = int(min(int64(n), s.o.granule-s.pos)) // (the end trimmed)
		}
		s.pos += int64(n)
		out := make([]float32, n*s.ch)
		for i := range out {
			out[i] = float32(s.pcm[i]) / 32768 * s.gain
		}
		if last && s.o.eos {
			return out, io.EOF
		}
		return out, nil
	})
}

func (s *opusStream) Seek(t float64) error {
	target := int64(max(0, t*48000)) + s.preskip
	want := target - 3840
	s.dec.Reset()
	page, from := int64(-1), int64(0)
	if want > 0 {
		size, err := s.o.r.Seek(0, io.SeekEnd)
		if err != nil {
			return err
		}
		// The last page whose granule position is at most want: its end
		// is where the packets after it (from its granule) begin.
		lo, hi := s.dataOff, size
		for hi-lo > 8192 {
			mid := lo + (hi-lo)/2
			g, pstart, _ := s.o.pageAt(mid, hi)
			if g == -1 || g > want {
				hi = mid
			} else {
				lo = max(pstart, lo+1)
			}
		}
		for off := lo; off < hi; {
			g, pstart, end := s.o.pageAt(off, size)
			if g == -1 || g > want || end <= off {
				break
			}
			page, from, off = pstart, g, end
		}
	}
	var err error
	if page < 0 {
		s.o.pkt, s.o.segs, s.o.segI = nil, nil, 0
		s.o.off, s.o.dropFirst = s.dataOff, false
	} else {
		err = s.o.resumeAfter(page)
	}
	if err != nil {
		s.reset(0)
		s.blocks.end = true
		return nil
	}
	s.pos = from
	s.reset(int(max(0, target-from)) * s.ch)
	return nil
}
