package h264

import (
	"slices"
	"sort"
)

// motion is a 4x4 block's inter prediction: for each list, its motion
// vector (quarter samples), reference index (-1: not used) and the
// picture that is (its id).
type motion struct {
	mv  [2][2]int16
	ref [2]int8
	pic [2]int32
}

const (
	unused = iota
	refShort
	refLong
)

type picture struct {
	id              int32
	y, cb, cr       []byte
	stride, cstride int
	mbW, mbH        int
	poc             int // PicOrderCnt: min(TopFieldOrderCnt, BottomFieldOrderCnt)
	top, bottom     int
	frameNum        int
	frameNumWrap    int
	longTermIdx     int
	ref             int  // unused, refShort, refLong
	waiting         bool // to be output
	nonExisting     bool
	mmco5           bool
	idr             bool
	mot             []motion // by macroblock, then 4x4 block (raster)
	intra           []bool   // by macroblock
	sps             *sps
	tag             any
}

// Frame is a decoded picture, in output order.
type Frame struct {
	// Width and Height are its (cropped) size.
	Width, Height int
	// Y, Cb and Cr are its planes (4:2:0), from the top-left sample shown;
	// rows are YStride and CStride apart.
	Y, Cb, Cr        []byte
	YStride, CStride int
	// FullRange says its samples use the full 0-255 range (else 16-235).
	FullRange bool
	// Matrix is its matrix_coefficients (1: BT.709; 5, 6: BT.601; 2:
	// not said).
	Matrix int
	// Tag is what was given with the access unit it came from (Tag).
	Tag any
}

// Decoder decodes an H.264 stream's NAL units into frames.
type Decoder struct {
	spss [32]*sps
	ppss [256]*pps

	cur     *picture
	curH    *sliceHeader
	mbs     []mbInfo
	nslices int
	slicePs []sliceParams // by slice number (deblocking)
	decoded int           // macroblocks decoded in cur

	dpb    []*picture // reference pictures and those waiting to be output
	out    []*Frame
	nextID int32

	// for POC and frame_num
	prevPocMsb, prevPocLsb        int
	prevFrameNumOffset            int
	prevFrameNum, prevRefFrameNum int
	frameNumOffset                int
	maxLongTermIdx                int // -1: no long-term frame indices
	tag                           any
	sps                           *sps // the active SPS
	needKey                       bool // waiting for an intra picture to start from
	scaleFor                      *pps
	scaleTab                      *scaleTabs
}

type sliceParams struct {
	disable        int
	alpha, beta    int
	chromaQPOffset [2]int
}

// NewDecoder makes a decoder.
func NewDecoder() *Decoder { return &Decoder{maxLongTermIdx: -1, needKey: true} }

// Tag sets what the frames of the access units decoded from now on carry
// (Frame.Tag): a time, say.
func (d *Decoder) Tag(t any) { d.tag = t }

// Decode decodes a NAL unit (without its start code or length).
func (d *Decoder) Decode(nal []byte) (err error) {
	if len(nal) < 1 {
		return nil
	}
	typ := int(nal[0] & 31)
	ref := int(nal[0]>>5) & 3
	switch typ {
	case 1, 5:
		return d.slice(nal, typ, ref)
	case 7:
		d.EndPicture()
		s, err := parseSPS(unescape(nal[1:]))
		if err != nil {
			return err
		}
		d.spss[s.id] = s
	case 8:
		d.EndPicture()
		p, err := parsePPS(unescape(nal[1:]), &d.spss)
		if err != nil {
			return err
		}
		d.ppss[p.id] = p
	case 6, 9, 10, 11:
		d.EndPicture()
	}
	return nil
}

// DecodeConfig reads an AVCDecoderConfigurationRecord (MP4's avcC): its
// parameter sets. It gives the length of the NAL units' lengths.
func (d *Decoder) DecodeConfig(b []byte) (lengthSize int, err error) {
	if len(b) < 7 || b[0] != 1 {
		return 0, ErrCorrupt
	}
	lengthSize = int(b[4]&3) + 1
	n := int(b[5] & 31)
	p := 6
	for k := 0; k < 2; k++ {
		for i := 0; i < n; i++ {
			if p+2 > len(b) {
				return 0, ErrCorrupt
			}
			l := int(b[p])<<8 | int(b[p+1])
			p += 2
			if p+l > len(b) {
				return 0, ErrCorrupt
			}
			if err := d.Decode(b[p : p+l]); err != nil {
				return 0, err
			}
			p += l
		}
		if k == 0 {
			if p >= len(b) {
				break
			}
			n = int(b[p])
			p++
		}
	}
	return lengthSize, nil
}

