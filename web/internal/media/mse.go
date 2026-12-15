package media

// Media Source Extensions: a MediaSource's media is what script appends
// to its SourceBuffers, WebM's byte stream (an initialization segment, the
// EBML header, segment and tracks; then media segments, clusters), parsed
// as it comes into each track's coded frames, in time order. The player
// reads a track's frames from where it's playing, in order, and stalls
// (ErrStalled) where there's nothing yet: past the end of what's been
// appended, or at a gap.

import (
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Source is a MediaSource's media.
type Source struct {
	mu    sync.Mutex
	cond  *sync.Cond
	ver   int // (changes with each change, for Wait)
	bufs  []*SourceBuffer
	dur   float64
	ended bool
}

// NewSource is a MediaSource's media: none yet.
func NewSource() *Source {
	s := &Source{dur: math.NaN()}
	s.cond = sync.NewCond(&s.mu)
	return s
}

func (s *Source) changed() { s.ver++; s.cond.Broadcast() }

// Version changes with each change to the source (what's appended,
// removed, its duration, its end) and with Interrupt.
func (s *Source) Version() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ver
}

// Wait waits for the version to be other than ver.
func (s *Source) Wait(ver int) {
	s.mu.Lock()
	for s.ver == ver {
		s.cond.Wait()
	}
	s.mu.Unlock()
}

// Interrupt wakes what's waiting.
func (s *Source) Interrupt() {
	s.mu.Lock()
	s.changed()
	s.mu.Unlock()
}

func (s *Source) Duration() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dur
}

func (s *Source) SetDuration(d float64) {
	s.mu.Lock()
	s.dur = d
	s.changed()
	s.mu.Unlock()
}

// SetEnded says whether the stream's ended (endOfStream()): what's
// appended is all there is.
func (s *Source) SetEnded(e bool) {
	s.mu.Lock()
	s.ended = e
	s.changed()
	s.mu.Unlock()
}

// Ready is whether each SourceBuffer (and there's one) has had its
// initialization segment.
func (s *Source) Ready() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range s.bufs {
		if !b.inited {
			return false
		}
	}
	return len(s.bufs) > 0
}

// AddBuffer is a new SourceBuffer for media of the MIME type mime
// (ErrUnsupported if it's not something this plays).
func (s *Source) AddBuffer(mime string) (*SourceBuffer, error) {
	if !SourceSupports(mime) {
		return nil, ErrUnsupported
	}
	b := &SourceBuffer{src: s, scale: 1e6, WinEnd: math.Inf(1), groupStart: math.NaN(), infoDur: math.NaN(), mp4: isMP4Type(mime)}
	b.mp4s.moofAt = -1
	s.mu.Lock()
	s.bufs = append(s.bufs, b)
	s.changed()
	s.mu.Unlock()
	return b, nil
}

// RemoveBuffer takes b out of the source.
func (s *Source) RemoveBuffer(b *SourceBuffer) {
	s.mu.Lock()
	for i, x := range s.bufs {
		if x == b {
			s.bufs = append(s.bufs[:i:i], s.bufs[i+1:]...)
		}
	}
	b.removed = true
	s.changed()
	s.mu.Unlock()
}

// SourceSupports is MediaSource.isTypeSupported: WebM or MP4, of what
// this decodes.
func SourceSupports(mime string) bool {
	base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(mime)), ";")
	base = strings.TrimSpace(base)
	switch base {
	case "audio/webm", "video/webm", "audio/mp4", "video/mp4":
		// (an AAC without its object type isn't a codec MSE takes)
		return CanPlay(mime) != "" && !strings.Contains(strings.ToLower(mime), `"mp4a.40"`)
	}
	return false
}

// ChangeType changes the byte stream's type (changeType()): what's
// appended next is parsed as that, from an initialization segment.
func (b *SourceBuffer) ChangeType(mime string) {
	b.src.mu.Lock()
	b.reset()
	if m := isMP4Type(mime); m != b.mp4 {
		b.mp4, b.gotHeader = m, false
	}
	b.src.mu.Unlock()
}

