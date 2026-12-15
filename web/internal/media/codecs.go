package media

// Chunk decoders, for WebCodecs: a codec string's decoder, given its
// chunks one at a time (not a file to read through).

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/arabian9ts/aac-go/adts"
	"github.com/gtsteffaniak/go-vpx/pkg/govpx"
	"github.com/hajimehoshi/go-mp3"
	"github.com/mewkiz/flac"

	"github.com/undefinedopcode/zeropoint/web/internal/media/h264"
)

// Picture is a decoded picture: 4:2:0 planes, 8 bits a sample.
type Picture struct {
	W, H             int
	Y, U, V          []byte
	YStride, CStride int
	FullRange        bool
	Matrix           int // matrix_coefficients (H.264's), 0: not said
	Tag              any // what the chunk it's from was given with
}

// ChunkVideoDecoder decodes a video codec's chunks.
type ChunkVideoDecoder interface {
	// Decode decodes a chunk (key: a key frame's), its pictures carrying
	// tag.
	Decode(data []byte, key bool, tag any) error
	// Pictures is the pictures decoded since, in the order they're shown.
	Pictures() []Picture
	// Flush gives up the pictures held back (for reordering).
	Flush()
	// Reset forgets what's been decoded: a key frame comes next.
	Reset()
}

// ErrCodec is a codec string that isn't well formed (as opposed to one
// that's fine but isn't decoded here).
var ErrCodec = errors.New("not a valid codec string")

// VideoCodec says what a WebCodecs video codec string is: its kind
// ("vp8", "vp9", "avc"), or ErrCodec, or ErrUnsupported for a kind (or
// profile) not decoded here.
func VideoCodec(codec string) (string, error) {
	switch {
	case codec == "vp8":
		return "vp8", nil
	case strings.HasPrefix(codec, "vp09."):
		return "vp9", vp9Codec(codec)
	case strings.HasPrefix(codec, "avc1.") || strings.HasPrefix(codec, "avc3."):
		return "avc", avcCodec(codec[5:])
	case strings.HasPrefix(codec, "av01."):
		return "av1", av1Codec(codec[5:])
	case strings.HasPrefix(codec, "hev1.") || strings.HasPrefix(codec, "hvc1."):
		return "", ErrUnsupported
	}
	return "", ErrUnsupported
}

// vp9Codec checks a vp09.PP.LL.DD[.CC.cp.tc.mc.FF] string: profile 0
// (8 bits, 4:2:0) is what's decoded.
func vp9Codec(codec string) error {
	f := strings.Split(codec[5:], ".")
	if len(f) != 3 && len(f) != 8 {
		return ErrCodec
	}
	n := make([]int, len(f))
	for i, s := range f {
		if len(s) != 2 {
			return ErrCodec
		}
		v, err := strconv.Atoi(s)
		if err != nil {
			return ErrCodec
		}
		n[i] = v
	}
	profile, level, depth := n[0], n[1], n[2]
	switch level {
	case 10, 11, 20, 21, 30, 31, 40, 41, 50, 51, 52, 60, 61, 62:
	default:
		return ErrCodec
	}
	if profile > 3 || depth != 8 && depth != 10 && depth != 12 {
		return ErrCodec
	}
	chroma := 1
	if len(n) == 8 {
		chroma = n[3]
		if chroma > 3 || n[7] > 1 {
			return ErrCodec
		}
		// (profiles 0 and 2 are 4:2:0; 1 and 3, the others)
		if (profile == 0 || profile == 2) != (chroma <= 1) {
			return ErrCodec
		}
	}
	if (profile <= 1) != (depth == 8) {
		return ErrCodec
	}
	if profile != 0 {
		return ErrUnsupported
	}
	return nil
}

// avcCodec checks an avc1.PPCCLL string's six hex digits: baseline,
// main and high profiles are decoded (8 bits, 4:2:0, progressive).
func avcCodec(s string) error {
	if len(s) != 6 {
		return ErrCodec
	}
	b, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return ErrCodec
	}
	switch b >> 16 {
	case 66, 77, 100:
		return nil
	case 88, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135:
		return ErrUnsupported
	}
	return ErrCodec
}

