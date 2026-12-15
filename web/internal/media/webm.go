package media

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
	"sort"

	"github.com/jfreymuth/oggvorbis/vorbis"
	"github.com/tphakala/go-opus/opus"
)

// WebM (Matroska's subset): EBML elements, each an ID and a size (both
// variable-length integers) then its data. A file is an EBML header and
// a Segment: Info (the time scale and duration), Tracks, Cues (where
// clusters start, by time) and Clusters of blocks (each a track's frame,
// at a time relative to its cluster's). The Segment, and live streams'
// clusters, may have an unknown size: they go on until an element that
// can't be in them.

const (
	idEBML         = 0x1A45DFA3
	idDocType      = 0x4282
	idSegment      = 0x18538067
	idSeekHead     = 0x114D9B74
	idSeek         = 0x4DBB
	idSeekID       = 0x53AB
	idSeekPos      = 0x53AC
	idInfo         = 0x1549A966
	idTimecodeSc   = 0x2AD7B1
	idDuration     = 0x4489
	idTracks       = 0x1654AE6B
	idTrackEntry   = 0xAE
	idTrackNumber  = 0xD7
	idTrackType    = 0x83
	idCodecID      = 0x86
	idCodecPriv    = 0x63A2
	idCodecDelay   = 0x56AA
	idLanguage     = 0x22B59C
	idLanguageBCP  = 0x22B59D
	idTrackName    = 0x536E
	idDefaultDur   = 0x23E383
	idBlockDur     = 0x9B
	idVideo        = 0xE0
	idPixelWidth   = 0xB0
	idPixelHeight  = 0xBA
	idAudio        = 0xE1
	idSamplingFreq = 0xB5
	idChannels     = 0x9F
	idCues         = 0x1C53BB6B
	idCuePoint     = 0xBB
	idCueTime      = 0xB3
	idCuePos       = 0xB7
	idCueCluster   = 0xF1
	idCluster      = 0x1F43B675
	idTimecode     = 0xE7
	idSimpleBlock  = 0xA3
	idBlockGroup   = 0xA0
	idBlock        = 0xA1
)

var errWebM = errors.New("media: bad WebM")

// ebmlHead reads the element header at off: its ID, its data's size (-1:
// unknown) and where its data starts.
func ebmlHead(r *Reader, off int64) (id uint32, size, data int64, err error) {
	var b [12]byte
	n, _ := r.ReadAt(b[:], off)
	if n < 2 {
		return 0, 0, 0, io.EOF
	}
	l := vintLen(b[0])
	if l == 0 || l > 4 || l >= n {
		return 0, 0, 0, errWebM
	}
	for i := 0; i < l; i++ {
		id = id<<8 | uint32(b[i])
	}
	sl := vintLen(b[l])
	if sl == 0 || l+sl > n {
		return 0, 0, 0, errWebM
	}
	v := int64(b[l]) & (0xff >> sl)
	all := v == int64(0xff>>sl)
	for i := 1; i < sl; i++ {
		v = v<<8 | int64(b[l+i])
		all = all && b[l+i] == 0xff
	}
	if all {
		v = -1
	}
	return id, v, off + int64(l+sl), nil
}

// vintLen is a variable-length integer's length, from its first byte.
func vintLen(b byte) int {
	for i := 0; i < 8; i++ {
		if b&(0x80>>i) != 0 {
			return i + 1
		}
	}
	return 0
}

// vint reads a variable-length integer (marker removed) from p.
func vint(p []byte) (v uint64, n int) {
	if len(p) == 0 {
		return 0, 0
	}
	l := vintLen(p[0])
	if l == 0 || l > len(p) {
		return 0, 0
	}
	v = uint64(p[0]) & (0xff >> l)
	for i := 1; i < l; i++ {
		v = v<<8 | uint64(p[i])
	}
	return v, l
}

func ebmlUint(p []byte) uint64 {
	var v uint64
	for _, c := range p {
		v = v<<8 | uint64(c)
	}
	return v
}

func ebmlFloat(p []byte) float64 {
	switch len(p) {
	case 4:
		return float64(math.Float32frombits(binary.BigEndian.Uint32(p)))
	case 8:
		return math.Float64frombits(binary.BigEndian.Uint64(p))
	}
	return 0
}

