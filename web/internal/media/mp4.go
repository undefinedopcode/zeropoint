package media

import (
	"encoding/binary"
	"io"
)

// mp4Stream is the first sound track of an MP4 (ISO BMFF) file, AAC-LC:
// its samples from the moov's sample tables, or from the fragments
// (moof) as they come. Top-level boxes are read as playing reaches them.
type mp4Stream struct {
	video     bool // (it has a video track)
	r         *Reader
	next      int64 // the next top-level box
	eof       bool  // no more top-level boxes
	track     uint32
	timescale uint32
	duration  uint64 // in timescale, if the file says
	rate, ch  int
	rateIndex uint8
	trexDur   uint32
	trexSize  uint32
	samples   []mp4Sample
	i         int   // the next sample
	skip      int64 // samples to drop at the start (the edit list's)
	frames    *aacFrames
	haveMoov  bool
	blocks
}

type mp4Sample struct {
	off  int64
	size uint32
	t    uint64 // its time, in timescale
	dur  uint32
}

type box struct {
	typ        string
	off, start int64 // the box's, its content's
	end        int64 // -1: to the end of the file
}

// readBox reads the header of the box at off.
func readBox(r *Reader, off, limit int64) (box, bool) {
	h := make([]byte, 16)
	n, _ := r.ReadAt(h, off)
	if n < 8 {
		return box{}, false
	}
	size := int64(binary.BigEndian.Uint32(h))
	b := box{typ: string(h[4:8]), off: off, start: off + 8}
	switch size {
	case 0:
		b.end = limit
	case 1:
		if n < 16 {
			return box{}, false
		}
		b.start += 8
		b.end = off + int64(binary.BigEndian.Uint64(h[8:]))
	default:
		b.end = off + size
	}
	if b.end != -1 && b.end < b.start {
		return box{}, false
	}
	return b, true
}

// children are a box's child boxes.
func children(r *Reader, start, end int64) []box {
	var out []box
	for off := start; off+8 <= end; {
		b, ok := readBox(r, off, end)
		if !ok || b.end > end {
			break
		}
		out = append(out, b)
		off = b.end
	}
	return out
}

func find(bs []box, typ string) (box, bool) {
	for _, b := range bs {
		if b.typ == typ {
			return b, true
		}
	}
	return box{}, false
}

func (b box) read(r *Reader) []byte {
	p := make([]byte, b.end-b.start)
	n, _ := r.ReadAt(p, b.start)
	return p[:n]
}

func openMP4(r *Reader) (Stream, error) {
	s := &mp4Stream{r: r}
	// Up to the moov (a file whose moov is at its end is read to it).
	for !s.haveMoov {
		if !s.nextBox() {
			return nil, ErrUnsupported
		}
	}
	if s.frames == nil {
		return nil, ErrUnsupported
	}
	s.reset(int(s.skip) * s.ch)
	return s, nil
}

// nextBox reads the next top-level box: the moov, or a fragment.
func (s *mp4Stream) nextBox() bool {
	if s.eof {
		return false
	}
	size, done := s.r.Size()
	limit := int64(-1)
	if done {
		limit = size
	}
	b, ok := readBox(s.r, s.next, limit)
	if !ok || b.end == -1 && !s.haveMoov {
		s.eof = true
		return false
	}
	switch b.typ {
	case "moov":
		s.moov(b)
	case "moof":
		if s.haveMoov {
			s.moof(b)
		}
	}
	if b.end == -1 {
		s.eof = true
	} else {
		s.next = b.end
	}
	return true
}

func (s *mp4Stream) moov(m box) {
	s.haveMoov = true
	kids := children(s.r, m.start, m.end)
	found := false
	for _, t := range kids {
		if t.typ != "trak" {
			continue
		}
		tk := children(s.r, t.start, t.end)
		mdia, ok := find(tk, "mdia")
		if !ok {
			continue
		}
		md := children(s.r, mdia.start, mdia.end)
		h, ok := find(md, "hdlr")
		if !ok || len(h.read(s.r)) < 12 {
			continue
		}
		switch string(h.read(s.r)[8:12]) {
		case "vide":
			s.video = true
		case "soun":
			if !found {
				found = s.soundTrack(tk, md)
			}
		}
	}
	if mvex, ok := find(kids, "mvex"); ok {
		for _, b := range children(s.r, mvex.start, mvex.end) {
			p := b.read(s.r)
			switch {
			case b.typ == "trex" && len(p) >= 24 && binary.BigEndian.Uint32(p[4:]) == s.track:
				s.trexDur, s.trexSize = binary.BigEndian.Uint32(p[12:]), binary.BigEndian.Uint32(p[16:])
			case b.typ == "mehd" && s.duration == 0 && len(p) >= 8:
				if p[0] == 1 && len(p) >= 12 {
					s.duration = binary.BigEndian.Uint64(p[4:])
				} else {
					s.duration = uint64(binary.BigEndian.Uint32(p[4:]))
				}
			}
		}
	}
}

