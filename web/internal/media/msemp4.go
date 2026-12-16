package media

// MSE's ISO BMFF byte stream (video/mp4, audio/mp4): an initialization
// segment is a moov (after an ftyp, say), with a trak for each track and
// an mvex; a media segment is a moof, its trafs saying where in the mdat
// after it each sample is, and when.

import (
	"encoding/binary"
	"errors"
	"math"
	"strings"
)

var errMP4 = errors.New("media: bad MP4 byte stream")

// mp4SB is a SourceBuffer's parse of the MP4 byte stream.
type mp4SB struct {
	pos     int64 // where in the stream b.in starts
	tracks  map[uint32]*mp4SBTrack
	moofAt  int64 // where the moof waiting for its mdat started (-1: none)
	samples []mp4SBSample
}

// mp4SBTrack is what the initialization segment says of a track.
type mp4SBTrack struct {
	timescale          uint32
	defDur, defSize    uint32 // (trex's)
	defFlags           uint32
	next               uint64 // the decode time after its last sample (for a traf without a tfdt)
	audio              bool
	haveNext           bool
	defSampleDescIndex uint32
	shift              int64 // the edit list's media time: what's taken off each time
}

// mp4SBSample is a sample of the moof, waiting for the mdat.
type mp4SBSample struct {
	track     uint32
	off       int64 // in the stream
	size      uint32
	dts       uint64 // in the track's timescale
	cts       int32
	dur       uint32
	key       bool
	timescale uint32
	shift     int64
}

// isMP4Type says whether a MIME type is MP4's.
func isMP4Type(mime string) bool {
	base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(mime)), ";")
	base = strings.TrimSpace(base)
	return base == "video/mp4" || base == "audio/mp4"
}

// bbox is a box in a byte slice.
type bbox struct {
	typ  string
	data []byte // its content
}

// boxes are the boxes in p (a box's content).
func boxes(p []byte) []bbox {
	var out []bbox
	for len(p) >= 8 {
		size := uint64(binary.BigEndian.Uint32(p))
		hdr := uint64(8)
		switch size {
		case 0:
			size = uint64(len(p))
		case 1:
			if len(p) < 16 {
				return out
			}
			size, hdr = binary.BigEndian.Uint64(p[8:]), 16
		}
		if size < hdr || size > uint64(len(p)) {
			return out
		}
		out = append(out, bbox{string(p[4:8]), p[hdr:size]})
		p = p[size:]
	}
	return out
}

func findBox(bs []bbox, typ string) []byte {
	for _, b := range bs {
		if b.typ == typ {
			return b.data
		}
	}
	return nil
}

// parseMP4 parses what's come of the MP4 byte stream: whole top-level
// boxes (a moov, a moof, an mdat), passing over the others as they come.
func (b *SourceBuffer) parseMP4() (InitResult, error) {
	res := InitResult{Duration: math.NaN()}
	m := &b.mp4s
	consume := func(n int64) {
		b.in = b.in[n:]
		m.pos += n
	}
	for {
		if b.skip > 0 {
			n := min(b.skip, int64(len(b.in)))
			consume(n)
			b.skip -= n
			if b.skip > 0 {
				return res, nil
			}
		}
		p := b.in
		if len(p) < 8 {
			return res, nil
		}
		size := int64(binary.BigEndian.Uint32(p))
		typ := string(p[4:8])
		hdr := int64(8)
		switch size {
		case 0:
			return res, errMP4 // (to the end of the stream: there's no end to an MSE stream)
		case 1:
			if len(p) < 16 {
				return res, nil
			}
			size, hdr = int64(binary.BigEndian.Uint64(p[8:])), 16
		}
		if size < hdr {
			return res, errMP4
		}
		for _, c := range typ {
			if c < ' ' || c > '~' {
				return res, errMP4
			}
		}
		switch typ {
		case "moov", "moof", "mdat":
			if size > maxElementBytes {
				return res, errMP4
			}
			if int64(len(p)) < size {
				return res, nil
			}
			d := p[hdr:size]
			var err error
			switch typ {
			case "moov":
				if m.moofAt >= 0 {
					return res, errMP4
				}
				err = b.mp4Init(d, &res)
			case "moof":
				if !b.inited {
					return res, errMP4
				}
				err = b.mp4Moof(d, m.pos)
				b.inCluster = true
			case "mdat":
				if m.moofAt >= 0 {
					err = b.mp4Mdat(d, m.pos+hdr)
				}
				b.inCluster = false
			}
			if err != nil {
				return res, err
			}
			consume(size)
		default:
			if !b.inited && typ != "ftyp" && typ != "free" && typ != "skip" && typ != "styp" && typ != "sidx" && typ != "uuid" && typ != "emsg" && typ != "prft" {
				return res, errMP4
			}
			consume(hdr)
			b.skip = size - hdr
		}
	}
}