// NewChunkVideoDecoder makes a decoder for codec (a string VideoCodec
// takes), given its description (H.264's avcC; none: Annex B).
func NewChunkVideoDecoder(codec string, desc []byte) (ChunkVideoDecoder, error) {
	kind, err := VideoCodec(codec)
	if err != nil {
		return nil, err
	}
	switch kind {
	case "vp8":
		d, err := govpx.NewVP8Decoder(govpx.DecoderOptions{})
		if err != nil {
			return nil, ErrUnsupported
		}
		return &vpxChunks{dec: d, reset: d.Reset}, nil
	case "vp9":
		d, err := govpx.NewVP9Decoder(govpx.VP9DecoderOptions{})
		if err != nil {
			return nil, ErrUnsupported
		}
		return &vpxChunks{dec: d, reset: d.Reset, color: vp9Color}, nil
	case "av1":
		d := newAV1Decoder(desc)
		return &vpxChunks{dec: d, reset: d.Reset, color: func([]byte) (int, bool, bool) { return d.matrix, d.full, true }}, nil
	case "avc":
		a := &avcChunks{d: h264.NewDecoder(), desc: desc}
		if err := a.configure(); err != nil {
			return nil, err
		}
		return a, nil
	}
	return nil, ErrUnsupported
}

type vpxChunks struct {
	dec   vpxDecoder
	reset func()
	out   []Picture
	// color, given a chunk decoded: its color (VP9's key frames', AV1's
	// sequence header's), if it says
	color  func([]byte) (int, bool, bool)
	matrix int
	full   bool
}

func (v *vpxChunks) Decode(data []byte, key bool, tag any) error {
	if err := v.dec.Decode(data); err != nil {
		return err
	}
	if v.color != nil {
		if m, full, ok := v.color(data); ok {
			v.matrix, v.full = m, full
		}
	}
	for {
		img, ok := v.dec.NextFrame()
		if !ok {
			return nil
		}
		if img.Width <= 0 || img.Height <= 0 {
			continue // (not shown: an alternate reference)
		}
		p := copyPicture(img.Width, img.Height, img.Y, img.U, img.V, img.YStride, img.UStride, img.VStride, tag)
		p.Matrix, p.FullRange = v.matrix, v.full
		v.out = append(v.out, p)
	}
}

func (v *vpxChunks) Pictures() []Picture {
	p := v.out
	v.out = nil
	return p
}
func (v *vpxChunks) Flush() {}
func (v *vpxChunks) Reset() { v.reset(); v.out = nil }

// vp9Color reads a VP9 key frame's color config (its uncompressed
// header's, section 6.2): the matrix (as matrix_coefficients) and
// whether it's full range. Not a key frame: ok false.
func vp9Color(b []byte) (matrix int, full, ok bool) {
	pos := 0
	bit := func() int {
		if pos >= 8*len(b) {
			return 0
		}
		v := int(b[pos/8]>>(7-pos%8)) & 1
		pos++
		return v
	}
	bits := func(n int) int {
		v := 0
		for range n {
			v = v<<1 | bit()
		}
		return v
	}
	if len(b) < 10 || bits(2) != 2 { // frame_marker
		return 0, false, false
	}
	profile := bit() | bit()<<1
	if profile == 3 {
		bit()
	}
	if bit() == 1 || bit() != 0 { // show_existing_frame; frame_type 0: a key frame
		return 0, false, false
	}
	bits(2) // show_frame, error_resilient_mode
	if bits(24) != 0x498342 {
		return 0, false, false
	}
	if profile >= 2 {
		bit() // ten_or_twelve_bit
	}
	switch bits(3) {
	case 1:
		matrix = 5
	case 2:
		matrix = 1
	case 3:
		matrix = 6
	case 4:
		matrix = 7
	case 5:
		matrix = 9
	case 7:
		return 0, true, true // sRGB (RGB, full range)
	}
	return matrix, bit() == 1, true
}