// DecodeSample decodes an access unit of NAL units each after its length
// (lengthSize bytes), as MP4 has them, and ends its picture.
func (d *Decoder) DecodeSample(b []byte, lengthSize int) error {
	var first error
	for len(b) >= lengthSize {
		l := 0
		for i := 0; i < lengthSize; i++ {
			l = l<<8 | int(b[i])
		}
		b = b[lengthSize:]
		if l > len(b) {
			return ErrCorrupt
		}
		if err := d.Decode(b[:l]); err != nil && first == nil {
			first = err
		}
		b = b[l:]
	}
	d.EndPicture()
	return first
}

// Frame gives the next frame in output order, if there's one.
func (d *Decoder) Frame() (*Frame, bool) {
	if len(d.out) == 0 {
		return nil, false
	}
	f := d.out[0]
	d.out = d.out[1:]
	return f, true
}

// Flush ends the stream: the frames still held back for reordering are
// output.
func (d *Decoder) Flush() {
	d.EndPicture()
	for d.bump() {
	}
	d.dpb = d.dpb[:0]
}

// Reset forgets the pictures decoded (as for a seek): decoding starts
// again at the next IDR picture.
func (d *Decoder) Reset() {
	d.cur, d.curH = nil, nil
	d.dpb, d.out = nil, nil
	d.maxLongTermIdx = -1
	d.needKey = true
}

func (d *Decoder) slice(nal []byte, typ, refIdc int) (err error) {
	rbsp := unescape(nal[1:])
	r := newBitReader(rbsp)
	h, err := parseSliceHeader(&r, typ, refIdc, &d.ppss)
	if err != nil {
		return err
	}
	if h.redundantPicCnt > 0 {
		return nil
	}
	if d.cur != nil && d.newPicture(h) {
		d.EndPicture()
	}
	if d.cur == nil {
		if d.needKey {
			if h.typ != sliceI {
				return nil // (wait for a picture to start from)
			}
			d.needKey = false
			d.prevRefFrameNum = h.frameNum
		}
		if err := d.startPicture(h); err != nil {
			return err
		}
	}
	defer recoverErr(&err)
	return d.decodeSlice(h, &r)
}

// newPicture says whether a slice starts a new picture (7.4.1.2.4).
func (d *Decoder) newPicture(h *sliceHeader) bool {
	c := d.curH
	switch {
	case h.frameNum != c.frameNum, h.ppsID != c.ppsID, (h.nalRefIdc == 0) != (c.nalRefIdc == 0),
		h.idr != c.idr, h.idr && h.idrPicID != c.idrPicID:
		return true
	case h.sps.pocType == 0 && (h.pocLsb != c.pocLsb || h.deltaPocBottom != c.deltaPocBottom):
		return true
	case h.sps.pocType == 1 && h.deltaPoc != c.deltaPoc:
		return true
	}
	return h.firstMb < len(d.mbs) && d.mbs[h.firstMb].slice != 0
}

func (d *Decoder) startPicture(h *sliceHeader) error {
	s := h.sps
	if d.sps != s {
		if d.sps != nil && (d.sps.mbW != s.mbW || d.sps.mbH != s.mbH) {
			d.Flush()
		}
		d.sps = s
	}
	maxFrameNum := 1 << s.log2MaxFrameNum
	if h.idr {
		d.prevRefFrameNum = 0
	} else if h.frameNum != d.prevRefFrameNum && h.frameNum != (d.prevRefFrameNum+1)%maxFrameNum {
		d.frameGap(h)
	}
	p := d.newPic(s)
	p.frameNum = h.frameNum
	p.idr = h.idr
	p.tag = d.tag
	d.cur, d.curH = p, h
	d.poc(h, p)
	n := s.mbW * s.mbH
	if cap(d.mbs) < n {
		d.mbs = make([]mbInfo, n)
	}
	d.mbs = d.mbs[:n]
	for i := range d.mbs {
		d.mbs[i].slice = 0
	}
	d.nslices = 0
	d.slicePs = d.slicePs[:0]
	d.decoded = 0
	return nil
}