// soundTrack takes a sound track, if it's AAC-LC.
func (s *mp4Stream) soundTrack(tk, md []box) bool {
	if h, ok := find(tk, "tkhd"); ok {
		p := h.read(s.r)
		if len(p) >= 24 {
			if p[0] == 1 {
				s.track = binary.BigEndian.Uint32(p[20:])
			} else {
				s.track = binary.BigEndian.Uint32(p[12:])
			}
		}
	}
	if h, ok := find(md, "mdhd"); ok {
		p := h.read(s.r)
		if len(p) >= 32 && p[0] == 1 {
			s.timescale, s.duration = binary.BigEndian.Uint32(p[20:]), binary.BigEndian.Uint64(p[24:])
		} else if len(p) >= 20 {
			s.timescale, s.duration = binary.BigEndian.Uint32(p[12:]), uint64(binary.BigEndian.Uint32(p[16:]))
		}
	}
	minf, ok := find(md, "minf")
	if !ok || s.timescale == 0 {
		return false
	}
	stbl, ok := find(children(s.r, minf.start, minf.end), "stbl")
	if !ok {
		return false
	}
	st := children(s.r, stbl.start, stbl.end)
	stsd, ok := find(st, "stsd")
	if !ok || !s.sampleEntry(stsd) {
		return false
	}
	s.sampleTable(st)
	if edts, ok := find(tk, "edts"); ok {
		if elst, ok := find(children(s.r, edts.start, edts.end), "elst"); ok {
			p := elst.read(s.r)
			var mt int64
			switch {
			case len(p) >= 8+20 && p[0] == 1:
				mt = int64(binary.BigEndian.Uint64(p[8+8:]))
			case len(p) >= 8+12:
				mt = int64(int32(binary.BigEndian.Uint32(p[8+4:])))
			}
			if mt > 0 {
				s.skip = mt * int64(s.rate) / int64(s.timescale)
			}
		}
	}
	return true
}

// sampleEntry reads the first sample description: mp4a, with an esds
// whose AudioSpecificConfig is AAC-LC.
func (s *mp4Stream) sampleEntry(stsd box) bool {
	p := stsd.read(s.r)
	if len(p) < 8+36 {
		return false
	}
	e := p[8:]
	size := int(binary.BigEndian.Uint32(e))
	if string(e[4:8]) != "mp4a" || size > len(e) || size < 36 {
		return false
	}
	e = e[:size]
	s.ch = int(binary.BigEndian.Uint16(e[24:]))
	s.rate = int(binary.BigEndian.Uint32(e[32:]) >> 16)
	rest := e[36:]
	switch binary.BigEndian.Uint16(e[16:]) { // (QuickTime's sound description versions)
	case 1:
		rest = rest[min(16, len(rest)):]
	case 2:
		rest = rest[min(36, len(rest)):]
	}
	for len(rest) >= 8 {
		bs := int(binary.BigEndian.Uint32(rest))
		if bs < 8 || bs > len(rest) {
			break
		}
		if string(rest[4:8]) == "esds" {
			return s.esds(rest[12:bs])
		}
		rest = rest[bs:]
	}
	return false
}

// descriptor reads an MPEG-4 descriptor: its tag, body and what follows.
func descriptor(p []byte) (tag byte, body, rest []byte, ok bool) {
	if len(p) < 2 {
		return
	}
	tag = p[0]
	n, i := 0, 1
	for ; i < len(p) && i <= 4; i++ {
		n = n<<7 | int(p[i]&0x7f)
		if p[i]&0x80 == 0 {
			i++
			break
		}
	}
	if i+n > len(p) {
		return
	}
	return tag, p[i : i+n], p[i+n:], true
}