// mp4Init takes an initialization segment (a moov's content).
func (b *SourceBuffer) mp4Init(d []byte, res *InitResult) error {
	m := &b.mp4s
	kids := boxes(d)
	var tracks []webmTrack
	info := map[uint32]*mp4SBTrack{}
	var movieTS uint32
	if h := findBox(kids, "mvhd"); len(h) >= 20 {
		var ts uint32
		var dur uint64
		if h[0] == 1 && len(h) >= 32 {
			ts, dur = binary.BigEndian.Uint32(h[20:]), binary.BigEndian.Uint64(h[24:])
		} else {
			ts, dur = binary.BigEndian.Uint32(h[12:]), uint64(binary.BigEndian.Uint32(h[16:]))
			if dur == 0xffffffff {
				dur = 0
			}
		}
		if mvex := findBox(kids, "mvex"); mvex != nil {
			if mh := findBox(boxes(mvex), "mehd"); len(mh) >= 8 {
				if mh[0] == 1 && len(mh) >= 12 {
					dur = binary.BigEndian.Uint64(mh[4:])
				} else {
					dur = uint64(binary.BigEndian.Uint32(mh[4:]))
				}
			}
		}
		if ts > 0 && dur > 0 && dur != math.MaxUint64 {
			res.Duration = float64(dur) / float64(ts)
		}
		movieTS = ts
	}
	for _, t := range kids {
		if t.typ != "trak" {
			continue
		}
		tk := boxes(t.data)
		var id uint32
		if h := findBox(tk, "tkhd"); len(h) >= 24 {
			if h[0] == 1 {
				id = binary.BigEndian.Uint32(h[20:])
			} else {
				id = binary.BigEndian.Uint32(h[12:])
			}
		}
		md := boxes(findBox(tk, "mdia"))
		var ts uint32
		lang := ""
		if h := findBox(md, "mdhd"); len(h) >= 20 {
			lang = mdhdLang(h)
			if h[0] == 1 && len(h) >= 24 {
				ts = binary.BigEndian.Uint32(h[20:])
			} else {
				ts = binary.BigEndian.Uint32(h[12:])
			}
		}
		hd := findBox(md, "hdlr")
		if len(hd) < 12 || ts == 0 {
			return errMP4
		}
		handler := string(hd[8:12])
		if handler != "vide" && handler != "soun" {
			continue // (text, metadata: not played)
		}
		stbl := boxes(findBox(boxes(findBox(md, "minf")), "stbl"))
		stsd := findBox(stbl, "stsd")
		if len(stsd) < 8 {
			return errMP4
		}
		es := boxes(stsd[8:])
		if len(es) == 0 {
			return errMP4
		}
		e := es[0]
		tr := webmTrack{num: uint64(id), lang: lang}
		switch {
		case handler == "vide" && (e.typ == "avc1" || e.typ == "avc3") && len(e.data) >= 78:
			tr.video = true
			tr.codec = "V_MPEG4/ISO/AVC"
			tr.w, tr.h = int(binary.BigEndian.Uint16(e.data[24:])), int(binary.BigEndian.Uint16(e.data[26:]))
			tr.priv = findBox(boxes(e.data[78:]), "avcC")
			if tr.priv == nil {
				return ErrUnsupported
			}
		case handler == "vide" && (e.typ == "hvc1" || e.typ == "hev1") && len(e.data) >= 78:
			tr.video = true
			tr.codec = "V_MPEGH/ISO/HEVC"
			tr.w, tr.h = int(binary.BigEndian.Uint16(e.data[24:])), int(binary.BigEndian.Uint16(e.data[26:]))
			tr.priv = findBox(boxes(e.data[78:]), "hvcC")
			if tr.priv == nil {
				return ErrUnsupported
			}
		case handler == "vide" && e.typ == "av01" && len(e.data) >= 78:
			tr.video = true
			tr.codec = "V_AV1"
			tr.w, tr.h = int(binary.BigEndian.Uint16(e.data[24:])), int(binary.BigEndian.Uint16(e.data[26:]))
			tr.priv = findBox(boxes(e.data[78:]), "av1C")
		case handler == "soun" && e.typ == "mp4a" && len(e.data) >= 28:
			rest := e.data[28:]
			switch binary.BigEndian.Uint16(e.data[8:]) {
			case 1:
				rest = rest[min(16, len(rest)):]
			case 2:
				rest = rest[min(36, len(rest)):]
			}
			esds := findBox(boxes(rest), "esds")
			if len(esds) < 4 {
				return ErrUnsupported
			}
			c, ok := aacConfig(esds[4:])
			if !ok {
				return ErrUnsupported
			}
			tr.codec, tr.rate, tr.ch, tr.sbr = "A_AAC", float64(c.rate), c.ch, c.sbr
		case handler == "soun" && e.typ == "Opus" && len(e.data) >= 28:
			head, ch, pre, ok := opusHeadOf(findBox(boxes(e.data[28:]), "dOps"))
			if !ok {
				return ErrUnsupported
			}
			tr.codec, tr.priv, tr.rate, tr.ch, tr.delay = "A_OPUS", head, 48000, ch, float64(pre)/48000
		case handler == "soun" && e.typ == "fLaC" && len(e.data) >= 28:
			dfla := findBox(boxes(e.data[28:]), "dfLa")
			if len(dfla) < 4 {
				return ErrUnsupported
			}
			desc := flacDescOf(dfla[4:])
			rate, ch, ok := flacInfo(desc)
			if !ok {
				return ErrUnsupported
			}
			tr.codec, tr.priv, tr.rate, tr.ch = "A_FLAC", desc, float64(rate), ch
		default:
			return ErrUnsupported // (encrypted, or a codec not decoded here)
		}
		tracks = append(tracks, tr)
		info[id] = &mp4SBTrack{timescale: ts, audio: !tr.video, shift: editShift(findBox(tk, "edts"), movieTS, ts)}
	}
	if mvex := findBox(kids, "mvex"); mvex != nil {
		for _, x := range boxes(mvex) {
			if x.typ != "trex" || len(x.data) < 24 {
				continue
			}
			if t := info[binary.BigEndian.Uint32(x.data[4:])]; t != nil {
				t.defSampleDescIndex = binary.BigEndian.Uint32(x.data[8:])
				t.defDur = binary.BigEndian.Uint32(x.data[12:])
				t.defSize = binary.BigEndian.Uint32(x.data[16:])
				t.defFlags = binary.BigEndian.Uint32(x.data[20:])
			}
		}
	}
	if len(tracks) == 0 {
		return errMP4
	}
	// (a track's decode times go on from where they were)
	for id, t := range info {
		if old := m.tracks[id]; old != nil && old.timescale == t.timescale {
			t.next, t.haveNext = old.next, old.haveNext
		}
	}
	m.tracks = info
	return b.takeTracks(tracks, res)
}