func (d *Decoder) newPic(s *sps) *picture {
	d.nextID++
	w, h := s.mbW*16, s.mbH*16
	p := &picture{id: d.nextID, stride: w, cstride: w / 2, mbW: s.mbW, mbH: s.mbH, sps: s}
	p.y = make([]byte, w*h)
	p.cb = make([]byte, w*h/4)
	p.cr = make([]byte, w*h/4)
	p.mot = make([]motion, s.mbW*s.mbH*16)
	p.intra = make([]bool, s.mbW*s.mbH)
	return p
}

// frameGap makes the frames a gap in frame_num leaves out (8.2.5.2):
// "non-existing", as references go.
func (d *Decoder) frameGap(h *sliceHeader) {
	s := h.sps
	maxFrameNum := 1 << s.log2MaxFrameNum
	prev := d.refPic(func(p *picture) bool { return p.ref == refShort && p.frameNum == d.prevRefFrameNum })
	// (Only the last max_num_ref_frames of a long gap could stay
	// references: the rest are slid out at once, and not made.)
	start := (d.prevRefFrameNum + 1) % maxFrameNum
	if gap := (h.frameNum - start + maxFrameNum) % maxFrameNum; gap > max(s.maxRefFrames, 1) {
		start = (h.frameNum - max(s.maxRefFrames, 1) + maxFrameNum) % maxFrameNum
		for _, q := range d.dpb {
			if q.ref == refShort {
				q.ref = unused
			}
		}
		d.dropUnused()
	}
	for fn := start; fn != h.frameNum; fn = (fn + 1) % maxFrameNum {
		p := d.newPic(s)
		if prev != nil { // (what's shown if it's used after all)
			copy(p.y, prev.y)
			copy(p.cb, prev.cb)
			copy(p.cr, prev.cr)
		} else {
			for i := range p.cb {
				p.cb[i], p.cr[i] = 128, 128
			}
		}
		for i := range p.mot {
			p.mot[i].ref = [2]int8{-1, -1}
		}
		p.frameNum = fn
		p.nonExisting = true
		if prev != nil {
			p.poc, p.top, p.bottom = prev.poc, prev.top, prev.bottom
		}
		d.slidingWindow(s, fn)
		p.ref = refShort
		d.dpb = append(d.dpb, p)
		if d.prevFrameNum > fn {
			d.prevFrameNumOffset += maxFrameNum
		}
		d.prevRefFrameNum = fn
		d.prevFrameNum = fn
		prev = p
	}
}

func (d *Decoder) refPic(f func(*picture) bool) *picture {
	for _, p := range d.dpb {
		if p.ref != unused && f(p) {
			return p
		}
	}
	return nil
}