// ebmlChildren calls f with each element in [off, end) (a master
// element's data): its ID, data and data's offset. Children of unknown
// size end the walk.
func ebmlChildren(r *Reader, off, end int64, f func(id uint32, data []byte, at int64)) error {
	for off < end {
		id, size, data, err := ebmlHead(r, off)
		if err != nil {
			return err
		}
		if size < 0 || data+size > end {
			return errWebM
		}
		p := make([]byte, size)
		if size > 0 {
			if n, _ := r.ReadAt(p, data); int64(n) < size {
				return io.ErrUnexpectedEOF
			}
		}
		f(id, p, data)
		off = data + size
	}
	return nil
}

type webmTrack struct {
	num    uint64
	video  bool
	codec  string
	priv   []byte
	delay  float64 // seconds of the decoder's output to drop at the start (Opus's pre-skip)
	sbr    bool    // (AAC: its configuration says it's HE-AAC)
	defDur float64 // each frame's duration, if the track says (seconds)
	rate   float64
	ch     int
	w, h   int
	lang   string // its language (BCP 47; "": unknown)
	name   string
}

type webmCue struct {
	t   float64
	off int64
}

// webmFile is a WebM resource's structure: what's in its header, and
// its cues once read.
type webmFile struct {
	b        *Buffer
	seg      int64   // where the segment's data starts (positions count from it)
	segEnd   int64   // where it ends (the resource's end if its size is unknown)
	scale    float64 // nanoseconds a tick
	dur      float64
	tracks   []webmTrack
	clusters int64 // the first cluster
	cuesAt   int64 // where the cues are, from the seek head (0: not said)
	cues     []webmCue
	cuesRead bool
}

func openWebMFile(b *Buffer) (*webmFile, error) {
	r := b.NewReader()
	id, size, data, err := ebmlHead(r, 0)
	if err != nil || id != idEBML || size < 0 {
		return nil, ErrUnsupported
	}
	doc := ""
	ebmlChildren(r, data, data+size, func(id uint32, p []byte, _ int64) {
		if id == idDocType {
			doc = string(p)
		}
	})
	if doc != "webm" && doc != "matroska" {
		return nil, ErrUnsupported
	}
	id, size, seg, err := ebmlHead(r, data+size)
	if err != nil || id != idSegment {
		return nil, ErrUnsupported
	}
	f := &webmFile{b: b, seg: seg, segEnd: math.MaxInt64, scale: 1e6, dur: nan}
	if size >= 0 {
		f.segEnd = seg + size
	}
	for off := seg; off < f.segEnd; {
		id, size, data, err := ebmlHead(r, off)
		if err != nil {
			return nil, ErrUnsupported
		}
		if id == idCluster {
			f.clusters = off
			break
		}
		if size < 0 {
			return nil, ErrUnsupported
		}
		switch id {
		case idSeekHead:
			f.seekHead(r, data, data+size)
		case idInfo:
			f.info(r, data, data+size)
		case idTracks:
			f.readTracks(r, data, data+size)
		case idCues:
			f.readCues(r, data, data+size)
		}
		off = data + size
	}
	if f.clusters == 0 || len(f.tracks) == 0 {
		return nil, ErrUnsupported
	}
	return f, nil
}

func (f *webmFile) seekHead(r *Reader, off, end int64) {
	ebmlChildren(r, off, end, func(id uint32, p []byte, at int64) {
		if id != idSeek {
			return
		}
		var sid, pos uint64
		ebmlChildren(r, at, at+int64(len(p)), func(id uint32, p []byte, _ int64) {
			switch id {
			case idSeekID:
				sid = ebmlUint(p)
			case idSeekPos:
				pos = ebmlUint(p)
			}
		})
		if sid == idCues {
			f.cuesAt = f.seg + int64(pos)
		}
	})
}

func (f *webmFile) info(r *Reader, off, end int64) {
	var dur float64
	ebmlChildren(r, off, end, func(id uint32, p []byte, _ int64) {
		switch id {
		case idTimecodeSc:
			if v := ebmlUint(p); v > 0 {
				f.scale = float64(v)
			}
		case idDuration:
			dur = ebmlFloat(p)
		}
	})
	if dur > 0 {
		f.dur = dur * f.scale / 1e9
	}
}

