package media

import (
	"io"

	"github.com/mewkiz/flac"
)

// flacStream is FLAC. It reads ahead with a plain stream; a seek opens a
// seeking one (its frames found by its seek table, or by searching).
type flacStream struct {
	b      *Buffer
	start  int64
	s      *flac.Stream
	seeker bool
	rate   int
	ch     int
	bits   int
	total  uint64
	blocks
}

func openFLAC(b *Buffer, start int64) (Stream, error) {
	r := b.NewReader()
	r.off = start
	s, err := flac.New(readOnly{r})
	if err != nil {
		return nil, ErrUnsupported
	}
	f := &flacStream{b: b, start: start, s: s, rate: int(s.Info.SampleRate), ch: int(s.Info.NChannels),
		bits: int(s.Info.BitsPerSample), total: s.Info.NSamples}
	if f.rate == 0 || f.ch == 0 || f.bits == 0 {
		return nil, ErrUnsupported
	}
	return f, nil
}

func (f *flacStream) Rate() int     { return f.rate }
func (f *flacStream) Channels() int { return f.ch }
func (f *flacStream) Duration() float64 {
	if f.total == 0 {
		return nan
	}
	return float64(f.total) / float64(f.rate)
}

func (f *flacStream) Read(p []float32) (int, error) {
	scale := float32(int64(1) << (f.bits - 1))
	return f.read(p, f.ch, func() ([]float32, error) {
		fr, err := f.s.ParseNext()
		if err != nil {
			if err == io.ErrUnexpectedEOF {
				err = io.EOF
			}
			return nil, err
		}
		n := len(fr.Subframes[0].Samples)
		out := make([]float32, n*f.ch)
		for c := 0; c < f.ch && c < len(fr.Subframes); c++ {
			for i, v := range fr.Subframes[c].Samples {
				out[i*f.ch+c] = float32(v) / scale
			}
		}
		return out, nil
	})
}

func (f *flacStream) Seek(t float64) error {
	target := uint64(max(0, t*float64(f.rate)))
	if !f.seeker {
		r := f.b.NewReader()
		r.off = f.start
		s, err := flac.NewSeek(r)
		if err != nil {
			return err
		}
		f.s, f.seeker = s, true
	}
	if f.total > 0 && target >= f.total {
		f.reset(0)
		f.blocks.end = true
		return nil
	}
	at, err := f.s.Seek(target)
	if err != nil {
		return err
	}
	f.reset(int(target-min(at, target)) * f.ch)
	return nil
}
