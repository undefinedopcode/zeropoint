package media

import (
	"github.com/jfreymuth/oggvorbis"
)

// vorbisStream is Vorbis in Ogg. The reader plays from a plain stream;
// its length, and seeking, want the whole resource (they read its last
// page), so they wait for it.
type vorbisStream struct {
	b      *Buffer
	v      *oggvorbis.Reader
	seeker bool
	length int64 // samples, once known
}

func openVorbis(b *Buffer) (Stream, error) {
	v, err := oggvorbis.NewReader(readOnly{b.NewReader()})
	if err != nil {
		return nil, ErrUnsupported
	}
	return &vorbisStream{b: b, v: v}, nil
}

func (s *vorbisStream) Rate() int     { return s.v.SampleRate() }
func (s *vorbisStream) Channels() int { return s.v.Channels() }

func (s *vorbisStream) Duration() float64 {
	if s.length == 0 {
		if _, done := s.b.Progress(); !done {
			return nan
		}
		g, err := lastGranule(s.b.NewReader())
		if err != nil || g <= 0 {
			return nan
		}
		s.length = g
	}
	return float64(s.length) / float64(s.v.SampleRate())
}

func (s *vorbisStream) Read(p []float32) (int, error) { return s.v.Read(p) }

func (s *vorbisStream) Seek(t float64) error {
	if !s.seeker {
		v, err := oggvorbis.NewReader(s.b.NewReader())
		if err != nil {
			return err
		}
		s.v, s.seeker = v, true
	}
	return s.v.SetPosition(int64(max(0, t*float64(s.v.SampleRate()))))
}