func (f *webmFile) readTracks(r *Reader, off, end int64) {
	ebmlChildren(r, off, end, func(id uint32, p []byte, at int64) {
		if id != idTrackEntry {
			return
		}
		t := webmTrack{rate: 8000, ch: 1, lang: "eng"} // (Matroska's default language)
		typ := uint64(0)
		bcp := false
		ebmlChildren(r, at, at+int64(len(p)), func(id uint32, p []byte, at int64) {
			switch id {
			case idLanguage:
				if !bcp {
					t.lang = langTag(string(p))
				}
			case idLanguageBCP:
				t.lang, bcp = langTag(string(p)), true
			case idTrackName:
				t.name = string(p)
			case idTrackNumber:
				t.num = ebmlUint(p)
			case idTrackType:
				typ = ebmlUint(p)
			case idCodecID:
				t.codec = string(p)
			case idCodecPriv:
				t.priv = p
			case idCodecDelay:
				t.delay = float64(ebmlUint(p)) / 1e9
			case idDefaultDur:
				t.defDur = float64(ebmlUint(p)) / 1e9
			case idVideo:
				ebmlChildren(r, at, at+int64(len(p)), func(id uint32, p []byte, _ int64) {
					switch id {
					case idPixelWidth:
						t.w = int(ebmlUint(p))
					case idPixelHeight:
						t.h = int(ebmlUint(p))
					}
				})
			case idAudio:
				ebmlChildren(r, at, at+int64(len(p)), func(id uint32, p []byte, _ int64) {
					switch id {
					case idSamplingFreq:
						t.rate = ebmlFloat(p)
					case idChannels:
						t.ch = int(ebmlUint(p))
					}
				})
			}
		})
		if typ == 1 || typ == 2 {
			t.video = typ == 1
			f.tracks = append(f.tracks, t)
		}
	})
}

func (f *webmFile) readCues(r *Reader, off, end int64) {
	f.cuesRead = true
	ebmlChildren(r, off, end, func(id uint32, p []byte, at int64) {
		if id != idCuePoint {
			return
		}
		c := webmCue{off: -1}
		ebmlChildren(r, at, at+int64(len(p)), func(id uint32, p []byte, at int64) {
			switch id {
			case idCueTime:
				c.t = float64(ebmlUint(p)) * f.scale / 1e9
			case idCuePos:
				ebmlChildren(r, at, at+int64(len(p)), func(id uint32, p []byte, _ int64) {
					if id == idCueCluster && c.off < 0 {
						c.off = f.seg + int64(ebmlUint(p))
					}
				})
			}
		})
		if c.off >= 0 {
			f.cues = append(f.cues, c)
		}
	})
	sort.Slice(f.cues, func(i, j int) bool { return f.cues[i].t < f.cues[j].t })
}

// trackNum is the track of a kind numbered num (0: the first), or nil.
func (f *webmFile) trackNum(video bool, num uint64) *webmTrack {
	for i := range f.tracks {
		if f.tracks[i].video == video && (num == 0 || f.tracks[i].num == num) {
			return &f.tracks[i]
		}
	}
	return nil
}

// track is the first track of a kind (video, or not), or nil.
func (f *webmFile) track(video bool) *webmTrack {
	for i := range f.tracks {
		if f.tracks[i].video == video {
			return &f.tracks[i]
		}
	}
	return nil
}

// clusterFor is where to start reading to reach time t: the cluster the
// cues put at or before it, else the first.
func (f *webmFile) clusterFor(t float64) int64 {
	if !f.cuesRead && f.cuesAt > 0 {
		r := f.b.NewReader()
		if id, size, data, err := ebmlHead(r, f.cuesAt); err == nil && id == idCues && size >= 0 {
			f.readCues(r, data, data+size)
		}
		f.cuesRead = true
	}
	at := f.clusters
	for _, c := range f.cues {
		if c.t > t {
			break
		}
		at = c.off
	}
	return at
}

// webmPacket is a block's frame: its track, time (seconds), whether
// it's a key frame, and its data.
type webmPacket struct {
	track uint64
	t     float64 // its presentation time
	cts   float64 // how far that's after its decode time (MP4's B frames)
	key   bool
	data  []byte
}

// webmCursor reads blocks in order from a place. It walks the
// elements flat: a cluster's are read as they come after its header (so
// clusters of unknown size are read as any are), and what isn't a
// cluster's time or block is passed over.
type webmCursor struct {
	f      *webmFile
	r      *Reader
	off    int64
	ct     float64      // the cluster's time (ticks)
	queued []webmPacket // (a laced block's frames)
}