// mp4Moof reads a media segment's moof (its content; the box starts at
// at): its samples, to be taken from the mdat after it.
func (b *SourceBuffer) mp4Moof(d []byte, at int64) error {
	m := &b.mp4s
	m.samples = m.samples[:0]
	m.moofAt = at
	for _, tf := range boxes(d) {
		if tf.typ != "traf" {
			continue
		}
		kids := boxes(tf.data)
		hd := findBox(kids, "tfhd")
		if len(hd) < 8 {
			return errMP4
		}
		id := binary.BigEndian.Uint32(hd[4:])
		t := m.tracks[id]
		if t == nil {
			return errMP4
		}
		flags := uint32(hd[1])<<16 | uint32(hd[2])<<8 | uint32(hd[3])
		q := hd[8:]
		dur, size, sflags := t.defDur, t.defSize, t.defFlags
		take := func() uint32 {
			if len(q) < 4 {
				return 0
			}
			v := binary.BigEndian.Uint32(q)
			q = q[4:]
			return v
		}
		if flags&1 != 0 {
			return ErrUnsupported // (base_data_offset: where, in a stream without an offset?)
		}
		if flags&2 != 0 {
			take()
		}
		if flags&8 != 0 {
			dur = take()
		}
		if flags&0x10 != 0 {
			size = take()
		}
		if flags&0x20 != 0 {
			sflags = take()
		}
		dts := t.next
		if dt := findBox(kids, "tfdt"); len(dt) >= 8 {
			if dt[0] == 1 && len(dt) >= 12 {
				dts = binary.BigEndian.Uint64(dt[4:])
			} else {
				dts = uint64(binary.BigEndian.Uint32(dt[4:]))
			}
		} else if !t.haveNext {
			dts = 0
		}
		off := at // (default-base-is-moof, or a traf's first run with no base: the moof's start)
		for _, tr := range kids {
			if tr.typ != "trun" {
				continue
			}
			p := tr.data
			if len(p) < 8 {
				return errMP4
			}
			fl := uint32(p[1])<<16 | uint32(p[2])<<8 | uint32(p[3])
			n := int(binary.BigEndian.Uint32(p[4:]))
			q := p[8:]
			if fl&1 != 0 {
				if len(q) < 4 {
					return errMP4
				}
				off = at + int64(int32(binary.BigEndian.Uint32(q)))
				q = q[4:]
			}
			first, haveFirst := uint32(0), false
			if fl&4 != 0 {
				if len(q) < 4 {
					return errMP4
				}
				first, haveFirst, q = binary.BigEndian.Uint32(q), true, q[4:]
			}
			per := 4 * (int(fl>>8&1) + int(fl>>9&1) + int(fl>>10&1) + int(fl>>11&1))
			if n < 0 || per > 0 && n > len(q)/per || n > 1<<20 {
				return errMP4
			}
			for i := 0; i < n; i++ {
				d, sz, f, cts := dur, size, sflags, int32(0)
				if fl&0x100 != 0 {
					d, q = binary.BigEndian.Uint32(q), q[4:]
				}
				if fl&0x200 != 0 {
					sz, q = binary.BigEndian.Uint32(q), q[4:]
				}
				if fl&0x400 != 0 {
					f, q = binary.BigEndian.Uint32(q), q[4:]
				} else if i == 0 && haveFirst {
					f = first
				}
				if fl&0x800 != 0 {
					cts, q = int32(binary.BigEndian.Uint32(q)), q[4:]
				}
				key := t.audio || f&0x10000 == 0 // (sample_is_non_sync_sample)
				m.samples = append(m.samples, mp4SBSample{track: id, off: off, size: sz, dts: dts, cts: cts, dur: d, key: key, timescale: t.timescale, shift: t.shift})
				off += int64(sz)
				dts += uint64(d)
			}
		}
		t.next, t.haveNext = dts, true
	}
	return nil
}