// Buffered is the ranges buffered in every SourceBuffer (each [start,
// end), in seconds); once the stream's ended, each's last range goes on
// to the end of what any has.
func (s *Source) Buffered() [][2]float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.bufs) == 0 {
		return nil
	}
	var all [][][2]float64
	high := 0.0
	for _, b := range s.bufs {
		r := b.buffered()
		if len(r) > 0 {
			high = max(high, r[len(r)-1][1])
		}
		all = append(all, r)
	}
	if high == 0 {
		return nil
	}
	out := [][2]float64{{0, high}}
	for _, r := range all {
		if s.ended && len(r) > 0 {
			r = append(r[:len(r)-1:len(r)-1], [2]float64{r[len(r)-1][0], high})
		}
		out = intersect(out, r)
	}
	return out
}

// HighestEnd is the end of what's buffered furthest on, of any
// SourceBuffer.
func (s *Source) HighestEnd() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	high := 0.0
	for _, b := range s.bufs {
		for _, t := range b.tracks {
			for i := max(0, len(t.frames)-32); i < len(t.frames); i++ { // (the last few in decode order)
				high = max(high, us(t.frames[i].end()))
			}
		}
	}
	return high
}

// VideoSize is the size the first video track's initialization segment
// says (0×0: none).
func (s *Source) VideoSize() (w, h int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range s.bufs {
		for _, t := range b.tracks {
			if t.tr.video {
				return t.tr.w, t.tr.h
			}
		}
	}
	return 0, 0
}

// HighestStart is the time of the last frame buffered, of any
// SourceBuffer's.
func (s *Source) HighestStart() float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	high := 0.0
	for _, b := range s.bufs {
		for _, t := range b.tracks {
			for i := max(0, len(t.frames)-32); i < len(t.frames); i++ {
				high = max(high, us(t.frames[i].t))
			}
		}
	}
	return high
}

// intersect is the ranges in both a and b.
func intersect(a, b [][2]float64) [][2]float64 {
	var out [][2]float64
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		lo, hi := max(a[i][0], b[j][0]), min(a[i][1], b[j][1])
		if lo < hi {
			out = append(out, [2]float64{lo, hi})
		}
		if a[i][1] < b[j][1] {
			i++
		} else {
			j++
		}
	}
	return out
}

// SourceBuffer is a SourceBuffer's media: its tracks' coded frames.
type SourceBuffer struct {
	src *Source
	// (src.mu guards the rest)

	// The byte stream's parse: what's come and not been parsed yet, and
	// where in the stream it is.
	in        []byte
	infoDur   float64 // (the Info's duration, for the Tracks after it)
	skip      int64   // bytes yet to come of an element passed over
	gotHeader bool    // the EBML header's come
	inited    bool    // an initialization segment's come
	scale     float64
	inCluster bool
	left      int64   // what's left of the cluster (-1: its size is unknown)
	ct        float64 // the cluster's time (ticks)

	tracks []*sbTrack
	ready  []readyFrame

	// What script sets (timestampOffset, appendWindowStart and
	// appendWindowEnd, mode "sequence").
	Offset           float64
	WinStart, WinEnd float64
	Sequence         bool

	mp4  bool  // the byte stream's MP4's (else WebM's)
	mp4s mp4SB // (its parse)

	groupStart float64 // (sequence mode: where the next coded frame group goes; NaN: unset)
	groupEnd   float64
	seq        uint64
	removed    bool
}

// sbTrack is a track's coded frames, in time order.
type sbTrack struct {
	tr      *webmTrack
	frames  []sbFrame
	pending []webmPacket // (frames whose duration the next frame gives)
	maxDur  float64      // the longest frame duration, and gap between frames, seen (the fudge for gaps)
	lastGap float64      // the last time between frames

	lastDTS, lastDur float64 // NaN: unset
	highest          float64 // the highest frame end (NaN: unset)
	needKey          bool
}

type sbFrame struct {
	t, dur float64
	cts    float64 // (its decode time is t - cts)
	key    bool
	data   []byte
	seq    uint64
}

func (f *sbFrame) end() float64 { return f.t + f.dur }
func (f *sbFrame) dts() float64 { return f.t - f.cts }

// InitResult is what an append's initialization segment said.
type InitResult struct {
	Got      bool    // an initialization segment was parsed
	First    bool    // (and it was this buffer's first)
	Duration float64 // its duration (NaN: none)
	Audio    int     // its tracks
	Video    int
}