func (f *webmFile) cursor(at int64) *webmCursor {
	return &webmCursor{f: f, r: f.b.NewReader(), off: at}
}

func (c *webmCursor) seek(at int64) {
	c.off, c.queued = at, nil
}

// next is the next block's frame, or io.EOF.
func (c *webmCursor) next() (webmPacket, error) {
	for {
		if len(c.queued) > 0 {
			p := c.queued[0]
			c.queued = c.queued[1:]
			return p, nil
		}
		if c.off >= c.f.segEnd {
			return webmPacket{}, io.EOF
		}
		id, size, data, err := ebmlHead(c.r, c.off)
		if err != nil {
			return webmPacket{}, io.EOF // (the end, or what can't be read)
		}
		switch {
		case id == idCluster:
			c.ct = 0
			c.off = data // (into it)
			continue
		case size < 0:
			return webmPacket{}, errWebM
		}
		var p []byte
		if id == idTimecode || id == idSimpleBlock || id == idBlockGroup {
			p = make([]byte, size)
			if n, _ := c.r.ReadAt(p, data); int64(n) < size {
				return webmPacket{}, io.EOF
			}
		}
		c.off = data + size
		switch id {
		case idTimecode:
			c.ct = float64(ebmlUint(p)) // (ticks)
		case idSimpleBlock:
			c.block(p, true)
		case idBlockGroup:
			ebmlChildren(c.r, data, data+size, func(id uint32, b []byte, _ int64) {
				if id == idBlock {
					c.block(b, false)
				}
			})
		}
	}
}

// block queues a block's frames (one, or several laced).
func (c *webmCursor) block(p []byte, simple bool) {
	c.queued = append(c.queued, parseBlock(p, simple, c.ct, c.f.scale)...)
}

// parseBlock is a block's frames (one, or several laced), in a cluster
// at time ct (ticks of scale ns); a SimpleBlock's flags say if it's a key frame.
func parseBlock(p []byte, simple bool, ct, scale float64) []webmPacket {
	track, n := vint(p)
	if n == 0 || len(p) < n+3 {
		return nil
	}
	t := (ct + float64(int16(binary.BigEndian.Uint16(p[n:])))) * scale / 1e9 // (in ticks, of scale ns: exact where it can be)
	flags := p[n+2]
	key := simple && flags&0x80 != 0
	p = p[n+3:]
	var frames [][]byte
	switch (flags >> 1) & 3 {
	case 0:
		frames = [][]byte{p}
	default:
		frames = unlace(p, (flags>>1)&3)
	}
	var out []webmPacket
	for _, fr := range frames {
		out = append(out, webmPacket{track: track, t: t, key: key, data: fr})
	}
	return out
}

// unlace splits a laced block's frames (1 Xiph, 2 fixed, 3 EBML).
func unlace(p []byte, kind byte) [][]byte {
	if len(p) < 1 {
		return nil
	}
	count := int(p[0]) + 1
	p = p[1:]
	sizes := make([]int, count)
	switch kind {
	case 1:
		for i := 0; i < count-1; i++ {
			for len(p) > 0 {
				b := p[0]
				p = p[1:]
				sizes[i] += int(b)
				if b != 255 {
					break
				}
			}
		}
	case 2:
		for i := range sizes {
			sizes[i] = len(p) / count
		}
	case 3:
		v, n := vint(p)
		if n == 0 {
			return nil
		}
		p = p[n:]
		sizes[0] = int(v)
		for i := 1; i < count-1; i++ {
			v, n := vint(p)
			if n == 0 {
				return nil
			}
			p = p[n:]
			// (signed: the difference from the size before)
			sizes[i] = sizes[i-1] + int(int64(v)-(int64(1)<<(7*n-1)-1))
		}
	}
	if kind != 2 {
		used := 0
		for _, s := range sizes[:count-1] {
			used += s
		}
		sizes[count-1] = len(p) - used
	}
	var out [][]byte
	for _, s := range sizes {
		if s < 0 || s > len(p) {
			return out
		}
		out = append(out, p[:s])
		p = p[s:]
	}
	return out
}