// copyPicture copies a decoder's planes (which it'll reuse) tightly.
func copyPicture(w, h int, y, u, v []byte, ys, us, vs int, tag any) Picture {
	cw, ch := (w+1)/2, (h+1)/2
	p := Picture{W: w, H: h, YStride: w, CStride: cw, Tag: tag,
		Y: make([]byte, w*h), U: make([]byte, cw*ch), V: make([]byte, cw*ch)}
	for r := range h {
		copy(p.Y[r*w:(r+1)*w], y[r*ys:])
	}
	for r := range ch {
		copy(p.U[r*cw:(r+1)*cw], u[r*us:])
		copy(p.V[r*cw:(r+1)*cw], v[r*vs:])
	}
	return p
}

type avcChunks struct {
	d          *h264.Decoder
	desc       []byte
	lengthSize int // (0: Annex B)
	out        []Picture
}

func (a *avcChunks) configure() error {
	a.lengthSize = 0
	if a.desc != nil {
		n, err := a.d.DecodeConfig(a.desc)
		if err != nil {
			return err
		}
		a.lengthSize = n
	}
	return nil
}

func (a *avcChunks) Decode(data []byte, key bool, tag any) error {
	a.d.Tag(tag)
	var err error
	if a.lengthSize > 0 {
		err = a.d.DecodeSample(data, a.lengthSize)
	} else {
		b := annexB(data)
		if len(b) == 0 {
			return ErrCodec // (no NAL units: not H.264)
		}
		err = a.d.DecodeSample(b, 4)
	}
	a.take()
	return err
}

// annexB turns NAL units after start codes into NAL units after their
// lengths (four bytes).
func annexB(b []byte) []byte {
	var out []byte
	for _, nal := range splitAnnexB(b) {
		out = binary.BigEndian.AppendUint32(out, uint32(len(nal)))
		out = append(out, nal...)
	}
	return out
}

func splitAnnexB(b []byte) [][]byte {
	var nals [][]byte
	start := -1
	for i := 0; i+2 < len(b); {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 {
			if start >= 0 {
				end := i
				for end > start && b[end-1] == 0 {
					end-- // (a four-byte start code's zero, or trailing zeros)
				}
				nals = append(nals, b[start:end])
			}
			i += 3
			start = i
			continue
		}
		i++
	}
	if start >= 0 && start < len(b) {
		nals = append(nals, b[start:])
	}
	return nals
}

func (a *avcChunks) take() {
	for {
		f, ok := a.d.Frame()
		if !ok {
			return
		}
		p := copyPicture(f.Width, f.Height, f.Y, f.Cb, f.Cr, f.YStride, f.CStride, f.CStride, f.Tag)
		p.FullRange, p.Matrix = f.FullRange, f.Matrix
		a.out = append(a.out, p)
	}
}

func (a *avcChunks) Pictures() []Picture {
	p := a.out
	a.out = nil
	return p
}

func (a *avcChunks) Flush() { a.d.Flush(); a.take() }

func (a *avcChunks) Reset() {
	a.d = h264.NewDecoder()
	a.out = nil
	a.configure()
}

// ------------------------------------------------------------- audio --

// ChunkAudioDecoder decodes an audio codec's chunks.
type ChunkAudioDecoder interface {
	// Decode decodes a chunk: its samples, a slice a channel.
	Decode(data []byte) ([][]float32, error)
	// Rate and Channels are what it decodes to (as of the last chunk).
	Rate() int
	Channels() int
	Reset()
}

// AudioCodec says whether a WebCodecs audio codec string is one decoded
// here: nil, ErrCodec, or ErrUnsupported.
func AudioCodec(codec string) error {
	switch codec {
	case "opus", "vorbis", "flac", "mp3", "mp4a.40.2", "mp4a.40.02", "mp4a.67", "mp4a.69", "mp4a.6B", "mp4a.6b",
		"pcm-u8", "pcm-s16", "pcm-s24", "pcm-s32", "pcm-f32", "ulaw", "alaw":
		return nil
	}
	return ErrUnsupported
}