// Append parses data appended to the byte stream: frames, for the tracks
// buffered, and the initialization segment, if one came (an error: what
// came isn't a byte stream this can play, or doesn't follow from what
// came before).
func (b *SourceBuffer) Append(data []byte) (InitResult, error) {
	s := b.src
	s.mu.Lock()
	defer s.mu.Unlock()
	b.in = append(b.in, data...)
	res, err := b.parse()
	b.drain()
	if res.Got && math.IsNaN(s.dur) {
		// (the duration's the first initialization segment's, if it
		// says, else it's not known: a live stream's)
		s.dur = res.Duration
		if math.IsNaN(s.dur) {
			s.dur = math.Inf(1)
		}
	}
	s.changed()
	return res, err
}

// Abort resets the parse (abort()): what's come of an incomplete
// element is dropped, and a new coded frame group starts.
func (b *SourceBuffer) Abort() {
	s := b.src
	s.mu.Lock()
	b.reset()
	s.mu.Unlock()
}

// ResetParser is the reset parser state algorithm (abort(), and an
// append's error).
func (b *SourceBuffer) reset() {
	b.flush()
	b.in, b.skip, b.inCluster = nil, 0, false
	b.mp4s.moofAt, b.mp4s.samples = -1, nil
	for _, t := range b.tracks {
		t.lastDTS, t.lastDur, t.highest, t.needKey = math.NaN(), math.NaN(), math.NaN(), true
	}
	if b.Sequence {
		b.groupStart = b.groupEnd
	}
}

// Set sets what script sets, under the source's lock.
func (b *SourceBuffer) Set(f func(b *SourceBuffer)) {
	b.src.mu.Lock()
	f(b)
	if !b.Sequence {
		b.groupStart = math.NaN()
	}
	b.src.mu.Unlock()
}

// Get reads what script sets (timestampOffset moves on in sequence
// mode), under the source's lock.
func (b *SourceBuffer) Get(f func(b *SourceBuffer)) {
	b.src.mu.Lock()
	f(b)
	b.src.mu.Unlock()
}

// SetSequence sets the mode: in sequence mode, coded frame groups go one
// after another whatever their times (from timestampOffset).
func (b *SourceBuffer) SetSequence(on bool) {
	b.src.mu.Lock()
	b.Sequence = on
	if on {
		b.groupStart = b.groupEnd
	}
	b.src.mu.Unlock()
}

// InCluster is whether the parse is in a media segment (under the
// source's lock: Get).
func (b *SourceBuffer) InCluster() bool { return b.inCluster }

// Buffered is what's buffered: the ranges each of its tracks has.
func (b *SourceBuffer) Buffered() [][2]float64 {
	b.src.mu.Lock()
	defer b.src.mu.Unlock()
	return b.buffered()
}

func (b *SourceBuffer) buffered() [][2]float64 {
	var out [][2]float64
	high := 0.0
	if b.src.ended {
		for _, t := range b.tracks {
			if r := t.ranges(); len(r) > 0 {
				high = max(high, r[len(r)-1][1])
			}
		}
	}
	for i, t := range b.tracks {
		r := t.ranges()
		if n := len(r); n > 0 && high > 0 {
			// (once the stream's ended, each track's last range goes on
			// to the end of the furthest)
			r[n-1][1] = high
		}
		if i == 0 {
			out = r
		} else {
			out = intersect(out, r)
		}
	}
	return out
}

// us rounds a time to a microsecond (as browsers keep them).
func us(t float64) float64 { return math.Round(t*1e6) / 1e6 }

// ranges is the track's buffered ranges: its frames, run together where
// what's between is less than a frame or two.
func (t *sbTrack) ranges() [][2]float64 {
	var out [][2]float64
	fudge := 2 * t.maxDur
	fs := make([][2]float64, len(t.frames))
	sorted := true
	for i := range t.frames {
		fs[i] = [2]float64{t.frames[i].t, t.frames[i].end()}
		sorted = sorted && (i == 0 || fs[i][0] >= fs[i-1][0])
	}
	if !sorted { // (B frames: decode order isn't presentation order)
		sort.Slice(fs, func(i, j int) bool { return fs[i][0] < fs[j][0] })
	}
	for _, f := range fs {
		if n := len(out); n > 0 && f[0] <= out[n-1][1]+fudge {
			out[n-1][1] = max(out[n-1][1], f[1])
			continue
		}
		out = append(out, f)
	}
	for i := range out {
		out[i] = [2]float64{us(out[i][0]), us(out[i][1])}
	}
	return out
}