// packetSource gives a track's frames in order: a WebM file's (its
// clusters, read as they come) or a MediaSource's (what's been appended).
type packetSource interface {
	// next is the track's next frame: io.EOF at the end, ErrStalled if
	// the wait for it was interrupted.
	next() (webmPacket, error)
	// seekTime goes to the key frame at or before t (or, in a file, the
	// cluster the cues put there).
	seekTime(t float64)
}

// ErrStalled is what reading a MediaSource's media gives when the wait
// for what comes next is interrupted (a seek, the player closing).
var ErrStalled = errors.New("media: stalled")

// fileTrack is a file's track's frames.
type fileTrack struct {
	f     *webmFile
	c     *webmCursor
	track uint64
}

func (s *fileTrack) next() (webmPacket, error) {
	for {
		p, err := s.c.next()
		if err != nil || p.track == s.track {
			return p, err
		}
	}
}

func (s *fileTrack) seekTime(t float64) { s.c.seek(s.f.clusterFor(max(0, t))) }

// webmAudio is a WebM's sound: Opus or Vorbis.
type webmAudio struct {
	tr     *webmTrack
	src    packetSource
	dur    func() float64
	ch     int
	rate   int
	decode func(pkt []byte) ([]float32, error) // interleaved
	reset  func()
	want   float64 // drop what's before this time (seconds)
	pos    float64 // the time of the next sample (seconds)
	end    float64 // (the duration, if known: what's after is dropped)
	video  bool
	blocks
}

func openWebM(b *Buffer) (Stream, error) {
	f, err := openWebMFile(b)
	if err != nil {
		return nil, err
	}
	return openWebMTrack(f, 0)
}

// openWebMTrack decodes a WebM's sound track numbered num (0: the first).
func openWebMTrack(f *webmFile, num uint64) (Stream, error) {
	hasVideo := f.track(true) != nil
	tr := f.trackNum(false, num)
	if tr == nil {
		if hasVideo {
			return newVideoClock(f), nil
		}
		return nil, ErrUnsupported
	}
	s, err := newWebMAudio(tr, &fileTrack{f: f, c: f.cursor(f.clusters), track: tr.num}, func() float64 { return f.dur })
	if err != nil {
		return nil, err
	}
	s.end, s.video = f.dur, hasVideo
	return s, nil
}

// newWebMAudio decodes a sound track's frames.
func newWebMAudio(tr *webmTrack, src packetSource, dur func() float64) (*webmAudio, error) {
	s := &webmAudio{tr: tr, src: src, dur: dur, ch: tr.ch, rate: int(tr.rate), end: nan}
	switch tr.codec {
	case "A_OPUS":
		if err := s.opus(); err != nil {
			return nil, err
		}
	case "A_VORBIS":
		if err := s.vorbis(); err != nil {
			return nil, err
		}
	case "A_AAC":
		if err := s.aac(); err != nil {
			return nil, err
		}
	case "A_FLAC":
		if err := s.flac(); err != nil {
			return nil, err
		}
	default:
		return nil, ErrUnsupported
	}
	if s.ch < 1 || s.rate <= 0 {
		return nil, ErrUnsupported
	}
	return s, nil
}

func (s *webmAudio) hasVideo() bool { return s.video }

func (s *webmAudio) Rate() int         { return s.rate }
func (s *webmAudio) Channels() int     { return s.ch }
func (s *webmAudio) Duration() float64 { return s.dur() }

func (s *webmAudio) Read(p []float32) (int, error) {
	return s.read(p, s.ch, func() ([]float32, error) {
		for {
			pkt, err := s.src.next()
			if err == ErrStalled {
				return nil, err
			}
			if err != nil {
				return nil, io.EOF
			}
			out, err := s.decode(pkt.data)
			if err != nil {
				out = nil
			}
			// The first sample's time; what's before the place wanted (the
			// start's pre-skip, a seek's run-up) is dropped, and what's
			// past the end. A gap before it (in the times of the frames, or
			// frames that decode to nothing) is silence.
			t0 := pkt.t - s.tr.delay
			if gap := t0 - s.pos; gap > 0.002 && gap < 10 {
				sil := make([]float32, int(math.Round(gap*float64(s.rate)))*s.ch)
				out = append(sil, out...)
				t0 = s.pos
			}
			if len(out) == 0 {
				continue
			}
			s.pos = t0 + float64(len(out)/s.ch)/float64(s.rate)
			if d := int(math.Round((s.want - t0) * float64(s.rate))); d > 0 {
				out = out[min(len(out), d*s.ch):]
			}
			if !math.IsNaN(s.end) {
				if left := int(math.Round((s.end - max(t0, s.want)) * float64(s.rate))); left*s.ch < len(out) {
					out = out[:max(0, left)*s.ch]
					if len(out) == 0 {
						return nil, io.EOF
					}
				}
			}
			return out, nil
		}
	})
}

