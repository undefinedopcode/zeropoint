package media

import (
	"io"

	"github.com/undefinedopcode/zeropoint/web/internal/media/h264"
)

// avcVideo decodes an H.264 or H.265 track's samples (MP4's: NAL units
// after their lengths, with an avcC or hvcC to start).
type avcVideo struct {
	tr         *webmTrack
	src        packetSource
	dec        nalDecoder
	lengthSize int
	key        bool // a key frame's been decoded since the start or a seek
	flushed    bool // the end's come: what's held back is out
}

func newAVCVideo(tr *webmTrack, src packetSource) (*avcVideo, error) {
	v := &avcVideo{tr: tr, src: src, dec: h264.NewDecoder()}
	if tr.codec == "V_MPEGH/ISO/HEVC" {
		v.dec = newHEVCDecoder()
	}
	n, err := v.dec.DecodeConfig(tr.priv)
	if err != nil {
		return nil, ErrUnsupported
	}
	v.lengthSize = n
	return v, nil
}

func (v *avcVideo) Size() (int, int) { return v.tr.w, v.tr.h }

func (v *avcVideo) Next() (float64, int, int, []byte, error) {
	for {
		if f, ok := v.dec.Frame(); ok {
			t, _ := f.Tag.(float64)
			return t, f.Width, f.Height, yuvToRGBA(f), nil
		}
		if v.flushed {
			return 0, 0, 0, nil, io.EOF
		}
		pkt, err := v.src.next()
		if err == ErrStalled {
			return 0, 0, 0, nil, err
		}
		if err != nil {
			v.dec.Flush()
			v.flushed = true
			continue
		}
		if !v.key && !pkt.key {
			continue // (what comes before a key frame can't be decoded)
		}
		v.key = true
		v.dec.Tag(pkt.t)
		v.dec.DecodeSample(pkt.data, v.lengthSize) // (a damaged picture is concealed, or dropped)
	}
}

func (v *avcVideo) Seek(t float64) error {
	v.src.seekTime(t)
	v.dec.Reset()
	v.key, v.flushed = false, false
	return nil
}

// yuvToRGBA converts a decoded picture to RGBA, by the matrix and range
// its stream says (BT.709 or BT.601; unsaid, BT.709 for HD).
func yuvToRGBA(f *h264.Frame) []byte {
	w, h := f.Width, f.Height
	bt709 := f.Matrix == 1 || f.Matrix != 5 && f.Matrix != 6 && h >= 720
	// (×256: Y's scale, Cr to R, Cb and Cr to G, Cb to B)
	var ky, rv, gu, gv, bu, yoff int32
	switch {
	case bt709 && !f.FullRange:
		ky, rv, gu, gv, bu, yoff = 298, 459, 55, 136, 541, 16
	case bt709:
		ky, rv, gu, gv, bu, yoff = 256, 403, 48, 120, 475, 0
	case !f.FullRange:
		ky, rv, gu, gv, bu, yoff = 298, 409, 100, 208, 516, 16
	default:
		ky, rv, gu, gv, bu, yoff = 256, 359, 88, 183, 454, 0
	}
	out := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		yr := f.Y[y*f.YStride : y*f.YStride+w]
		ur := f.Cb[(y/2)*f.CStride:]
		vr := f.Cr[(y/2)*f.CStride:]
		o := out[y*w*4 : (y+1)*w*4]
		for x := range yr {
			c := (int32(yr[x])-yoff)*ky + 128
			d := int32(ur[x/2]) - 128
			e := int32(vr[x/2]) - 128
			o[x*4] = clamp8((c + rv*e) >> 8)
			o[x*4+1] = clamp8((c - gu*d - gv*e) >> 8)
			o[x*4+2] = clamp8((c + bu*d) >> 8)
			o[x*4+3] = 255
		}
	}
	return out
}

// mp4Pictures is an MP4 file's video track's samples, as packets (read
// as the file's top-level boxes are reached).
type mp4Pictures struct {
	s *mp4Stream
}

func openMP4Pictures(r *Reader) (*mp4Stream, error) { return openMP4PicturesOf(r, 0) }

// openMP4PicturesOf reads the video track whose ID is id (0: the first).
func openMP4PicturesOf(r *Reader, id uint32) (*mp4Stream, error) {
	s := &mp4Stream{r: r, pictures: true, want: id}
	for !s.haveMoov {
		if !s.nextBox() {
			return nil, ErrUnsupported
		}
	}
	if s.vtrack.codec == "" {
		return nil, ErrUnsupported
	}
	return s, nil
}

func (p *mp4Pictures) next() (webmPacket, error) {
	s := p.s
	for s.i >= len(s.samples) {
		if !s.nextBox() {
			return webmPacket{}, io.EOF
		}
	}
	sm := s.samples[s.i]
	s.i++
	data := make([]byte, sm.size)
	if _, err := s.r.ReadAt(data, sm.off); err != nil {
		return webmPacket{}, io.EOF
	}
	ts := float64(s.timescale)
	return webmPacket{track: s.vtrack.num, t: (float64(sm.t) + float64(sm.cts) - float64(s.shift)) / ts,
		cts: float64(sm.cts) / ts, key: sm.key, data: data}, nil
}

// seekTime goes to the last key frame at or before t.
func (p *mp4Pictures) seekTime(t float64) {
	s := p.s
	target := max(0, t)*float64(s.timescale) + float64(s.shift)
	for {
		n := len(s.samples)
		if n > 0 && float64(s.samples[n-1].t) > target || !s.nextBox() {
			break
		}
	}
	at := 0
	for i := range s.samples {
		if float64(s.samples[i].t) > target { // (in decode order)
			break
		}
		if s.samples[i].key && float64(s.samples[i].t)+float64(s.samples[i].cts) <= target {
			at = i
		}
	}
	s.i = at
}

// seconds is the track's duration, if the file says.
func (s *mp4Stream) seconds() float64 {
	if s.duration > 0 {
		return float64(s.duration) / float64(s.timescale)
	}
	return nan
}
