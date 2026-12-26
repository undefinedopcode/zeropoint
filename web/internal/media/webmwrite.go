package media

import (
	"encoding/binary"
	"math"
	"math/rand/v2"
	"sort"
)

// WebMTrack is a track of a file being written.
type WebMTrack struct {
	Codec string // "V_VP8", "V_VP9", "A_OPUS", "A_PCM/FLOAT/IEEE"
	// video
	Width, Height int
	// audio
	Rate, Channels int
	Private        []byte // (Opus's OpusHead)
	PreSkip        int64  // nanoseconds of its start to drop (Opus's)
}

func (t WebMTrack) video() bool { return t.Codec[0] == 'V' }

// WebMWriter writes a WebM (or Matroska) file as it's recorded: Take
// gives what's been written since the last, so the pieces together are
// the file. One finished in a single piece says how long it is, and
// where its key frames are, so that it can be sought in.
type WebMWriter struct {
	doc    string
	tracks []WebMTrack
	uid    []uint64

	buf      []byte // written, not taken; no header in it
	took     bool   // the header's been given
	blocks   []webmBlock
	last     []int64 // each track's newest block's time (ms; -1: none)
	open     bool    // a cluster is
	at       int64   // its time
	clusters []webmCluster
	end      int64 // when the last block ends (ms)
	done     bool
}

type webmBlock struct {
	track  int
	ms     int64
	dur    int64
	key    bool
	data   []byte
	number int
}

// webmCluster is a cluster in buf.
type webmCluster struct {
	off int
	ms  int64
	key bool // it starts with a video key frame
}

const (
	webmClusterMax = 5000 // ms
	webmWaitMax    = 1000 // how long a block waits for another track's, ms
	webmUnknown    = 0x01ffffffffffffff
)

// NewWebMWriter writes a file of tracks; doc is "webm" or "matroska".
func NewWebMWriter(doc string, tracks []WebMTrack) *WebMWriter {
	w := &WebMWriter{doc: doc, tracks: tracks, last: make([]int64, len(tracks))}
	for i := range tracks {
		w.last[i] = -1
		w.uid = append(w.uid, rand.Uint64()>>8|1)
	}
	return w
}

// ebml is an element: its ID, size and body.
func ebml(id uint32, body ...[]byte) []byte {
	n := 0
	for _, b := range body {
		n += len(b)
	}
	out := append(ebmlTag(id), ebmlSize(n)...)
	for _, b := range body {
		out = append(out, b...)
	}
	return out
}

func ebmlTag(id uint32) []byte {
	b := binary.BigEndian.AppendUint32(nil, id)
	for len(b) > 1 && b[0] == 0 {
		b = b[1:]
	}
	return b
}

func ebmlSize(n int) []byte {
	for l := 1; l < 8; l++ {
		if n < 1<<(7*l)-1 {
			b := binary.BigEndian.AppendUint64(nil, uint64(n)|1<<(7*l))
			return b[8-l:]
		}
	}
	return ebmlSize8(uint64(n))
}

// ebmlSize8 is a size in eight bytes, to be filled in later.
func ebmlSize8(n uint64) []byte { return binary.BigEndian.AppendUint64(nil, n|1<<56) }

func ebmlNum(id uint32, v uint64) []byte {
	b := binary.BigEndian.AppendUint64(nil, v)
	for len(b) > 1 && b[0] == 0 {
		b = b[1:]
	}
	return ebml(id, b)
}

func ebmlReal(id uint32, v float64) []byte {
	return ebml(id, binary.BigEndian.AppendUint64(nil, math.Float64bits(v)))
}

func ebmlText(id uint32, s string) []byte { return ebml(id, []byte(s)) }

// info is the Segment's Info (dur 0: none said).
func (w *WebMWriter) info(dur int64) []byte {
	b := [][]byte{ebmlNum(0x2ad7b1, 1000000)} // TimestampScale: ms
	if dur > 0 {
		b = append(b, ebmlReal(0x4489, float64(dur)))
	}
	return ebml(0x1549a966, append(b, ebmlText(0x4d80, "zeropoint"), ebmlText(0x5741, "zeropoint"))...)
}

func (w *WebMWriter) trackList() []byte {
	var all []byte
	for i, t := range w.tracks {
		b := [][]byte{ebmlNum(0xd7, uint64(i+1)), ebmlNum(0x73c5, w.uid[i]), ebmlNum(0x9c, 0), ebmlText(0x86, t.Codec)}
		if t.video() {
			b = append(b, ebmlNum(0x83, 1), ebml(0xe0, ebmlNum(0xb0, uint64(t.Width)), ebmlNum(0xba, uint64(t.Height))))
		} else {
			a := [][]byte{ebmlReal(0xb5, float64(t.Rate)), ebmlNum(0x9f, uint64(t.Channels))}
			if t.Codec == "A_PCM/FLOAT/IEEE" {
				a = append(a, ebmlNum(0x6264, 32))
			}
			b = append(b, ebmlNum(0x83, 2), ebml(0xe1, a...))
			if t.Codec == "A_OPUS" {
				b = append(b, ebmlNum(0x56aa, uint64(t.PreSkip)), ebmlNum(0x56bb, 80000000)) // CodecDelay, SeekPreRoll
			}
		}
		if t.Private != nil {
			b = append(b, ebml(0x63a2, t.Private))
		}
		all = append(all, ebml(0xae, b...)...)
	}
	return ebml(0x1654ae6b, all)
}