func (s *webmAudio) Seek(t float64) error {
	t = max(0, t)
	s.src.seekTime(t + s.tr.delay - 0.08) // (80ms before: Opus's pre-roll)
	s.reset()
	s.blocks.reset(0)
	s.want = t
	s.pos = t
	return nil
}

// aac decodes AAC (MP4's, in MSE: the track says its core's rate and
// channels; Matroska's, its configuration in CodecPrivate). What it
// decodes to must be known before it's decoded: it's taken for HE-AAC if
// it may be.
func (s *webmAudio) aac() error {
	rate, ch, sbr := s.rate, s.ch, s.tr.sbr
	if c, ok := parseASC(s.tr.priv); ok {
		rate, ch, sbr = c.rate, c.ch, c.sbr
	}
	if ch < 1 || ch > 2 || rate <= 0 {
		return ErrUnsupported
	}
	outRate, outCh, assume := aacAssumed(rate, ch, sbr)
	f, err := newAACFrames(aacRateIndex(rate), ch, assume)
	if err != nil {
		return ErrUnsupported
	}
	s.rate, s.ch = outRate, outCh
	s.decode = f.raw
	s.reset = func() {
		if g, err := f.again(); err == nil {
			f = g
			s.decode = f.raw
		}
	}
	return nil
}

func (s *webmAudio) flac() error {
	rate, ch, ok := flacInfo(s.tr.priv)
	if !ok {
		return ErrUnsupported
	}
	s.rate, s.ch = rate, ch
	mk := func() (audioFrames, error) {
		d, err := NewChunkAudioDecoder("flac", rate, ch, s.tr.priv)
		if err != nil {
			return nil, err
		}
		return &chunkFrames{d}, nil
	}
	f, err := mk()
	if err != nil {
		return ErrUnsupported
	}
	s.decode = f.raw
	s.reset = func() {
		if g, err := mk(); err == nil {
			s.decode = g.raw
		}
	}
	return nil
}

func (s *webmAudio) opus() error {
	h := s.tr.priv
	if len(h) < 19 || string(h[:8]) != "OpusHead" || h[18] != 0 || h[9] < 1 || h[9] > 2 {
		return ErrUnsupported
	}
	s.ch, s.rate = int(h[9]), 48000
	if s.tr.delay == 0 {
		s.tr.delay = float64(binary.LittleEndian.Uint16(h[10:])) / 48000
	}
	gain := float32(math.Pow(10, float64(int16(binary.LittleEndian.Uint16(h[16:])))/(20*256)))
	dec, err := newOpusDecoder(s.ch)
	if err != nil {
		return ErrUnsupported
	}
	pcm := make([]int16, 5760*s.ch)
	s.decode = func(pkt []byte) ([]float32, error) {
		n, err := dec.Decode(pkt, pcm)
		if err != nil {
			return nil, err
		}
		out := make([]float32, n*s.ch)
		for i := range out {
			out[i] = float32(pcm[i]) / 32768 * gain
		}
		return out, nil
	}
	s.reset = dec.Reset
	return nil
}

func (s *webmAudio) vorbis() error {
	// Its three headers, Xiph-laced.
	hs := unlace(s.tr.priv, 1)
	if len(hs) != 3 {
		return ErrUnsupported
	}
	dec := &vorbisDecoder{}
	for _, h := range hs {
		if err := dec.d.ReadHeader(h); err != nil {
			return ErrUnsupported
		}
	}
	s.ch, s.rate = dec.d.Channels(), dec.d.SampleRate()
	s.decode = func(pkt []byte) ([]float32, error) { return dec.d.Decode(pkt) }
	s.reset = dec.d.Clear
	return nil
}

func newOpusDecoder(ch int) (*opus.Decoder, error) { return opus.NewDecoder(48000, ch) }

type vorbisDecoder struct{ d vorbis.Decoder }