// NewChunkAudioDecoder makes a decoder for codec at rate, for channels
// (what the configuration says), given its description (the codec's
// setup: OpusHead, Vorbis's headers, FLAC's STREAMINFO, AAC's
// AudioSpecificConfig).
func NewChunkAudioDecoder(codec string, rate, channels int, desc []byte) (ChunkAudioDecoder, error) {
	if err := AudioCodec(codec); err != nil {
		return nil, err
	}
	switch {
	case codec == "opus":
		return newOpusChunks(channels, desc)
	case codec == "vorbis":
		return newVorbisChunks(desc)
	case codec == "flac":
		return newFLACChunks(desc)
	case codec == "mp3" || codec == "mp4a.69" || codec == "mp4a.6B" || codec == "mp4a.6b":
		return &mp3Chunks{}, nil
	case strings.HasPrefix(codec, "mp4a.") && codec != "mp4a.67":
		return newAACChunks(rate, channels, desc)
	case codec == "mp4a.67":
		return newAACChunks(rate, channels, desc)
	}
	return &pcmChunks{format: codec, rate: rate, ch: channels}, nil
}

// planar splits interleaved samples into channels.
func planar(x []float32, ch int) [][]float32 {
	if ch < 1 {
		return nil
	}
	n := len(x) / ch
	out := make([][]float32, ch)
	for c := range out {
		out[c] = make([]float32, n)
		for i := range n {
			out[c][i] = x[i*ch+c]
		}
	}
	return out
}

type opusChunks struct {
	dec interface {
		Decode([]byte, []int16) (int, error)
	}
	re   func()
	ch   int
	gain float32
	pcm  []int16
}

func newOpusChunks(channels int, desc []byte) (*opusChunks, error) {
	ch, gain := channels, float32(1)
	if len(desc) > 0 {
		if len(desc) < 19 || string(desc[:8]) != "OpusHead" {
			return nil, ErrCodec
		}
		ch = int(desc[9])
		if desc[18] != 0 {
			return nil, ErrUnsupported // (more than two channels' mappings)
		}
		gain = float32(math.Pow(10, float64(int16(binary.LittleEndian.Uint16(desc[16:])))/(20*256)))
	}
	if ch < 1 || ch > 2 {
		return nil, ErrUnsupported
	}
	d, err := newOpusDecoder(ch)
	if err != nil {
		return nil, ErrUnsupported
	}
	return &opusChunks{dec: d, re: d.Reset, ch: ch, gain: gain, pcm: make([]int16, 5760*ch)}, nil
}

func (o *opusChunks) Decode(b []byte) ([][]float32, error) {
	n, err := o.dec.Decode(b, o.pcm)
	if err != nil {
		return nil, err
	}
	x := make([]float32, n*o.ch)
	for i := range x {
		x[i] = float32(o.pcm[i]) / 32768 * o.gain
	}
	return planar(x, o.ch), nil
}
func (o *opusChunks) Rate() int     { return 48000 }
func (o *opusChunks) Channels() int { return o.ch }
func (o *opusChunks) Reset()        { o.re() }

type vorbisChunks struct{ d *vorbisDecoder }

func newVorbisChunks(desc []byte) (*vorbisChunks, error) {
	hs := unlace(desc, 1)
	if len(hs) != 3 {
		return nil, ErrCodec
	}
	d := &vorbisDecoder{}
	for _, h := range hs {
		if err := d.d.ReadHeader(h); err != nil {
			return nil, ErrCodec
		}
	}
	return &vorbisChunks{d}, nil
}

func (v *vorbisChunks) Decode(b []byte) ([][]float32, error) {
	x, err := v.d.d.Decode(b)
	if err != nil {
		return nil, err
	}
	return planar(x, v.d.d.Channels()), nil
}
func (v *vorbisChunks) Rate() int     { return v.d.d.SampleRate() }
func (v *vorbisChunks) Channels() int { return v.d.d.Channels() }
func (v *vorbisChunks) Reset()        { v.d.d.Clear() }

// flacChunks decodes FLAC frames: a stream of its description (its
// metadata), then the frames as they come.
type flacChunks struct {
	desc []byte
	in   *bytes.Buffer
	s    *flac.Stream
}

