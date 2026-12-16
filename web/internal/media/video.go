package media

import (
	"io"
	"math"

	"github.com/gtsteffaniak/go-vpx/pkg/govpx"
)

// Video is a resource's pictures.
type Video interface {
	// Size is the pictures' size, as the resource says it.
	Size() (w, h int)
	// Next decodes the next frame shown: its time (seconds) and pixels
	// (RGBA, w×h, a slice of its own); io.EOF after the last.
	Next() (t float64, w, h int, rgba []byte, err error)
	// Seek goes to the key frame at or before t: Next gives the frames
	// from there.
	Seek(t float64) error
}

// OpenVideo decodes the pictures of the resource in b: WebM's VP8 or VP9
// (profile 0), or MP4's H.264.
func OpenVideo(b *Buffer) (Video, error) {
	r := b.NewReader()
	head := make([]byte, 8)
	if n, _ := r.ReadAt(head, 0); n == 8 && isMP4Box(string(head[4:8])) {
		s, err := openMP4Pictures(b.NewReader())
		if err != nil {
			return nil, err
		}
		return newTrackVideo(&s.vtrack, &mp4Pictures{s})
	}
	if string(head[:4]) != "\x1a\x45\xdf\xa3" {
		return nil, ErrUnsupported
	}
	f, err := openWebMFile(b)
	if err != nil {
		return nil, err
	}
	tr := f.track(true)
	if tr == nil {
		return nil, ErrUnsupported
	}
	return newWebMVideo(tr, &fileTrack{f: f, c: f.cursor(f.clusters), track: tr.num})
}

// newTrackVideo decodes a picture track's frames: VP8, VP9, AV1, H.264
// or H.265.
func newTrackVideo(tr *webmTrack, src packetSource) (Video, error) {
	if tr.codec == "V_MPEG4/ISO/AVC" || tr.codec == "V_MPEGH/ISO/HEVC" {
		return newAVCVideo(tr, src)
	}
	return newWebMVideo(tr, src)
}

// newWebMVideo decodes a picture track's frames.
func newWebMVideo(tr *webmTrack, src packetSource) (*webmVideo, error) {
	v := &webmVideo{tr: tr, src: src}
	switch tr.codec {
	case "V_VP8":
		d, err := govpx.NewVP8Decoder(govpx.DecoderOptions{})
		if err != nil {
			return nil, ErrUnsupported
		}
		v.dec, v.reset = d, d.Reset
	case "V_VP9":
		d, err := govpx.NewVP9Decoder(govpx.VP9DecoderOptions{})
		if err != nil {
			return nil, ErrUnsupported
		}
		v.dec, v.reset = d, d.Reset
	case "V_AV1":
		d := newAV1Decoder(tr.priv)
		v.dec, v.reset = d, d.Reset
	default:
		return nil, ErrUnsupported
	}
	return v, nil
}

type vpxDecoder interface {
	Decode([]byte) error
	NextFrame() (govpx.Image, bool)
}

type webmVideo struct {
	tr    *webmTrack
	src   packetSource
	dec   vpxDecoder
	reset func()
	key   bool // a key frame's been decoded since the start or a seek
}

func (v *webmVideo) Size() (int, int) { return v.tr.w, v.tr.h }

func (v *webmVideo) Next() (float64, int, int, []byte, error) {
	for {
		pkt, err := v.src.next()
		if err == ErrStalled {
			return 0, 0, 0, nil, err
		}
		if err != nil {
			return 0, 0, 0, nil, io.EOF
		}
		if !v.key && !pkt.key {
			continue // (what comes before a key frame can't be decoded)
		}
		if err := v.dec.Decode(pkt.data); err != nil {
			continue
		}
		v.key = true
		img, ok := v.dec.NextFrame()
		if !ok || img.Width <= 0 || img.Height <= 0 {
			continue // (a frame not shown: an alternate reference)
		}
		return pkt.t, img.Width, img.Height, toRGBA(img), nil
	}
}

func (v *webmVideo) Seek(t float64) error {
	v.src.seekTime(t)
	v.reset()
	v.key = false
	return nil
}

// toRGBA converts an I420 picture to RGBA (BT.601, limited range: what
// VP8 is, and VP9 is unless it says otherwise).
func toRGBA(img govpx.Image) []byte {
	w, h := img.Width, img.Height
	out := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		yr := img.Y[y*img.YStride:]
		ur := img.U[(y/2)*img.UStride:]
		vr := img.V[(y/2)*img.VStride:]
		o := out[y*w*4:]
		for x := 0; x < w; x++ {
			c := (int32(yr[x]) - 16) * 298
			d := int32(ur[x/2]) - 128
			e := int32(vr[x/2]) - 128
			o[x*4] = clamp8((c + 409*e + 128) >> 8)
			o[x*4+1] = clamp8((c - 100*d - 208*e + 128) >> 8)
			o[x*4+2] = clamp8((c + 516*d + 128) >> 8)
			o[x*4+3] = 255
		}
	}
	return out
}

func clamp8(v int32) byte {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return byte(v)
}

// videoClock is the sound of a WebM with no sound track: silence, as
// long as its pictures go on (so a video without sound plays by the same
// clock as one with).
type videoClock struct {
	src   packetSource
	dur   func() float64
	pos   int64 // samples given
	limit int64 // how far the pictures seen so far go
	last  float64
	gap   float64 // between the last two pictures
	done  bool
}

const clockRate = 8000

func newVideoClock(f *webmFile) Stream {
	tr := f.track(true)
	return &videoClock{src: &fileTrack{f: f, c: f.cursor(f.clusters), track: tr.num}, dur: func() float64 { return f.dur }, gap: 1.0 / 30}
}

func (s *videoClock) hasVideo() bool    { return true }
func (s *videoClock) Rate() int         { return clockRate }
func (s *videoClock) Channels() int     { return 1 }
func (s *videoClock) Duration() float64 { return s.dur() }

func (s *videoClock) Read(p []float32) (int, error) {
	for s.pos >= s.limit && !s.done {
		pkt, err := s.src.next()
		if err == ErrStalled {
			return 0, err
		}
		if err != nil {
			s.done = true
			end := s.last + s.gap
			if d := s.dur(); !math.IsNaN(d) && !math.IsInf(d, 0) {
				end = d
			}
			s.limit = max(s.limit, int64(end*clockRate))
			break
		}
		if pkt.t > s.last {
			s.gap, s.last = pkt.t-s.last, pkt.t
		}
		s.limit = max(s.limit, int64(pkt.t*clockRate))
	}
	n := int(min(int64(len(p)), s.limit-s.pos))
	if n <= 0 {
		return 0, io.EOF
	}
	clear(p[:n])
	s.pos += int64(n)
	return n, nil
}

func (s *videoClock) Seek(t float64) error {
	s.src.seekTime(t)
	s.pos, s.limit, s.done = int64(max(0, t)*clockRate), 0, false
	return nil
}