// Remove removes the frames from start to end (remove()): each track's
// with times from start up to its next key frame at or after end.
func (b *SourceBuffer) Remove(start, end float64) {
	s := b.src
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, t := range b.tracks {
		// In decode order: from the first frame shown at or after start,
		// to the first key frame shown at or after end (what's between
		// goes, frames shown before start that depend on what goes too).
		from := -1
		for i := range t.frames {
			if t.frames[i].t >= start {
				from = i
				break
			}
		}
		if from < 0 {
			continue
		}
		upTo := len(t.frames)
		for i := from; i < len(t.frames); i++ {
			if f := &t.frames[i]; f.key && f.t >= end {
				upTo = i
				break
			}
		}
		to := math.Inf(1)
		if upTo < len(t.frames) {
			to = t.frames[upTo].t
		}
		kept := append(t.frames[:from], t.frames[upTo:]...)
		clear(t.frames[len(kept):])
		t.frames = kept
		if len(t.frames) == 0 || t.highest > start && t.highest <= to {
			t.highest = math.NaN()
			for i := range t.frames {
				if e := t.frames[i].end(); math.IsNaN(t.highest) || e > t.highest {
					t.highest = e
				}
			}
		}
	}
	s.changed()
}

func removeFrames(fs []sbFrame, drop func(f *sbFrame) bool) []sbFrame {
	out := fs[:0]
	for i := range fs {
		if !drop(&fs[i]) {
			out = append(out, fs[i])
		}
	}
	clear(fs[len(out):])
	return out
}

// The byte stream's level 1 elements (a segment's children), and those
// that may be anywhere.
func level1(id uint32) bool {
	switch id {
	case idInfo, idTracks, idCluster, idCues, idSeekHead, 0x1254C367 /* Tags */, 0x1043A770 /* Chapters */, 0x1941A469 /* Attachments */ :
		return true
	}
	return false
}

const (
	idVoid          = 0xEC
	idCRC           = 0xBF
	idBlockRef      = 0xFB
	maxElementBytes = 64 << 20
)