// poc works out the picture's order count (8.2.1).
func (d *Decoder) poc(h *sliceHeader, p *picture) {
	s := h.sps
	maxFrameNum := 1 << s.log2MaxFrameNum
	switch s.pocType {
	case 0:
		if h.idr {
			d.prevPocMsb, d.prevPocLsb = 0, 0
		}
		max := 1 << s.log2MaxPocLsb
		msb := d.prevPocMsb
		switch {
		case h.pocLsb < d.prevPocLsb && d.prevPocLsb-h.pocLsb >= max/2:
			msb += max
		case h.pocLsb > d.prevPocLsb && h.pocLsb-d.prevPocLsb > max/2:
			msb -= max
		}
		p.top = msb + h.pocLsb
		p.bottom = p.top + h.deltaPocBottom
		if h.nalRefIdc != 0 {
			d.prevPocMsb, d.prevPocLsb = msb, h.pocLsb
		}
	default:
		switch {
		case h.idr:
			d.frameNumOffset = 0
		case d.prevFrameNum > h.frameNum:
			d.frameNumOffset = d.prevFrameNumOffset + maxFrameNum
		default:
			d.frameNumOffset = d.prevFrameNumOffset
		}
		if s.pocType == 2 {
			t := 0
			if !h.idr {
				t = 2 * (d.frameNumOffset + h.frameNum)
				if h.nalRefIdc == 0 {
					t--
				}
			}
			p.top, p.bottom = t, t
			break
		}
		n := len(s.offsetRefFrame)
		abs := 0
		if n != 0 {
			abs = d.frameNumOffset + h.frameNum
		}
		if h.nalRefIdc == 0 && abs > 0 {
			abs--
		}
		expected := 0
		if abs > 0 {
			delta := 0
			for _, o := range s.offsetRefFrame {
				delta += o
			}
			cycle, in := (abs-1)/n, (abs-1)%n
			expected = cycle * delta
			for i := 0; i <= in; i++ {
				expected += s.offsetRefFrame[i]
			}
		}
		if h.nalRefIdc == 0 {
			expected += s.offsetNonRef
		}
		p.top = expected + h.deltaPoc[0]
		p.bottom = p.top + s.offsetTopBottom + h.deltaPoc[1]
	}
	p.poc = min(p.top, p.bottom)
}

// EndPicture finishes the picture being decoded, if any: it's filtered,
// marked as a reference, and goes out once its turn comes.
func (d *Decoder) EndPicture() {
	p, h := d.cur, d.curH
	if p == nil {
		return
	}
	d.cur, d.curH = nil, nil
	if d.decoded < len(d.mbs) {
		d.conceal(p)
	}
	d.deblock(p)
	s := h.sps
	// Reference marking (8.2.5).
	if h.nalRefIdc != 0 {
		d.mark(h, p)
	}
	// prev* for the next picture's POC and frame_num.
	if p.mmco5 {
		temp := p.poc
		p.top -= temp
		p.bottom -= temp
		p.poc = min(p.top, p.bottom)
		p.frameNum = 0 // (it counts as frame_num 0 from now on)
		d.prevPocMsb, d.prevPocLsb = 0, 0
		if h.nalRefIdc != 0 {
			d.prevPocLsb = p.top
		}
		d.prevFrameNumOffset, d.prevFrameNum, d.prevRefFrameNum = 0, 0, 0
	} else {
		d.prevFrameNumOffset = d.frameNumOffset
		d.prevFrameNum = h.frameNum
		if h.nalRefIdc != 0 {
			d.prevRefFrameNum = h.frameNum
		}
	}
	// Output (C.4.4, C.4.5.3).
	if h.idr || p.mmco5 {
		if h.idr && h.noOutputPrior {
			d.dpb = d.dpb[:0]
		} else {
			for d.bump() {
			}
		}
		d.dpb = slices.DeleteFunc(d.dpb, func(q *picture) bool { return q != p && q.ref == unused && !q.waiting })
	}
	p.waiting = true
	if !slices.Contains(d.dpb, p) {
		d.dpb = append(d.dpb, p)
	}
	reorder := d.reorder(s)
	for {
		n, held := 0, 0
		for _, q := range d.dpb {
			if q.waiting {
				n++
			}
			if q.waiting || q.ref != unused {
				held++
			}
		}
		if n > reorder || held > d.dpbSize(s) && n > 0 {
			d.bump()
			continue
		}
		break
	}
}

// reorder is how many frames can wait to be output.
func (d *Decoder) reorder(s *sps) int {
	switch {
	case s.maxReorder >= 0:
		return s.maxReorder
	case s.pocType == 2:
		return 0 // (output order is decoding order)
	}
	return d.dpbSize(s)
}

var maxDpbMbs = map[int]int{9: 396, 10: 396, 11: 900, 12: 2376, 13: 2376, 20: 2376, 21: 4752, 22: 8100, 30: 8100, 31: 18000, 32: 20480, 40: 32768, 41: 32768, 42: 34816, 50: 110400, 51: 184320, 52: 184320}

func (d *Decoder) dpbSize(s *sps) int {
	m, ok := maxDpbMbs[s.level]
	if !ok {
		m = 696320
	}
	n := min(m/(s.mbW*s.mbH), 16)
	if s.maxDecFrameBuffering >= 0 {
		n = s.maxDecFrameBuffering
	}
	return max(n, s.maxRefFrames, 1)
}