func newFLACChunks(desc []byte) (*flacChunks, error) {
	if len(desc) < 4 || string(desc[:4]) != "fLaC" {
		return nil, ErrCodec
	}
	f := &flacChunks{desc: desc}
	if err := f.open(); err != nil {
		return nil, ErrCodec
	}
	return f, nil
}

func (f *flacChunks) open() error {
	f.in = bytes.NewBuffer(append([]byte(nil), f.desc...))
	s, err := flac.New(f.in)
	if err != nil {
		return err
	}
	f.s = s
	return nil
}

func (f *flacChunks) Decode(b []byte) ([][]float32, error) {
	f.in.Write(b)
	fr, err := f.s.ParseNext()
	if err != nil {
		f.open() // (what's left of a bad frame's gone)
		return nil, err
	}
	bits := float64(int64(1) << (fr.BitsPerSample - 1))
	out := make([][]float32, len(fr.Subframes))
	for c, sf := range fr.Subframes {
		out[c] = make([]float32, len(sf.Samples))
		for i, v := range sf.Samples {
			out[c][i] = float32(float64(v) / bits)
		}
	}
	return out, nil
}
func (f *flacChunks) Rate() int     { return int(f.s.Info.SampleRate) }
func (f *flacChunks) Channels() int { return int(f.s.Info.NChannels) }
func (f *flacChunks) Reset()        { f.open() }

// mp3Chunks decodes MP3 frames: each with the two before it, for the
// bit reservoir and the overlap, keeping the last frame's samples.
type mp3Chunks struct {
	prev [][]byte
	rate int
}

func (m *mp3Chunks) Decode(b []byte) ([][]float32, error) {
	spf, rate := mp3FrameInfo(b)
	if spf == 0 {
		return nil, ErrCodec
	}
	m.rate = rate
	win := append(bytes.Join(m.prev, nil), b...)
	m.prev = append(m.prev, append([]byte(nil), b...))
	if len(m.prev) > 2 {
		m.prev = m.prev[1:]
	}
	d, err := mp3.NewDecoder(bytes.NewReader(win))
	if err != nil {
		return nil, err
	}
	pcm, err := io.ReadAll(d)
	if err != nil && len(pcm) == 0 {
		return nil, err
	}
	n := spf * 4 // (stereo, 16 bits)
	if len(pcm) > n {
		pcm = pcm[len(pcm)-n:]
	}
	x := make([]float32, len(pcm)/2)
	for i := range x {
		x[i] = float32(int16(binary.LittleEndian.Uint16(pcm[2*i:]))) / 32768
	}
	return planar(x, 2), nil
}

// mp3FrameInfo is an MP3 frame header's samples a frame and rate.
func mp3FrameInfo(b []byte) (spf, rate int) {
	if len(b) < 4 || b[0] != 0xff || b[1]&0xe0 != 0xe0 {
		return 0, 0
	}
	version := (b[1] >> 3) & 3 // 0: 2.5, 2: 2, 3: 1
	ri := (b[2] >> 2) & 3
	if version == 1 || ri == 3 {
		return 0, 0
	}
	rates := [3]int{44100, 48000, 32000}
	rate = rates[ri]
	spf = 1152
	switch version {
	case 2:
		rate /= 2
		spf = 576
	case 0:
		rate /= 4
		spf = 576
	}
	return spf, rate
}

func (m *mp3Chunks) Rate() int     { return m.rate }
func (m *mp3Chunks) Channels() int { return 2 } // (the decoder gives stereo)
func (m *mp3Chunks) Reset()        { m.prev = nil }

// aacChunks decodes AAC-LC: raw frames, given an AudioSpecificConfig;
// else ADTS frames.
type aacChunks struct {
	f    *aacFrames
	raw  bool
	rate int
	ch   int
	idx  uint8
}