// parse parses what's come: as many whole elements as there are (a
// segment and a cluster are entered: what's in them is parsed as it
// comes).
func (b *SourceBuffer) parse() (InitResult, error) {
	if b.mp4 {
		return b.parseMP4()
	}
	res := InitResult{Duration: math.NaN()}
	for {
		if b.skip > 0 {
			n := min(b.skip, int64(len(b.in)))
			b.in, b.skip = b.in[n:], b.skip-n
			b.used(n)
			if b.skip > 0 {
				return res, nil
			}
		}
		if len(b.in) == 0 {
			return res, nil
		}
		p := b.in
		l := vintLen(p[0])
		if l == 0 || l > 4 {
			return res, errWebM
		}
		if len(p) < l+1 {
			return res, nil
		}
		var id uint32
		for i := 0; i < l; i++ {
			id = id<<8 | uint32(p[i])
		}
		sl := vintLen(p[l])
		if sl == 0 {
			return res, errWebM
		}
		if len(p) < l+sl {
			return res, nil
		}
		size := int64(p[l]) & (0xff >> sl)
		all := size == int64(0xff>>sl)
		for i := 1; i < sl; i++ {
			size = size<<8 | int64(p[l+i])
			all = all && p[l+i] == 0xff
		}
		if all {
			size = -1
		}
		hdr := int64(l + sl)
		whole := func() ([]byte, bool) {
			if size < 0 || size > maxElementBytes {
				return nil, false
			}
			if int64(len(p)) < hdr+size {
				return nil, true
			}
			return p[hdr : hdr+size], true
		}
		consume := func(n int64) {
			b.in = b.in[n:]
			b.used(n)
		}
		if !b.gotHeader {
			if id != idEBML {
				return res, errWebM
			}
			d, ok := whole()
			if !ok {
				return res, errWebM
			}
			if d == nil {
				return res, nil
			}
			doc := ""
			parseChildren(d, func(id uint32, c []byte) {
				if id == idDocType {
					doc = string(c)
				}
			})
			if doc != "webm" && doc != "matroska" {
				return res, errWebM
			}
			b.gotHeader = true
			b.in = b.in[hdr+size:]
			continue
		}
		if b.inCluster && b.left >= 0 && (level1(id) || id == idEBML || id == idSegment || size < 0 || hdr+size > b.left) {
			return res, errWebM // (what doesn't fit in the cluster it's in)
		}
		if level1(id) && b.inCluster {
			b.endCluster()
		}
		switch {
		case id == idEBML:
			b.gotHeader = false // (a new stream: its header's parsed again)
			continue
		case id == idSegment:
			b.in = b.in[hdr:]
			b.inCluster = false
			continue
		case id == idCluster:
			if !b.inited {
				return res, errWebM
			}
			consume(hdr)
			b.inCluster, b.left, b.ct = true, size, 0
			if size == 0 {
				b.endCluster()
			}
			continue
		case id == idInfo || id == idTracks:
			d, ok := whole()
			if !ok {
				return res, errWebM
			}
			if d == nil {
				return res, nil
			}
			if id == idInfo {
				b.info(d, &res)
			} else if err := b.initSegment(d, &res); err != nil {
				return res, err
			}
			b.in = b.in[hdr+size:]
			continue
		case b.inCluster && (id == idTimecode || id == idSimpleBlock || id == idBlockGroup):
			d, ok := whole()
			if !ok {
				return res, errWebM
			}
			if d == nil {
				return res, nil
			}
			switch id {
			case idTimecode:
				b.ct = float64(ebmlUint(d)) // (ticks)
			case idSimpleBlock:
				if err := b.frames(parseBlock(d, true, b.ct, b.scale), math.NaN()); err != nil {
					return res, err
				}
			case idBlockGroup:
				var blk []byte
				dur, ref := math.NaN(), false
				parseChildren(d, func(id uint32, c []byte) {
					switch id {
					case idBlock:
						blk = c
					case idBlockDur:
						dur = float64(ebmlUint(c)) * b.scale / 1e9
					case idBlockRef:
						ref = true
					}
				})
				if blk != nil {
					pkts := parseBlock(blk, false, b.ct, b.scale)
					for i := range pkts {
						pkts[i].key = !ref
					}
					if err := b.frames(pkts, dur); err != nil {
						return res, err
					}
				}
			}
			consume(hdr + size)
			continue
		}
		// Anything else is passed over as it comes (what's of unknown
		// size can't be).
		if size < 0 {
			return res, errWebM
		}
		consume(hdr)
		b.skip = size
	}
}

// used counts n bytes of the cluster parsed; its end flushes its last
// frames.
func (b *SourceBuffer) used(n int64) {
	if !b.inCluster || b.left < 0 {
		return
	}
	b.left -= n
	if b.left <= 0 {
		b.endCluster()
	}
}

func (b *SourceBuffer) endCluster() {
	b.inCluster = false
	b.flush()
}

// parseChildren calls f with each element in p (a master element's data).
func parseChildren(p []byte, f func(id uint32, data []byte)) {
	for len(p) > 0 {
		l := vintLen(p[0])
		if l == 0 || l > 4 || len(p) < l+1 {
			return
		}
		var id uint32
		for i := 0; i < l; i++ {
			id = id<<8 | uint32(p[i])
		}
		size, sl := vint(p[l:])
		if sl == 0 || uint64(len(p)-l-sl) < size {
			return
		}
		f(id, p[l+sl:l+sl+int(size)])
		p = p[l+sl+int(size):]
	}
}

// asFile is p (an element's data) as a webmFile's buffer, so its parsers
// read it.
func asFile(p []byte, scale float64) (*webmFile, *Reader) {
	buf := NewBuffer()
	buf.Write(p)
	buf.Finish(nil)
	return &webmFile{b: buf, scale: scale, dur: math.NaN()}, buf.NewReader()
}

func (b *SourceBuffer) info(d []byte, res *InitResult) {
	f, r := asFile(d, 1e6)
	f.info(r, 0, int64(len(d)))
	b.scale = f.scale
	b.infoDur = f.dur
}

// initSegment takes an initialization segment's tracks: the buffer's
// tracks the first time; after, they must be the same tracks.
func (b *SourceBuffer) initSegment(d []byte, res *InitResult) error {
	f, r := asFile(d, b.scale)
	f.readTracks(r, 0, int64(len(d)))
	if len(f.tracks) == 0 {
		return errWebM
	}
	for _, t := range f.tracks {
		if t.video && t.codec != "V_VP8" && t.codec != "V_VP9" && t.codec != "V_AV1" || !t.video && t.codec != "A_OPUS" && t.codec != "A_VORBIS" && t.codec != "A_FLAC" {
			return ErrUnsupported
		}
	}
	return b.takeTracks(f.tracks, res)
}