// mp4Mdat takes the moof's samples from its mdat (its content, which
// starts at at in the stream).
func (b *SourceBuffer) mp4Mdat(d []byte, at int64) error {
	m := &b.mp4s
	m.moofAt = -1
	for _, s := range m.samples {
		rel := s.off - at
		if rel < 0 || rel+int64(s.size) > int64(len(d)) {
			return errMP4
		}
		t := b.track(uint64(s.track))
		if t == nil {
			continue
		}
		ts := float64(s.timescale)
		pkt := webmPacket{
			track: uint64(s.track),
			t:     (float64(s.dts) + float64(s.cts) - float64(s.shift)) / ts,
			cts:   float64(s.cts) / ts,
			key:   s.key,
			data:  append([]byte(nil), d[rel:rel+int64(s.size)]...),
		}
		dur := float64(s.dur) / ts
		if dur <= 0 {
			dur = t.estimate()
		}
		b.ready = append(b.ready, readyFrame{t, pkt, dur})
	}
	m.samples = m.samples[:0]
	return nil
}

// editShift is what an edit list takes off a track's times (in its
// timescale, ts): its first edit's media time (where it's shown from: an
// encoder's delay, for B frames or AAC's priming), less the empty edits
// before it (time shown before the track starts; in the movie's
// timescale, movieTS).
func editShift(edts []byte, movieTS, ts uint32) int64 {
	el := findBox(boxes(edts), "elst")
	if len(el) < 8 {
		return 0
	}
	n := int(binary.BigEndian.Uint32(el[4:]))
	p := el[8:]
	empty := uint64(0)
	for i := 0; i < n; i++ {
		var dur uint64
		var mt int64
		if el[0] == 1 {
			if len(p) < 20 {
				return 0
			}
			dur, mt, p = binary.BigEndian.Uint64(p), int64(binary.BigEndian.Uint64(p[8:])), p[20:]
		} else {
			if len(p) < 12 {
				return 0
			}
			dur, mt, p = uint64(binary.BigEndian.Uint32(p)), int64(int32(binary.BigEndian.Uint32(p[4:]))), p[12:]
		}
		if mt == -1 {
			empty += dur
			continue
		}
		return mt - emptyTime(empty, movieTS, ts)
	}
	return -emptyTime(empty, movieTS, ts) // (only empty edits: the track's shown after them)
}

// emptyTime is a duration in the movie's timescale in a track's.
func emptyTime(d uint64, movieTS, ts uint32) int64 {
	if movieTS == 0 || d >= 1<<40 {
		return 0
	}
	return int64(d * uint64(ts) / uint64(movieTS))
}