func newAACChunks(rate, channels int, desc []byte) (*aacChunks, error) {
	a := &aacChunks{rate: rate, ch: channels}
	if len(desc) > 0 {
		if len(desc) < 2 {
			return nil, ErrCodec
		}
		obj := desc[0] >> 3
		idx := (desc[0]&7)<<1 | desc[1]>>7
		ch := int(desc[1]>>3) & 15
		if obj != 2 || idx >= 13 || ch < 1 || ch > 2 {
			return nil, ErrUnsupported // (HE-AAC and the like; a rate given outright)
		}
		a.raw, a.idx, a.ch, a.rate = true, idx, ch, aacRates[idx]
	}
	if err := a.open(); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *aacChunks) open() error {
	idx := a.idx
	if !a.raw {
		idx = aacRateIndex(a.rate)
	}
	f, err := newAACFrames(idx, max(a.ch, 1))
	if err != nil {
		return ErrUnsupported
	}
	a.f = f
	return nil
}

func (a *aacChunks) Decode(b []byte) ([][]float32, error) {
	var x []float32
	var err error
	if a.raw {
		x, err = a.f.raw(b)
	} else {
		var h adts.Header
		if len(b) < 7 || b[0] != 0xff || b[1]&0xf0 != 0xf0 {
			return nil, ErrCodec
		}
		h.SamplingFrequencyIndex = (b[2] >> 2) & 15
		h.ChannelConfiguration = (b[2]&1)<<2 | b[3]>>6
		if int(h.SamplingFrequencyIndex) < len(aacRates) {
			a.rate = aacRates[h.SamplingFrequencyIndex]
		}
		a.ch = int(h.ChannelConfiguration)
		x, err = a.f.adts(b)
	}
	if err != nil {
		return nil, err
	}
	return planar(x, max(a.ch, 1)), nil
}
func (a *aacChunks) Rate() int     { return a.rate }
func (a *aacChunks) Channels() int { return a.ch }
func (a *aacChunks) Reset()        { a.open() }

// pcmChunks is uncompressed sound: interleaved samples in a format
// (pcm-u8 and the rest; µ-law, A-law).
type pcmChunks struct {
	format string
	rate   int
	ch     int
}

func (p *pcmChunks) Decode(b []byte) ([][]float32, error) {
	var x []float32
	switch p.format {
	case "pcm-u8":
		for _, v := range b {
			x = append(x, (float32(v)-128)/128)
		}
	case "pcm-s16":
		for i := 0; i+1 < len(b); i += 2 {
			x = append(x, float32(int16(binary.LittleEndian.Uint16(b[i:])))/32768)
		}
	case "pcm-s24":
		for i := 0; i+2 < len(b); i += 3 {
			v := int32(b[i]) | int32(b[i+1])<<8 | int32(int8(b[i+2]))<<16
			x = append(x, float32(v)/8388608)
		}
	case "pcm-s32":
		for i := 0; i+3 < len(b); i += 4 {
			x = append(x, float32(float64(int32(binary.LittleEndian.Uint32(b[i:])))/2147483648))
		}
	case "pcm-f32":
		for i := 0; i+3 < len(b); i += 4 {
			x = append(x, math.Float32frombits(binary.LittleEndian.Uint32(b[i:])))
		}
	case "ulaw":
		for _, v := range b {
			x = append(x, float32(ulaw(v))/32768)
		}
	case "alaw":
		for _, v := range b {
			x = append(x, float32(alaw(v))/32768)
		}
	}
	return planar(x, p.ch), nil
}
func (p *pcmChunks) Rate() int     { return p.rate }
func (p *pcmChunks) Channels() int { return p.ch }
func (p *pcmChunks) Reset()        {}

// ulaw and alaw expand G.711's codes.
func ulaw(u byte) int16 {
	u = ^u
	t := (int(u&0x0f)<<3 + 0x84) << ((u & 0x70) >> 4)
	if u&0x80 != 0 {
		return int16(0x84 - t)
	}
	return int16(t - 0x84)
}

func alaw(a byte) int16 {
	a ^= 0x55
	t := int(a&0x0f) << 4
	seg := int(a&0x70) >> 4
	switch seg {
	case 0:
		t += 8
	case 1:
		t += 0x108
	default:
		t += 0x108
		t <<= seg - 1
	}
	if a&0x80 != 0 {
		return int16(t)
	}
	return int16(-t)
}