// takeTracks takes an initialization segment's tracks: the buffer's
// tracks the first time; after, they must be the same tracks.
func (b *SourceBuffer) takeTracks(tracks []webmTrack, res *InitResult) error {
	for _, t := range tracks {
		if t.video {
			res.Video++
		} else {
			res.Audio++
		}
	}
	res.Got = true
	if !b.mp4 {
		res.Duration = b.infoDur
	}
	if !b.inited {
		res.First = true
		b.inited = true
		for i := range tracks {
			b.tracks = append(b.tracks, &sbTrack{tr: &tracks[i], lastDTS: math.NaN(), lastDur: math.NaN(), highest: math.NaN(), needKey: true})
		}
		return nil
	}
	if len(tracks) != len(b.tracks) {
		return errWebM
	}
	for i := range tracks {
		old := b.tracks[i]
		if old.tr.video != tracks[i].video {
			return errWebM
		}
		// (the same track, maybe at another size or rate, or in another
		// codec: the frames after are decoded by what it says now)
		old.tr = &tracks[i]
	}
	for _, t := range b.tracks {
		t.needKey = true
	}
	return nil
}

func (b *SourceBuffer) track(num uint64) *sbTrack {
	for _, t := range b.tracks {
		if t.tr.num == num {
			return t
		}
	}
	return nil
}

// frames takes a block's frames: each waits for the next of its track to
// say how long it is (unless the block or track says).
func (b *SourceBuffer) frames(pkts []webmPacket, blockDur float64) error {
	if len(pkts) == 0 {
		return errWebM
	}
	for i, pkt := range pkts {
		t := b.track(pkt.track)
		if t == nil {
			return errWebM // (a track the initialization segment didn't say)
		}
		if t.tr.defDur > 0 && len(pkts) > 1 {
			pkt.t += float64(i) * t.tr.defDur
		}
		// (a block's duration is its own, if it says; else the time to
		// the next of its track, as browsers have it: not the track's
		// default)
		dur := 0.0
		if !math.IsNaN(blockDur) && blockDur > 0 {
			dur = blockDur / float64(len(pkts))
		}
		// The one waiting gets its duration from this one.
		for _, w := range t.pending {
			d := pkt.t - w.t
			if d <= 0 {
				d = t.estimate()
			} else {
				t.lastGap = d
			}
			b.ready = append(b.ready, readyFrame{t, w, d})
		}
		t.pending = t.pending[:0]
		if dur > 0 {
			b.ready = append(b.ready, readyFrame{t, pkt, dur})
		} else {
			t.pending = append(t.pending, pkt)
		}
	}
	return nil
}

// estimate is a frame's duration that nothing says (the last of a
// cluster's): a video frame's is the longest seen, a sound frame's the
// last; else the track's default, or a typical one.
func (t *sbTrack) estimate() float64 {
	if t.tr.video && t.maxDur > 0 {
		return t.maxDur
	}
	if !t.tr.video && t.lastGap > 0 {
		return t.lastGap
	}
	if t.tr.defDur > 0 {
		return t.tr.defDur
	}
	if t.tr.video {
		return 1.0 / 30
	}
	return 0.02
}

// flush processes the frames waiting for a duration (the cluster's
// ended).
func (b *SourceBuffer) flush() {
	for _, t := range b.tracks {
		for _, w := range t.pending {
			b.ready = append(b.ready, readyFrame{t, w, t.estimate()})
		}
		t.pending = t.pending[:0]
	}
	b.drain()
}

// readyFrame is a frame whose duration's known, to be processed.
type readyFrame struct {
	t   *sbTrack
	pkt webmPacket
	dur float64
}

