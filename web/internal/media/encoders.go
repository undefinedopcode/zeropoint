package media

import (
	"encoding/binary"
	"errors"
	"image"
	"math"

	"github.com/gtsteffaniak/go-vpx/pkg/govpx"
	"github.com/tphakala/go-opus/opus"
)

// ------------------------------------------------------------- video --

// VideoEncoderConfig is what a VideoEncoder's configured with.
type VideoEncoderConfig struct {
	Codec         string
	Width, Height int
	Bitrate       int     // bits a second (0: a default for the size)
	Framerate     float64 // (0: 30)
	Constant      bool    // constant bitrate
	Realtime      bool    // latencyMode "realtime"
	Layers        int     // temporal layers (1 to 3)
}

// EncodedVideo is an encoded frame: its data, whether it's a key frame,
// its temporal layer, and the tag its picture was given.
type EncodedVideo struct {
	Data  []byte
	Key   bool
	Layer int
	Tag   any
}

// ChunkVideoEncoder encodes I420 pictures, a frame for each.
type ChunkVideoEncoder interface {
	Encode(p *Picture, key bool) (EncodedVideo, error)
	Close()
}

// VideoEncoderCodec says whether codec can be encoded: nil, ErrCodec
// (it's no codec string), or ErrUnsupported.
func VideoEncoderCodec(codec string) error {
	kind, err := VideoCodec(codec)
	if err != nil {
		return err
	}
	if kind != "vp8" && kind != "vp9" {
		return ErrUnsupported
	}
	return nil
}

// (go-vpx's largest frame side)
const maxEncodeSide = 16383

// NewChunkVideoEncoder makes an encoder for c.
func NewChunkVideoEncoder(c VideoEncoderConfig) (ChunkVideoEncoder, error) {
	kind, err := VideoCodec(c.Codec)
	if err != nil {
		return nil, err
	}
	if c.Width <= 0 || c.Height <= 0 || c.Width > maxEncodeSide || c.Height > maxEncodeSide || c.Layers < 1 || c.Layers > 3 {
		return nil, ErrUnsupported
	}
	fps := int(math.Round(c.Framerate))
	if fps <= 0 {
		fps = 30
	}
	kbps := c.Bitrate / 1000
	if kbps <= 0 {
		// (about a tenth of a bit a pixel a frame)
		kbps = max(100, c.Width*c.Height*fps/10000)
	}
	rc := govpx.RateControlVBR
	if c.Constant {
		rc = govpx.RateControlCBR
	}
	// (realtime, whatever the latency mode: go-vpx's good-quality VP9
	// streams don't all decode, nor its good-quality VP8 temporal
	// layers' base layer on its own)
	deadline, cpu := govpx.DeadlineRealtime, 8
	ts := govpx.TemporalScalabilityConfig{}
	switch c.Layers {
	case 2:
		ts = govpx.TemporalScalabilityConfig{Enabled: true, Mode: govpx.TemporalLayeringTwoLayers}
	case 3:
		ts = govpx.TemporalScalabilityConfig{Enabled: true, Mode: govpx.TemporalLayeringThreeLayers}
	}
	switch kind {
	case "vp8":
		e, err := govpx.NewVP8Encoder(govpx.EncoderOptions{
			Width: c.Width, Height: c.Height, FPS: fps,
			RateControlMode: rc, TargetBitrateKbps: kbps,
			Deadline: deadline, CpuUsed: cpu, TemporalScalability: ts,
		})
		if err != nil {
			return nil, ErrUnsupported
		}
		if c.Layers > 1 {
			// (as with VP9: a layer's probabilities its own)
			if err := e.SetErrorResilient(true, false); err != nil {
				return nil, ErrUnsupported
			}
		}
		return &vp8Encoder{e: e, w: c.Width, h: c.Height, buf: make([]byte, c.Width*c.Height*3+4096)}, nil
	case "vp9":
		e, err := govpx.NewVP9Encoder(govpx.VP9EncoderOptions{
			Width: c.Width, Height: c.Height, FPS: fps,
			RateControlModeSet: true, RateControlMode: rc, TargetBitrateKbps: kbps,
			Deadline: deadline, CpuUsed: int8(cpu), TemporalScalability: ts,
			// (each frame on its own probabilities, so a layer decodes
			// without those above it)
			ErrorResilient: c.Layers > 1,
		})
		if err != nil {
			return nil, ErrUnsupported
		}
		return &vp9Encoder{e: e, w: c.Width, h: c.Height, buf: make([]byte, c.Width*c.Height*3+4096)}, nil
	}
	return nil, ErrUnsupported
}