func (s *mp4Stream) esds(p []byte) bool {
	tag, es, _, ok := descriptor(p)
	if !ok || tag != 3 || len(es) < 3 {
		return false
	}
	flags := es[2]
	es = es[3:]
	if flags&0x80 != 0 {
		es = es[min(2, len(es)):]
	}
	if flags&0x40 != 0 && len(es) > 0 {
		es = es[min(1+int(es[0]), len(es)):]
	}
	if flags&0x20 != 0 {
		es = es[min(2, len(es)):]
	}
	tag, dc, _, ok := descriptor(es)
	if !ok || tag != 4 || len(dc) < 13 || dc[0] != 0x40 && dc[0] != 0x67 {
		return false
	}
	tag, asc, _, ok := descriptor(dc[13:])
	if !ok || tag != 5 || len(asc) < 2 {
		return false
	}
	aot := asc[0] >> 3
	fi := (asc[0]&7)<<1 | asc[1]>>7
	cc := (asc[1] >> 3) & 15
	if dc[0] == 0x67 {
		aot = 2 // (MPEG-2 AAC LC)
	}
	if aot != 2 || cc < 1 || cc > 2 {
		return false
	}
	if int(fi) < len(aacRates) {
		s.rate = aacRates[fi]
	} else if fi == 15 && len(asc) >= 5 {
		s.rate = int(uint32(asc[1]&0x7f)<<17 | uint32(asc[2])<<9 | uint32(asc[3])<<1 | uint32(asc[4]>>7))
	}
	s.ch = int(cc)
	s.rateIndex = aacRateIndex(s.rate)
	f, err := newAACFrames(s.rateIndex, s.ch)
	if err != nil {
		return false
	}
	s.frames = f
	return true
}

// sampleTable reads the samples of a non-fragmented track.
func (s *mp4Stream) sampleTable(st []box) {
	var durs []uint32
	if b, ok := find(st, "stts"); ok {
		p := b.read(s.r)
		if len(p) >= 8 {
			n := int(binary.BigEndian.Uint32(p[4:]))
			for i := 0; i < n && 8+8*i+8 <= len(p); i++ {
				c, d := binary.BigEndian.Uint32(p[8+8*i:]), binary.BigEndian.Uint32(p[12+8*i:])
				for j := uint32(0); j < c && len(durs) < 1<<24; j++ {
					durs = append(durs, d)
				}
			}
		}
	}
	var sizes []uint32
	if b, ok := find(st, "stsz"); ok {
		p := b.read(s.r)
		if len(p) >= 12 {
			fixed, n := binary.BigEndian.Uint32(p[4:]), int(binary.BigEndian.Uint32(p[8:]))
			for i := 0; i < n && i < 1<<24; i++ {
				if fixed != 0 {
					sizes = append(sizes, fixed)
				} else if 12+4*i+4 <= len(p) {
					sizes = append(sizes, binary.BigEndian.Uint32(p[12+4*i:]))
				}
			}
		}
	}
	var chunks []int64
	if b, ok := find(st, "stco"); ok {
		p := b.read(s.r)
		if len(p) >= 8 {
			for i := 0; i < int(binary.BigEndian.Uint32(p[4:])) && 8+4*i+4 <= len(p); i++ {
				chunks = append(chunks, int64(binary.BigEndian.Uint32(p[8+4*i:])))
			}
		}
	} else if b, ok := find(st, "co64"); ok {
		p := b.read(s.r)
		if len(p) >= 8 {
			for i := 0; i < int(binary.BigEndian.Uint32(p[4:])) && 8+8*i+8 <= len(p); i++ {
				chunks = append(chunks, int64(binary.BigEndian.Uint64(p[8+8*i:])))
			}
		}
	}
	type run struct{ first, per uint32 }
	var runs []run
	if b, ok := find(st, "stsc"); ok {
		p := b.read(s.r)
		if len(p) >= 8 {
			for i := 0; i < int(binary.BigEndian.Uint32(p[4:])) && 8+12*i+12 <= len(p); i++ {
				runs = append(runs, run{binary.BigEndian.Uint32(p[8+12*i:]), binary.BigEndian.Uint32(p[12+12*i:])})
			}
		}
	}
	k, t := 0, uint64(0)
	for c := range chunks {
		per := uint32(0)
		for _, r := range runs {
			if r.first <= uint32(c+1) {
				per = r.per
			}
		}
		off := chunks[c]
		for j := uint32(0); j < per && k < len(sizes); j++ {
			d := uint32(0)
			if k < len(durs) {
				d = durs[k]
			}
			s.samples = append(s.samples, mp4Sample{off: off, size: sizes[k], t: t, dur: d})
			off += int64(sizes[k])
			t += uint64(d)
			k++
		}
	}
}