// drain processes the frames ready, in time order across the tracks (as
// a coded frame group starts at the earliest of any).
func (b *SourceBuffer) drain() {
	sort.SliceStable(b.ready, func(i, j int) bool {
		return b.ready[i].pkt.t-b.ready[i].pkt.cts < b.ready[j].pkt.t-b.ready[j].pkt.cts
	})
	for _, f := range b.ready {
		b.process(f.t, f.pkt, f.dur)
	}
	// (what's appended past the duration makes it longer)
	if s := b.src; len(b.ready) > 0 && !math.IsNaN(s.dur) && !math.IsNaN(b.groupEnd) && us(b.groupEnd) > s.dur {
		s.dur = us(b.groupEnd)
	}
	clear(b.ready)
	b.ready = b.ready[:0]
}

// process is the coded frame processing algorithm, for a frame of track
// t (its time as the stream has it).
func (b *SourceBuffer) process(t *sbTrack, pkt webmPacket, dur float64) {
	for {
		if b.Sequence && !math.IsNaN(b.groupStart) {
			b.Offset = b.groupStart - pkt.t
			b.groupEnd = b.groupStart
			for _, x := range b.tracks {
				x.lastDTS, x.lastDur, x.highest, x.needKey = math.NaN(), math.NaN(), math.NaN(), true
			}
			b.groupStart = math.NaN()
		}
		pts := pkt.t + b.Offset
		dts := pts - pkt.cts
		// A discontinuity (back in time, or a jump forward of more than two
		// frames) starts a new coded frame group.
		if !math.IsNaN(t.lastDTS) && (dts < t.lastDTS || dts-t.lastDTS > 2*t.lastDur) {
			if b.Sequence {
				b.groupStart = b.groupEnd
			} else {
				b.groupEnd = pts
			}
			for _, x := range b.tracks {
				x.lastDTS, x.lastDur, x.highest, x.needKey = math.NaN(), math.NaN(), math.NaN(), true
			}
			if b.Sequence {
				continue
			}
		}
		end := pts + dur
		if pts < b.WinStart || end > b.WinEnd {
			t.needKey = true
			return
		}
		if t.needKey {
			if !pkt.key {
				return
			}
			t.needKey = false
		}
		// What this frame overlaps is removed (and what depends on it, to
		// the next key frame).
		from := pts
		if !math.IsNaN(t.highest) && t.highest > pts {
			from = t.highest
		}
		if math.IsNaN(t.lastDTS) {
			// (the first of a group: a frame it starts within goes)
			for i := range t.frames {
				f := &t.frames[i]
				if f.t < pts && pts < f.end()-1e-6 && t.tr.video {
					from = min(from, f.t)
				}
			}
		}
		removedAny := false
		cut := false
		t.frames = removeFrames(t.frames, func(f *sbFrame) bool {
			if f.t >= from && f.t < end-1e-9 {
				removedAny = true
				return true
			}
			if removedAny && f.t >= end-1e-9 {
				if f.key {
					cut = true
				}
				return !cut && t.tr.video
			}
			return false
		})
		b.seq++
		fr := sbFrame{t: pts, dur: dur, cts: pkt.cts, key: pkt.key, data: pkt.data, seq: b.seq}
		// (in decode order)
		i := sort.Search(len(t.frames), func(i int) bool { return t.frames[i].dts() > dts })
		t.frames = append(t.frames, sbFrame{})
		copy(t.frames[i+1:], t.frames[i:])
		t.frames[i] = fr
		if !math.IsNaN(t.lastDTS) {
			t.maxDur = max(t.maxDur, dts-t.lastDTS)
		}
		t.maxDur = max(t.maxDur, dur)
		t.lastDTS, t.lastDur = dts, dur
		if math.IsNaN(t.highest) || end > t.highest {
			t.highest = end
		}
		if end > b.groupEnd || math.IsNaN(b.groupEnd) {
			b.groupEnd = end
		}
		return
	}
}

// startGap is how far ahead of a time what's buffered may start and the
// time still count as buffered (as a stream's first frames are often a
// little after 0).
const startGap = 0.25

// trackReader reads a SourceBuffer's track's frames in order (a
// packetSource).
type trackReader struct {
	b       *SourceBuffer
	tr      *sbTrack
	last    sbFrame // the last given
	started bool
	seekTo  float64 // (NaN: none waiting)
}