// bump outputs the waiting picture first in order (C.4.5.3): false if
// there's none.
func (d *Decoder) bump() bool {
	var first *picture
	for _, p := range d.dpb {
		if p.waiting && (first == nil || p.poc < first.poc) {
			first = p
		}
	}
	if first == nil {
		return false
	}
	first.waiting = false
	d.out = append(d.out, first.frame())
	if first.ref == unused {
		d.dpb = slices.DeleteFunc(d.dpb, func(q *picture) bool { return q == first })
	}
	return true
}

func (p *picture) frame() *Frame {
	s := p.sps
	c := s.crop
	f := &Frame{Width: p.mbW*16 - c[0] - c[1], Height: p.mbH*16 - c[2] - c[3], YStride: p.stride, CStride: p.cstride,
		FullRange: s.fullRange, Matrix: s.matrix, Tag: p.tag}
	f.Y = p.y[c[2]*p.stride+c[0]:]
	f.Cb = p.cb[c[2]/2*p.cstride+c[0]/2:]
	f.Cr = p.cr[c[2]/2*p.cstride+c[0]/2:]
	return f
}

// mark marks the reference pictures after a reference picture (8.2.5).
func (d *Decoder) mark(h *sliceHeader, p *picture) {
	s := h.sps
	if h.idr {
		for _, q := range d.dpb {
			q.ref = unused
		}
		d.dropUnused()
		if h.longTermRef {
			p.ref, p.longTermIdx, d.maxLongTermIdx = refLong, 0, 0
		} else {
			p.ref, d.maxLongTermIdx = refShort, -1
		}
		return
	}
	maxFrameNum := 1 << s.log2MaxFrameNum
	for _, q := range d.dpb {
		if q.ref == refShort {
			q.frameNumWrap = q.frameNum
			if q.frameNum > h.frameNum {
				q.frameNumWrap -= maxFrameNum
			}
		}
	}
	long := false
	if h.adaptive {
		for _, m := range h.mmcos {
			switch m.op {
			case 1:
				n := h.frameNum - m.diffPicNums
				for _, q := range d.dpb {
					if q.ref == refShort && q.frameNumWrap == n {
						q.ref = unused
					}
				}
			case 2:
				for _, q := range d.dpb {
					if q.ref == refLong && q.longTermIdx == m.longTermPicNum {
						q.ref = unused
					}
				}
			case 3:
				n := h.frameNum - m.diffPicNums
				var t *picture
				for _, q := range d.dpb {
					if q.ref == refShort && q.frameNumWrap == n {
						t = q
					}
				}
				for _, q := range d.dpb {
					if q.ref == refLong && q.longTermIdx == m.longTermFrameIdx && q != t {
						q.ref = unused
					}
				}
				if t != nil {
					t.ref, t.longTermIdx = refLong, m.longTermFrameIdx
				}
			case 4:
				d.maxLongTermIdx = m.maxLongTermFrameIdxPlus1 - 1
				for _, q := range d.dpb {
					if q.ref == refLong && q.longTermIdx > d.maxLongTermIdx {
						q.ref = unused
					}
				}
			case 5:
				for _, q := range d.dpb {
					q.ref = unused
				}
				d.maxLongTermIdx = -1
				p.mmco5 = true
			case 6:
				for _, q := range d.dpb {
					if q.ref == refLong && q.longTermIdx == m.longTermFrameIdx && q != p {
						q.ref = unused
					}
				}
				p.ref, p.longTermIdx = refLong, m.longTermFrameIdx
				long = true
			}
		}
	} else {
		d.slidingWindow(s, h.frameNum)
	}
	if !long {
		p.ref = refShort
	}
	// (A stream with too many references loses the oldest.)
	for {
		n := 0
		var oldest *picture
		for _, q := range d.dpb {
			if q.ref != unused && q != p {
				n++
				if q.ref == refShort && (oldest == nil || q.frameNumWrap < oldest.frameNumWrap) {
					oldest = q
				}
			}
		}
		if n < max(s.maxRefFrames, 1) || oldest == nil {
			break
		}
		oldest.ref = unused
	}
	d.dropUnused()
}