// moof reads a fragment's runs of samples of the track.
func (s *mp4Stream) moof(m box) {
	t := uint64(0)
	if n := len(s.samples); n > 0 {
		t = s.samples[n-1].t + uint64(s.samples[n-1].dur)
	}
	for _, tf := range children(s.r, m.start, m.end) {
		if tf.typ != "traf" {
			continue
		}
		kids := children(s.r, tf.start, tf.end)
		hd, ok := find(kids, "tfhd")
		if !ok {
			continue
		}
		p := hd.read(s.r)
		if len(p) < 8 || binary.BigEndian.Uint32(p[4:]) != s.track && s.track != 0 {
			continue
		}
		flags := uint32(p[1])<<16 | uint32(p[2])<<8 | uint32(p[3])
		base, dur, size := m.off, s.trexDur, s.trexSize
		q := p[8:]
		if flags&1 != 0 && len(q) >= 8 {
			base = int64(binary.BigEndian.Uint64(q))
			q = q[8:]
		}
		if flags&2 != 0 && len(q) >= 4 {
			q = q[4:]
		}
		if flags&8 != 0 && len(q) >= 4 {
			dur = binary.BigEndian.Uint32(q)
			q = q[4:]
		}
		if flags&0x10 != 0 && len(q) >= 4 {
			size = binary.BigEndian.Uint32(q)
		}
		if dt, ok := find(kids, "tfdt"); ok {
			p := dt.read(s.r)
			if len(p) >= 12 && p[0] == 1 {
				t = binary.BigEndian.Uint64(p[4:])
			} else if len(p) >= 8 {
				t = uint64(binary.BigEndian.Uint32(p[4:]))
			}
		}
		for _, tr := range kids {
			if tr.typ != "trun" {
				continue
			}
			p := tr.read(s.r)
			if len(p) < 8 {
				continue
			}
			fl := uint32(p[1])<<16 | uint32(p[2])<<8 | uint32(p[3])
			n := int(binary.BigEndian.Uint32(p[4:]))
			q := p[8:]
			off := base
			if fl&1 != 0 && len(q) >= 4 {
				off = base + int64(int32(binary.BigEndian.Uint32(q)))
				q = q[4:]
			}
			if fl&4 != 0 && len(q) >= 4 {
				q = q[4:]
			}
			for i := 0; i < n; i++ {
				d, sz := dur, size
				if fl&0x100 != 0 && len(q) >= 4 {
					d, q = binary.BigEndian.Uint32(q), q[4:]
				}
				if fl&0x200 != 0 && len(q) >= 4 {
					sz, q = binary.BigEndian.Uint32(q), q[4:]
				}
				if fl&0x400 != 0 && len(q) >= 4 {
					q = q[4:]
				}
				if fl&0x800 != 0 && len(q) >= 4 {
					q = q[4:]
				}
				s.samples = append(s.samples, mp4Sample{off: off, size: sz, t: t, dur: d})
				off += int64(sz)
				t += uint64(d)
			}
		}
	}
}

func (s *mp4Stream) Rate() int     { return s.rate }
func (s *mp4Stream) Channels() int { return s.ch }

func (s *mp4Stream) Duration() float64 {
	if s.duration > 0 {
		return float64(s.duration)/float64(s.timescale) - float64(s.skip)/float64(s.rate)
	}
	if _, done := s.r.Size(); !done {
		return nan
	}
	for s.nextBox() {
	}
	if n := len(s.samples); n > 0 {
		return float64(s.samples[n-1].t+uint64(s.samples[n-1].dur))/float64(s.timescale) - float64(s.skip)/float64(s.rate)
	}
	return nan
}

func (s *mp4Stream) Read(p []float32) (int, error) {
	return s.read(p, s.ch, func() ([]float32, error) {
		for s.i >= len(s.samples) {
			if !s.nextBox() {
				return nil, io.EOF
			}
		}
		sm := s.samples[s.i]
		s.i++
		f := make([]byte, sm.size)
		if _, err := s.r.ReadAt(f, sm.off); err != nil {
			return nil, io.EOF
		}
		out, err := s.frames.raw(f)
		if err != nil {
			return []float32{}, nil
		}
		return out, nil
	})
}

func (s *mp4Stream) Seek(t float64) error {
	target := uint64(max(0, (t+float64(s.skip)/float64(s.rate))*float64(s.timescale)))
	for {
		n := len(s.samples)
		if n > 0 && s.samples[n-1].t+uint64(s.samples[n-1].dur) > target || !s.nextBox() {
			break
		}
	}
	i := 0
	for i+1 < len(s.samples) && s.samples[i+1].t <= target {
		i++
	}
	if i >= len(s.samples) || s.samples[i].t+uint64(s.samples[i].dur) <= target {
		s.reset(0)
		s.i = len(s.samples)
		s.blocks.end = true
		return nil
	}
	k := max(0, i-1) // (a frame before, for the overlap)
	f, err := newAACFrames(s.rateIndex, s.ch)
	if err != nil {
		return err
	}
	s.frames, s.i = f, k
	skip := (target - s.samples[k].t) * uint64(s.rate) / uint64(s.timescale)
	s.reset(int(skip) * s.ch)
	return nil
}

func (s *mp4Stream) hasVideo() bool { return s.video }