// next is the frame after the last given: ErrStalled if it's not been
// appended (or there's a gap before it), io.EOF at the end of an ended
// stream.
func (r *trackReader) next() (webmPacket, error) {
	s := r.b.src
	s.mu.Lock()
	defer s.mu.Unlock()
	t := r.tr
	if !math.IsNaN(r.seekTo) {
		// From the key frame the frames at the time follow on from
		// without a gap (or one just after the time).
		fudge := max(0.1, 2*t.maxDur)
		at := -1
		last := sort.Search(len(t.frames), func(i int) bool { return t.frames[i].dts() > r.seekTo }) - 1
		if last >= 0 && t.frames[last].dts()+t.frames[last].dur+fudge >= r.seekTo {
			for i := last; i >= 0; i-- {
				if t.frames[i].key {
					at = i
					break
				}
				if i > 0 && t.frames[i].dts()-(t.frames[i-1].dts()+t.frames[i-1].dur) > fudge {
					break
				}
			}
		}
		if at < 0 {
			for i := last + 1; i < len(t.frames) && t.frames[i].dts() <= r.seekTo+max(startGap, fudge); i++ {
				if t.frames[i].key {
					at = i
					break
				}
			}
		}
		if at < 0 {
			if s.ended || r.b.removed {
				return webmPacket{}, io.EOF
			}
			return webmPacket{}, ErrStalled
		}
		r.seekTo = math.NaN()
		r.give(&t.frames[at])
		return r.packet(), nil
	}
	i := 0
	if !r.started {
		for i < len(t.frames) && !t.frames[i].key {
			i++
		}
	} else {
		i = sort.Search(len(t.frames), func(i int) bool { return t.frames[i].dts() >= r.last.dts() })
		for i < len(t.frames) && (t.frames[i].dts() == r.last.dts() && t.frames[i].seq <= r.last.seq) {
			i++
		}
	}
	if i >= len(t.frames) || r.started && t.frames[i].dts() > r.last.dts()+r.last.dur+max(0.1, 2*t.maxDur) {
		if (s.ended || r.b.removed) && i >= len(t.frames) {
			return webmPacket{}, io.EOF
		}
		return webmPacket{}, ErrStalled
	}
	r.give(&t.frames[i])
	return r.packet(), nil
}

func (r *trackReader) give(f *sbFrame) {
	r.last = *f
	r.started = true
}

func (r *trackReader) packet() webmPacket {
	return webmPacket{track: r.tr.tr.num, t: r.last.t, cts: r.last.cts, key: r.last.key, data: r.last.data}
}

func (r *trackReader) seekTime(t float64) {
	r.b.src.mu.Lock()
	r.seekTo = max(0, t)
	r.started = false
	r.b.src.mu.Unlock()
}

// OpenSource opens a MediaSource's media to play, once it's Ready: its
// sound (silence as long as its pictures, if it has none) and its
// pictures (nil if it has none, or video is false).
func OpenSource(s *Source, video bool) (Stream, Video, error) {
	return OpenSourcePick(s, video, SourcePick{})
}

// OpenSourcePick is OpenSource, playing the tracks pick says.
func OpenSourcePick(s *Source, video bool, pick SourcePick) (Stream, Video, error) {
	s.mu.Lock()
	var at, vt *sbTrack
	var ab, vb *SourceBuffer
	picked := func(b, want *SourceBuffer, id string, t *sbTrack) bool {
		return want == nil || b == want && strconv.FormatUint(t.tr.num, 10) == id
	}
	for _, b := range s.bufs {
		for _, t := range b.tracks {
			if t.tr.video && vt == nil && picked(b, pick.VideoBuf, pick.Video, t) {
				vt, vb = t, b
			} else if !t.tr.video && at == nil && picked(b, pick.AudioBuf, pick.Audio, t) {
				at, ab = t, b
			}
		}
	}
	s.mu.Unlock()
	reader := func(b *SourceBuffer, t *sbTrack) *trackReader {
		return &trackReader{b: b, tr: t, seekTo: math.NaN()}
	}
	var st Stream
	switch {
	case at != nil:
		a, err := newWebMAudio(at.tr, reader(ab, at), s.Duration)
		if err != nil {
			return nil, nil, err
		}
		a.video = vt != nil
		st = a
	case vt != nil:
		st = &videoClock{src: reader(vb, vt), dur: s.Duration, gap: 1.0 / 30}
	default:
		return nil, nil, ErrUnsupported
	}
	if !video || vt == nil {
		return st, nil, nil
	}
	v, err := newTrackVideo(vt.tr, reader(vb, vt))
	if err != nil {
		return nil, nil, err
	}
	return st, v, nil
}