type vp8Encoder struct {
	e    *govpx.VP8Encoder
	w, h int
	pts  uint64
	buf  []byte
}

func (v *vp8Encoder) Encode(p *Picture, key bool) (EncodedVideo, error) {
	var flags govpx.EncodeFlags
	if key {
		flags = govpx.EncodeForceKeyFrame
	}
	img := govpx.Image{Width: v.w, Height: v.h, Y: p.Y, U: p.U, V: p.V, YStride: p.YStride, UStride: p.CStride, VStride: p.CStride}
	r, err := v.e.EncodeInto(v.buf, img, v.pts, 1, flags)
	v.pts++
	if err != nil {
		return EncodedVideo{}, err
	}
	if r.Dropped || len(r.Data) == 0 {
		return EncodedVideo{}, errors.New("vp8: no frame")
	}
	return EncodedVideo{Data: append([]byte(nil), r.Data...), Key: r.KeyFrame, Layer: r.TemporalLayerID, Tag: p.Tag}, nil
}

func (v *vp8Encoder) Close() { v.e.Close() }

type vp9Encoder struct {
	e      *govpx.VP9Encoder
	w, h   int
	buf    []byte
	matrix int
	full   bool
}

// vp9Spaces: matrix_coefficients and VP9's color_space for each other.
var vp9Spaces = map[int]govpx.VP9ColorSpace{1: govpx.VP9ColorSpaceBT709, 5: govpx.VP9ColorSpaceBT601, 6: govpx.VP9ColorSpaceSMPTE170,
	7: govpx.VP9ColorSpaceSMPTE240, 9: govpx.VP9ColorSpaceBT2020}

func (v *vp9Encoder) Encode(p *Picture, key bool) (EncodedVideo, error) {
	if p.Matrix != v.matrix || p.FullRange != v.full {
		// (said in the key frames' headers from here on)
		v.matrix, v.full = p.Matrix, p.FullRange
		v.e.SetColorSpace(vp9Spaces[p.Matrix])
		cr := govpx.VP9ColorRangeStudio
		if p.FullRange {
			cr = govpx.VP9ColorRangeFull
		}
		v.e.SetColorRange(cr)
	}
	var flags govpx.EncodeFlags
	if key {
		flags = govpx.EncodeForceKeyFrame
	}
	img := &image.YCbCr{Y: p.Y, Cb: p.U, Cr: p.V, YStride: p.YStride, CStride: p.CStride,
		SubsampleRatio: image.YCbCrSubsampleRatio420, Rect: image.Rect(0, 0, v.w, v.h)}
	r, err := v.e.EncodeIntoWithFlagsResult(img, v.buf, flags)
	if err != nil {
		return EncodedVideo{}, err
	}
	if r.Dropped || len(r.Data) == 0 {
		return EncodedVideo{}, errors.New("vp9: no frame")
	}
	return EncodedVideo{Data: append([]byte(nil), r.Data...), Key: r.KeyFrame, Layer: r.TemporalLayerID, Tag: p.Tag}, nil
}

func (v *vp9Encoder) Close() { v.e.Close() }

// ------------------------------------------------------------- audio --

// OpusEncoderConfig is an Opus AudioEncoder's configuration.
type OpusEncoderConfig struct {
	Rate, Channels int
	Bitrate        int // (0: the encoder's own)
	Constant       bool
	FrameDuration  int // microseconds (0: 20000)
	Complexity     int // (0: the default)
	DTX            bool
}

// EncodedAudio is an encoded packet: its data, the time of its first
// sample (microseconds since the first input's), and its duration.
type EncodedAudio struct {
	Data             []byte
	Offset, Duration int64
}

// OpusChunkEncoder encodes planar float sound to Opus packets, a
// frame duration each; sound at a rate Opus hasn't is resampled to
// 48 kHz.
type OpusChunkEncoder struct {
	e         *opus.Encoder
	rate      int // the input's
	codedRate int // the encoder's
	ch        int
	frame     int // samples a packet, at the coded rate
	pending   [][]float32
	pos       float64     // (resampling: the next output's place in the input)
	last      [][]float32 // (and each channel's last sample)
	sent      int64       // samples coded
	buf       []byte
	in        []int16
}

// OpusRate says whether Opus codes rate as it is.
func opusRate(rate int) bool {
	switch rate {
	case 8000, 12000, 16000, 24000, 48000:
		return true
	}
	return false
}

