package media

import (
	"io"

	aac "github.com/arabian9ts/aac-go"
	"github.com/arabian9ts/aac-go/adts"
)

var aacRates = []int{96000, 88200, 64000, 48000, 44100, 32000, 24000, 22050, 16000, 12000, 11025, 8000, 7350}

// aacRateIndex is a sample rate's index in the ADTS table (the nearest).
func aacRateIndex(rate int) uint8 {
	best := 0
	for i, r := range aacRates {
		if abs(r-rate) < abs(aacRates[best]-rate) {
			best = i
		}
	}
	return uint8(best)
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// aacFrames decodes AAC-LC frames (raw, given an ADTS header each).
type aacFrames struct {
	dec       *aac.Decoder
	rateIndex uint8
	ch        int
}

func newAACFrames(rateIndex uint8, ch int) (*aacFrames, error) {
	d, err := aac.NewDecoder()
	if err != nil {
		return nil, err
	}
	return &aacFrames{dec: d, rateIndex: rateIndex, ch: ch}, nil
}

// raw decodes a raw frame (an MP4 sample).
func (a *aacFrames) raw(frame []byte) ([]float32, error) {
	h, err := adts.Header{Profile: 1, SamplingFrequencyIndex: a.rateIndex, ChannelConfiguration: uint8(a.ch),
		FrameLength: adts.HeaderSize + len(frame), BufferFullness: adts.VariableBitRateBufferFullness}.Build()
	if err != nil {
		return nil, err
	}
	return a.adts(append(h, frame...))
}

// adts decodes a frame with its ADTS header.
func (a *aacFrames) adts(frame []byte) ([]float32, error) {
	pcm, err := a.dec.Decode(frame)
	if err != nil {
		return nil, err
	}
	out := make([]float32, len(pcm))
	pcm16(out, pcm)
	return out, nil
}

// adtsStream is AAC-LC in ADTS frames (an .aac file, or HLS audio).
type adtsStream struct {
	b      *Buffer
	r      *Reader
	start  int64
	off    int64
	rate   int
	ch     int
	frames *aacFrames
	count  int64 // frames in all, once known
	blocks
}

func openADTS(b *Buffer, start int64) (Stream, error) {
	r := b.NewReader()
	hb := make([]byte, adts.HeaderSize)
	if _, err := r.ReadAt(hb, start); err != nil {
		return nil, ErrUnsupported
	}
	h, err := adts.Parse(hb)
	if err != nil || h.Profile != 1 || int(h.SamplingFrequencyIndex) >= len(aacRates) || h.ChannelConfiguration < 1 || h.ChannelConfiguration > 2 {
		return nil, ErrUnsupported
	}
	s := &adtsStream{b: b, r: r, start: start, off: start, rate: aacRates[h.SamplingFrequencyIndex], ch: int(h.ChannelConfiguration)}
	if s.frames, err = newAACFrames(h.SamplingFrequencyIndex, s.ch); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *adtsStream) Rate() int     { return s.rate }
func (s *adtsStream) Channels() int { return s.ch }

// frameAt is the length of the ADTS frame at off (0 at the end).
func (s *adtsStream) frameAt(off int64) int {
	hb := make([]byte, adts.HeaderSize)
	if _, err := s.r.ReadAt(hb, off); err != nil {
		return 0
	}
	h, err := adts.Parse(hb)
	if err != nil || h.FrameLength < adts.HeaderSize {
		return 0
	}
	return h.FrameLength
}

func (s *adtsStream) Duration() float64 {
	if s.count == 0 {
		if _, done := s.b.Progress(); !done {
			return nan
		}
		for off := s.start; ; s.count++ {
			l := s.frameAt(off)
			if l == 0 {
				break
			}
			off += int64(l)
		}
	}
	return float64(s.count*1024) / float64(s.rate)
}

func (s *adtsStream) Read(p []float32) (int, error) {
	return s.read(p, s.ch, func() ([]float32, error) {
		l := s.frameAt(s.off)
		if l == 0 {
			return nil, io.EOF
		}
		f := make([]byte, l)
		if _, err := s.r.ReadAt(f, s.off); err != nil {
			return nil, io.EOF
		}
		s.off += int64(l)
		out, err := s.frames.adts(f)
		if err != nil {
			return []float32{}, nil // (on to the next frame)
		}
		return out, nil
	})
}

func (s *adtsStream) Seek(t float64) error {
	target := int64(max(0, t*float64(s.rate)))
	k := max(0, target/1024-1) // (a frame before, for the overlap)
	off := s.start
	for i := int64(0); i < k; i++ {
		l := s.frameAt(off)
		if l == 0 {
			s.reset(0)
			s.blocks.end = true
			return nil
		}
		off += int64(l)
	}
	f, err := newAACFrames(s.frames.rateIndex, s.ch)
	if err != nil {
		return err
	}
	s.frames, s.off = f, off
	s.reset(int(target-k*1024) * s.ch)
	return nil
}