func (w *WebMWriter) head() []byte {
	version := uint64(4)
	return ebml(0x1a45dfa3, ebmlNum(0x4286, 1), ebmlNum(0x42f7, 1), ebmlNum(0x42f2, 4), ebmlNum(0x42f3, 8),
		ebmlText(0x4282, w.doc), ebmlNum(0x4287, version), ebmlNum(0x4285, 2))
}

// Block adds a frame or packet of a track's, at ms from the start, dur
// long (0: not known).
func (w *WebMWriter) Block(track int, ms, dur int64, key bool, data []byte) {
	if w.done {
		return
	}
	ms = max(ms, w.last[track], 0) // (a track's don't go back)
	w.last[track] = ms
	w.blocks = append(w.blocks, webmBlock{track, ms, dur, key, data, len(w.blocks)})
	w.flush(false)
}

// flush writes the blocks no earlier one can come before (all).
func (w *WebMWriter) flush(all bool) {
	upTo, newest := int64(math.MaxInt64), int64(0)
	for _, l := range w.last {
		upTo, newest = min(upTo, l), max(newest, l)
	}
	upTo = max(upTo, newest-webmWaitMax)
	sort.SliceStable(w.blocks, func(i, j int) bool { return w.blocks[i].ms < w.blocks[j].ms })
	n := 0
	for _, b := range w.blocks {
		if !all && b.ms > upTo {
			break
		}
		w.write(b)
		n++
	}
	w.blocks = append(w.blocks[:0], w.blocks[n:]...)
}

func (w *WebMWriter) write(b webmBlock) {
	keyFrame := b.key && w.tracks[b.track].video()
	if !w.open || keyFrame || b.ms-w.at >= webmClusterMax {
		w.open, w.at = true, b.ms
		w.clusters = append(w.clusters, webmCluster{len(w.buf), b.ms, keyFrame})
		w.buf = append(w.buf, 0x1f, 0x43, 0xb6, 0x75)
		w.buf = binary.BigEndian.AppendUint64(w.buf, webmUnknown)
		w.buf = append(w.buf, ebmlNum(0xe7, uint64(b.ms))...)
	}
	h := []byte{0x80 | byte(b.track+1), 0, 0, 0}
	binary.BigEndian.PutUint16(h[1:], uint16(b.ms-w.at))
	if b.key {
		h[3] = 0x80
	}
	w.buf = append(w.buf, ebml(0xa3, h, b.data)...)
	w.end = max(w.end, b.ms+b.dur)
}

// Take is what's been written since the last Take (nil: nothing);
// head: though no more than the header.
func (w *WebMWriter) Take(head bool) []byte {
	out := w.buf
	w.buf, w.clusters = nil, nil
	if w.took {
		return out
	}
	if out == nil && !w.done && !head {
		return nil
	}
	w.took = true
	seg := append([]byte{0x18, 0x53, 0x80, 0x67}, binary.BigEndian.AppendUint64(nil, webmUnknown)...)
	h := append(append(append(w.head(), seg...), w.info(0)...), w.trackList()...)
	return append(h, out...)
}

// Finish writes what's left; dur is the recording's length (ms). A file
// none of which has been taken is made whole: Take gives all of it.
func (w *WebMWriter) Finish(dur int64) {
	if w.done {
		return
	}
	w.flush(true)
	w.done = true
	if w.took {
		return
	}
	w.took = true
	info, tracks := w.info(max(dur, w.end)), w.trackList()
	// SeekHead, of a fixed length: each position in eight bytes.
	seek := func(id uint32, at int) []byte {
		return ebml(0x4dbb, ebml(0x53ab, ebmlTag(id)), ebml(0x53ac, binary.BigEndian.AppendUint64(nil, uint64(at))))
	}
	heads := func(a, b, c int) []byte {
		return ebml(0x114d9b74, seek(0x1549a966, a), seek(0x1654ae6b, b), seek(0x1c53bb6b, c))
	}
	first := len(heads(0, 0, 0))
	body := first + len(info) + len(tracks) // where the clusters start, in the Segment
	var cues []byte
	for i, c := range w.clusters {
		end := len(w.buf)
		if i+1 < len(w.clusters) {
			end = w.clusters[i+1].off
		}
		copy(w.buf[c.off+4:], ebmlSize8(uint64(end-c.off-12)))
		if c.key || !w.tracks[0].video() {
			cues = append(cues, ebml(0xbb, ebmlNum(0xb3, uint64(c.ms)),
				ebml(0xb7, ebmlNum(0xf7, 1), ebmlNum(0xf1, uint64(body+c.off))))...)
		}
	}
	if cues != nil {
		cues = ebml(0x1c53bb6b, cues)
	}
	seg := append(append(heads(first, first+len(info), body+len(w.buf)), info...), tracks...)
	if cues == nil {
		seg = append(append([]byte{}, info...), tracks...)
	}
	out := append(w.head(), 0x18, 0x53, 0x80, 0x67)
	out = append(out, ebmlSize8(uint64(len(seg)+len(w.buf)+len(cues)))...)
	out = append(append(append(out, seg...), w.buf...), cues...)
	w.buf, w.clusters = out, nil
}