// NewOpusChunkEncoder makes an encoder for c.
func NewOpusChunkEncoder(c OpusEncoderConfig) (*OpusChunkEncoder, error) {
	if c.Channels < 1 || c.Channels > 2 || c.Rate < 3000 || c.Rate > 384000 {
		return nil, ErrUnsupported
	}
	coded := c.Rate
	if !opusRate(coded) {
		coded = 48000
	}
	fd := c.FrameDuration
	if fd == 0 {
		fd = 20000
	}
	if fd%2500 != 0 || fd > 120000 {
		return nil, ErrUnsupported
	}
	switch fd {
	case 2500, 5000, 10000, 20000, 40000, 60000, 80000, 100000, 120000:
	default:
		// (a duration Opus hasn't: coded in the longest it has that
		// divides it)
		for _, d := range []int{20000, 10000, 5000, 2500} {
			if fd%d == 0 {
				fd = d
				break
			}
		}
	}
	e, err := opus.NewEncoder(opus.EncoderConfig{SampleRate: coded, Channels: c.Channels, Bitrate: c.Bitrate, CBR: c.Constant,
		Complexity: c.Complexity, DTX: c.DTX})
	if err != nil {
		return nil, ErrUnsupported
	}
	return &OpusChunkEncoder{e: e, rate: c.Rate, codedRate: coded, ch: c.Channels, frame: coded * fd / 1000000,
		pending: make([][]float32, c.Channels), buf: make([]byte, 6*1276)}, nil
}

// Description is its OpusHead (RFC 7845 5.1).
func (o *OpusChunkEncoder) Description() []byte {
	b := make([]byte, 19)
	copy(b, "OpusHead")
	b[8] = 1
	b[9] = byte(o.ch)
	binary.LittleEndian.PutUint16(b[10:], uint16(o.e.PreSkip()))
	binary.LittleEndian.PutUint32(b[12:], uint32(o.rate))
	return b
}

// Encode takes planar samples (a slice a channel) and gives the
// packets now whole.
func (o *OpusChunkEncoder) Encode(chans [][]float32) ([]EncodedAudio, error) {
	if len(chans) != o.ch {
		return nil, ErrCodec
	}
	if o.rate == o.codedRate {
		for c := range chans {
			o.pending[c] = append(o.pending[c], chans[c]...)
		}
	} else {
		o.resample(chans)
	}
	return o.drain(false)
}

// resample (linearly) to the coded rate; each channel's last input
// sample's kept for the interval across calls.
func (o *OpusChunkEncoder) resample(chans [][]float32) {
	step := float64(o.rate) / float64(o.codedRate)
	if o.last == nil {
		o.last = make([][]float32, o.ch)
	}
	next := o.pos
	for c, src := range chans {
		in := append(append([]float32(nil), o.last[c]...), src...)
		if len(in) == 0 {
			continue
		}
		end := float64(len(in) - 1)
		p := o.pos
		for ; p <= end; p += step {
			i := int(p)
			v := in[i]
			if i+1 < len(in) {
				f := float32(p - float64(i))
				v = v*(1-f) + in[i+1]*f
			}
			o.pending[c] = append(o.pending[c], v)
		}
		next = p - end
		o.last[c] = in[len(in)-1:]
	}
	o.pos = next
}

// Flush codes what's left, padded with silence; what's given next
// starts again at offset 0.
func (o *OpusChunkEncoder) Flush() ([]EncodedAudio, error) {
	out, err := o.drain(true)
	o.pos, o.sent, o.last = 0, 0, nil
	return out, err
}

func (o *OpusChunkEncoder) drain(all bool) ([]EncodedAudio, error) {
	var out []EncodedAudio
	for len(o.pending[0]) >= o.frame || all && len(o.pending[0]) > 0 {
		n := min(o.frame, len(o.pending[0]))
		o.in = o.in[:0]
		for i := 0; i < o.frame; i++ {
			for c := 0; c < o.ch; c++ {
				var v float32
				if i < n {
					v = o.pending[c][i]
				}
				o.in = append(o.in, int16(math.Max(-32768, math.Min(32767, math.Round(float64(v)*32767)))))
			}
		}
		for c := range o.pending {
			o.pending[c] = o.pending[c][n:]
		}
		m, err := o.e.Encode(o.in, o.buf)
		if err != nil {
			return out, err
		}
		dur := int64(o.frame) * 1000000 / int64(o.codedRate)
		out = append(out, EncodedAudio{Data: append([]byte(nil), o.buf[:m]...),
			Offset: o.sent * 1000000 / int64(o.codedRate), Duration: dur})
		o.sent += int64(o.frame)
	}
	return out, nil
}

// Reset starts over: what's pending is dropped.
func (o *OpusChunkEncoder) Reset() {
	o.e.Reset()
	for c := range o.pending {
		o.pending[c] = nil
	}
	o.pos, o.sent, o.last = 0, 0, nil
}