// slidingWindow unmarks the oldest short-term reference if the
// references are full (8.2.5.3).
func (d *Decoder) slidingWindow(s *sps, frameNum int) {
	maxFrameNum := 1 << s.log2MaxFrameNum
	n := 0
	var oldest *picture
	for _, q := range d.dpb {
		if q.ref == unused {
			continue
		}
		n++
		if q.ref == refShort {
			q.frameNumWrap = q.frameNum
			if q.frameNum > frameNum {
				q.frameNumWrap -= maxFrameNum
			}
			if oldest == nil || q.frameNumWrap < oldest.frameNumWrap {
				oldest = q
			}
		}
	}
	if n >= max(s.maxRefFrames, 1) && oldest != nil {
		oldest.ref = unused
	}
	d.dropUnused()
}

func (d *Decoder) dropUnused() {
	d.dpb = slices.DeleteFunc(d.dpb, func(q *picture) bool { return q != d.cur && q.ref == unused && !q.waiting })
}

// refLists makes a slice's reference picture lists (8.2.4).
func (d *Decoder) refLists(h *sliceHeader) (lists [2][]*picture) {
	if h.typ == sliceI {
		return
	}
	s := h.sps
	maxFrameNum := 1 << s.log2MaxFrameNum
	var short, long []*picture
	for _, q := range d.dpb {
		switch q.ref {
		case refShort:
			q.frameNumWrap = q.frameNum
			if q.frameNum > h.frameNum {
				q.frameNumWrap -= maxFrameNum
			}
			short = append(short, q)
		case refLong:
			long = append(long, q)
		}
	}
	sort.SliceStable(long, func(i, j int) bool { return long[i].longTermIdx < long[j].longTermIdx })
	cur := d.cur.poc
	if h.typ == sliceP {
		sort.SliceStable(short, func(i, j int) bool { return short[i].frameNumWrap > short[j].frameNumWrap })
		lists[0] = append(append([]*picture{}, short...), long...)
	} else {
		var before, after []*picture
		for _, q := range short {
			if q.poc <= cur {
				before = append(before, q)
			} else {
				after = append(after, q)
			}
		}
		sort.SliceStable(before, func(i, j int) bool { return before[i].poc > before[j].poc })
		sort.SliceStable(after, func(i, j int) bool { return after[i].poc < after[j].poc })
		lists[0] = append(append(append([]*picture{}, before...), after...), long...)
		lists[1] = append(append(append([]*picture{}, after...), before...), long...)
		if len(lists[1]) > 1 && slices.Equal(lists[0], lists[1]) {
			lists[1][0], lists[1][1] = lists[1][1], lists[1][0]
		}
	}
	for l := 0; l < 2; l++ {
		n := h.numRefIdxActive[l]
		if len(lists[l]) > n {
			lists[l] = lists[l][:n]
		}
		for len(lists[l]) < n {
			lists[l] = append(lists[l], nil)
		}
		// Modification (8.2.4.3).
		pred := h.frameNum
		idx := 0
		for _, m := range h.refMods[l] {
			var t *picture
			if m.idc < 2 {
				if m.idc == 0 {
					pred -= m.val + 1
					if pred < 0 {
						pred += maxFrameNum
					}
				} else {
					pred += m.val + 1
					if pred >= maxFrameNum {
						pred -= maxFrameNum
					}
				}
				num := pred
				if num > h.frameNum {
					num -= maxFrameNum
				}
				for _, q := range short {
					if q.frameNumWrap == num {
						t = q
					}
				}
			} else {
				for _, q := range long {
					if q.longTermIdx == m.val {
						t = q
					}
				}
			}
			if idx >= n {
				break
			}
			ls := append(append(append([]*picture{}, lists[l][:idx]...), t), lists[l][idx:]...)
			k := idx + 1
			for c := idx + 1; c < len(ls); c++ {
				if ls[c] != t || t == nil {
					ls[k] = ls[c]
					k++
				}
			}
			lists[l] = ls[:n]
			idx++
		}
	}
	return
}
