package h264

// Slice data and macroblocks (7.3.4, 7.3.5), motion vector prediction
// (8.4.1).

const (
	mbI4 = iota + 1 // I_NxN, 4x4 transforms
	mbI8            // I_NxN, 8x8 transforms
	mbI16
	mbPCM
	mbP // P inter, not skipped
	mbB // B inter, not skipped or direct
	mbPSkip
	mbBSkip
	mbBDirect // B_Direct_16x16
)

// mbInfo is what a decoded macroblock leaves for its neighbours (and
// the deblocking filter).
type mbInfo struct {
	slice  int32 // slice number + 1 (0: not decoded)
	kind   uint8
	cbp    uint8     // CodedBlockPatternLuma | CodedBlockPatternChroma<<4
	t8     bool      // transform_size_8x8_flag
	qp     int8      // QPY
	cmode  uint8     // intra_chroma_pred_mode
	direct uint8     // 8x8 blocks predicted in direct mode (bits)
	dcbf   uint8     // coded DC blocks: 1 luma, 2 Cb, 4 Cr
	nz     [24]uint8 // levels not 0 by 4x4 block: luma (raster), Cb, Cr
	modes  [16]int8  // Intra4x4/8x8PredMode by 4x4 block (raster)
	mvd    [2][16][2]uint8
	mot    [16]motion
}

func (m *mbInfo) intra() bool { return m.kind <= mbPCM }
func (m *mbInfo) skip() bool  { return m.kind == mbPSkip || m.kind == mbBSkip }

type sliceDec struct {
	d     *Decoder
	h     *sliceHeader
	sps   *sps
	pps   *pps
	pic   *picture
	r     *bitReader
	cabac bool
	cb    cabacDec
	num   int32
	lists [2][]*picture
	mbW   int

	addr, mbX, mbY int
	mb             *mbInfo
	mbA, mbB       *mbInfo // left, above (nil: not available)
	mbC, mbD       *mbInfo // above right, above left
	qp             int
	lastDQ         int
	done           uint16 // 4x4 blocks whose motion is worked out

	// the macroblock's levels (raster order)
	lv  [16][16]int32
	lv8 [4][64]int32
	dc  [16]int32
	cdc [2][4]int32
	cac [2][4][16]int32

	scale4 *[6][6][16]int32 // LevelScale4x4 by list, qP%6
	scale8 *[2][6][64]int32

	// direct prediction
	spatialDone bool
	spatialRef  [2]int
	spatialMv   [2][2]int16
	spatialZero bool
	implicit    [32][32]int // implicit bi-prediction's w1 (w0 = 64-w1)
}

func (d *Decoder) decodeSlice(h *sliceHeader, r *bitReader) error {
	d.nslices++
	s := &sliceDec{d: d, h: h, sps: h.sps, pps: h.pps, pic: d.cur, r: r, cabac: h.pps.cabac, num: int32(d.nslices), mbW: h.sps.mbW}
	d.slicePs = append(d.slicePs, sliceParams{h.disableDeblock, h.alphaOffset, h.betaOffset, h.pps.chromaQPOffset})
	s.lists = d.refLists(h)
	s.scale4, s.scale8 = d.scales(h.pps)
	if h.typ == sliceB && h.pps.weightedBipred == 2 {
		s.implicitWeights()
	}
	s.qp = h.qp
	n := len(d.mbs)
	addr := h.firstMb
	if s.cabac {
		r.align()
		s.cb.start(r, h.typ, h.cabacInitIdc, h.qp)
		for {
			if addr >= n {
				return ErrCorrupt
			}
			s.setMb(addr)
			if h.typ != sliceI && s.cabacSkip() {
				s.skipMB()
			} else {
				s.macroblock()
			}
			d.decoded++
			addr++
			if s.cb.terminate() == 1 {
				return nil
			}
		}
	}
	for {
		if h.typ != sliceI {
			run := r.uei(n)
			for k := 0; k < run; k++ {
				if addr >= n {
					return ErrCorrupt
				}
				s.setMb(addr)
				s.skipMB()
				d.decoded++
				addr++
			}
			if run > 0 && !r.more() {
				return nil
			}
		}
		if addr >= n {
			return ErrCorrupt
		}
		s.setMb(addr)
		s.macroblock()
		d.decoded++
		addr++
		if !r.more() {
			return nil
		}
	}
}

func (s *sliceDec) setMb(addr int) {
	s.addr = addr
	s.mbX, s.mbY = addr%s.mbW, addr/s.mbW
	s.mb = &s.d.mbs[addr]
	*s.mb = mbInfo{slice: s.num}
	s.mbA = s.mbAt(-1, 0)
	s.mbB = s.mbAt(0, -1)
	s.mbC = s.mbAt(1, -1)
	s.mbD = s.mbAt(-1, -1)
	s.done = 0
	s.spatialDone = false
	for i := range s.mb.mot {
		s.mb.mot[i].ref = [2]int8{-1, -1}
	}
}

func (s *sliceDec) mbAt(dx, dy int) *mbInfo {
	x, y := s.mbX+dx, s.mbY+dy
	if x < 0 || y < 0 || x >= s.mbW {
		return nil
	}
	m := &s.d.mbs[y*s.mbW+x]
	if m.slice != s.num {
		return nil
	}
	return m
}

// nb is the macroblock with the luma sample at (x, y) relative to the
// current one's top-left (-1 ≤ x ≤ 16, -1 ≤ y ≤ 15), and the sample's
// place in it; nil if it's not available.
func (s *sliceDec) nb(x, y int) (*mbInfo, int, int) {
	switch {
	case y < 0:
		switch {
		case x < 0:
			return s.mbD, x + 16, y + 16
		case x < 16:
			return s.mbB, x, y + 16
		default:
			return s.mbC, x - 16, y + 16
		}
	case x < 0:
		return s.mbA, x + 16, y
	case x < 16:
		return s.mb, x, y
	}
	return nil, 0, 0
}

// ---- skipped macroblocks

func (s *sliceDec) skipMB() {
	m := s.mb
	m.qp = int8(s.qp)
	s.lastDQ = 0
	if s.h.typ == sliceB {
		m.kind = mbBSkip
		m.direct = 15
		for i := 0; i < 4; i++ {
			s.directBlock(i)
		}
	} else {
		m.kind = mbPSkip
		var mv [2]int16
		a, refA, mvA := s.nbMotion(0, -1, 0)
		b, refB, mvB := s.nbMotion(0, 0, -1)
		if a && b && !(refA == 0 && mvA == [2]int16{}) && !(refB == 0 && mvB == [2]int16{}) {
			mv = s.mvPred(0, 0, 0, 0, 16, 16, 0, 0)
		}
		s.setMotion(0, 0, 16, 16, 0, 0, mv)
	}
	s.inter()
}

// ---- macroblock_layer

func (s *sliceDec) macroblock() {
	var t int
	if s.cabac {
		t = s.cabacMbType()
	} else {
		t = s.r.uei(48)
	}
	switch s.h.typ {
	case sliceI:
		if t > 25 {
			panic(ErrCorrupt)
		}
		s.intraMB(t)
	case sliceP:
		if t >= 5 {
			if t-5 > 25 {
				panic(ErrCorrupt)
			}
			s.intraMB(t - 5)
			return
		}
		s.interMB(t)
	default:
		if t >= 23 {
			if t-23 > 25 {
				panic(ErrCorrupt)
			}
			s.intraMB(t - 23)
			return
		}
		s.interMB(t)
	}
}

func (s *sliceDec) intraMB(t int) {
	m := s.mb
	r := s.r
	if t == 25 {
		s.pcm()
		return
	}
	i16mode := 0
	if t == 0 {
		m.kind = mbI4
		if s.pps.transform8x8 {
			if s.cabac && s.cabacT8x8() || !s.cabac && r.flag() {
				m.kind, m.t8 = mbI8, true
			}
		}
		n, step := 16, 1
		if m.t8 {
			n, step = 4, 4
		}
		for k := 0; k < n; k++ {
			blk := k * step
			x4, y4 := blkX[blk]/4, blkY[blk]/4
			var rem int
			if s.cabac {
				rem = s.cabacIntraMode()
			} else if r.flag() {
				rem = -1
			} else {
				rem = int(r.u(3))
			}
			pred := s.predIntraMode(x4, y4)
			mode := pred
			if rem >= 0 {
				mode = rem
				if rem >= pred {
					mode++
				}
			}
			m.modes[y4*4+x4] = int8(mode)
			if m.t8 {
				m.modes[y4*4+x4+1], m.modes[y4*4+x4+4], m.modes[y4*4+x4+5] = int8(mode), int8(mode), int8(mode)
			}
		}
	} else {
		m.kind = mbI16
		i16mode = (t - 1) % 4
		m.cbp = uint8(((t-1)/4%3)<<4 | 15*b2i(t >= 13))
	}
	if s.cabac {
		m.cmode = uint8(s.cabacChromaPredMode())
	} else {
		m.cmode = uint8(r.uei(3))
	}
	if m.kind != mbI16 {
		if s.cabac {
			m.cbp = uint8(s.cabacCBP())
		} else {
			m.cbp = intraCBP[r.uei(47)]
		}
	}
	s.residual()
	s.intraPredict(i16mode)
}

// predIntraMode is the predicted Intra4x4PredMode (or Intra8x8PredMode)
// of the 4x4 (or 8x8) block whose top-left 4x4 block is at (x4, y4).
func (s *sliceDec) predIntraMode(x4, y4 int) int {
	ma, xa, ya := s.nb(x4*4-1, y4*4)
	mb, xb, yb := s.nb(x4*4, y4*4-1)
	if ma == nil || mb == nil || s.pps.constrainedIntra && (!ma.intra() || !mb.intra()) {
		return 2
	}
	a, b := 2, 2
	if ma.kind == mbI4 || ma.kind == mbI8 {
		a = int(ma.modes[ya/4*4+xa/4])
	}
	if mb.kind == mbI4 || mb.kind == mbI8 {
		b = int(mb.modes[yb/4*4+xb/4])
	}
	return min(a, b)
}

func (s *sliceDec) pcm() {
	m := s.mb
	m.kind = mbPCM
	m.cbp = 0x2f
	m.dcbf = 7
	m.qp = int8(s.qp)
	s.lastDQ = 0
	for i := range m.nz {
		m.nz[i] = 16
	}
	r := s.r
	r.align()
	p := s.pic
	x, y := s.mbX*16, s.mbY*16
	for j := 0; j < 16; j++ {
		for i := 0; i < 16; i++ {
			p.y[(y+j)*p.stride+x+i] = uint8(r.u(8))
		}
	}
	for _, pl := range [][]byte{p.cb, p.cr} {
		for j := 0; j < 8; j++ {
			for i := 0; i < 8; i++ {
				pl[(y/2+j)*p.cstride+x/2+i] = uint8(r.u(8))
			}
		}
	}
	p.intra[s.addr] = true
	s.saveMotion()
	if s.cabac {
		s.cb.engine()
	}
}

// part is a (sub-)macroblock partition: where (luma samples), which
// lists it predicts from (bits), its reference indices and mvds.
type part struct {
	x, y, w, h int
	pred       int
	ref        [2]int
	mvd        [2][2]int
}

var bPartPred = [18][2]int{{1, 1}, {1, 1}, {2, 2}, {2, 2}, {1, 2}, {1, 2}, {2, 1}, {2, 1}, {1, 3}, {1, 3}, {2, 3}, {2, 3}, {3, 1}, {3, 1}, {3, 2}, {3, 2}, {3, 3}, {3, 3}}

// subMb is a sub_mb_type's partitions: how many, their size, and the
// lists (bits; 0: direct).
var subMbP = [4][4]int{{1, 8, 8, 1}, {2, 8, 4, 1}, {2, 4, 8, 1}, {4, 4, 4, 1}}
var subMbB = [13][4]int{{4, 4, 4, 0}, {1, 8, 8, 1}, {1, 8, 8, 2}, {1, 8, 8, 3}, {2, 8, 4, 1}, {2, 4, 8, 1}, {2, 8, 4, 2}, {2, 4, 8, 2}, {2, 8, 4, 3}, {2, 4, 8, 3}, {4, 4, 4, 1}, {4, 4, 4, 2}, {4, 4, 4, 3}}

const (
	shape16x16 = iota
	shape16x8
	shape8x16
)

func (s *sliceDec) interMB(t int) {
	m := s.mb
	r := s.r
	b := s.h.typ == sliceB
	m.kind = mbP
	if b {
		m.kind = mbB
	}
	noSmall := true // noSubMbPartSizeLessThan8x8Flag
	switch {
	case b && t == 0:
		m.kind = mbBDirect
		m.direct = 15
		for i := 0; i < 4; i++ {
			s.directBlock(i)
		}
		noSmall = s.sps.direct8x8
	case !b && t >= 3 || b && t == 22:
		var subs [4]int
		var parts [4][4]part
		for i := 0; i < 4; i++ {
			if s.cabac {
				subs[i] = s.cabacSubMbType()
			} else if b {
				subs[i] = s.r.uei(12)
			} else {
				subs[i] = s.r.uei(3)
			}
			var sub [4]int
			if !b {
				sub = subMbP[subs[i]]
			} else {
				sub = subMbB[subs[i]]
				if sub[3] == 0 {
					m.direct |= 1 << i
					if !s.sps.direct8x8 {
						noSmall = false
					}
					continue
				}
			}
			if sub[0] > 1 {
				noSmall = false
			}
			x0, y0 := i&1*8, i>>1*8
			for j := 0; j < sub[0]; j++ {
				p := &parts[i][j]
				p.w, p.h, p.pred = sub[1], sub[2], sub[3]
				p.x, p.y = x0, y0
				if p.w == 8 {
					p.y += j * 4
				} else if p.h == 8 {
					p.x += j * 4
				} else {
					p.x += j & 1 * 4
					p.y += j >> 1 * 4
				}
			}
		}
		for l := 0; l < 2; l++ {
			for i := 0; i < 4; i++ {
				if m.direct>>i&1 != 0 {
					continue
				}
				p0 := &parts[i][0]
				if p0.pred>>l&1 == 0 {
					continue
				}
				ref := 0
				if s.h.numRefIdxActive[l] > 1 && !(!b && t == 4) {
					ref = s.readRef(l, p0.x, p0.y)
				}
				n := 0
				if b {
					n = subMbB[subs[i]][0]
				} else {
					n = subMbP[subs[i]][0]
				}
				for j := 0; j < n; j++ {
					parts[i][j].ref[l] = ref
				}
				s.fillRef(l, i&1*8, i>>1*8, 8, 8, ref)
			}
		}
		for l := 0; l < 2; l++ {
			for i := 0; i < 4; i++ {
				if m.direct>>i&1 != 0 {
					continue
				}
				for j := 0; j < 4; j++ {
					p := &parts[i][j]
					if p.w == 0 || p.pred>>l&1 == 0 {
						continue
					}
					s.readMvd(l, p)
				}
			}
		}
		for i := 0; i < 4; i++ {
			if m.direct>>i&1 != 0 {
				s.directBlock(i)
				continue
			}
			for j := 0; j < 4; j++ {
				if p := &parts[i][j]; p.w != 0 {
					s.partMotion(p, shape16x16, 0)
				}
			}
		}
	default:
		var parts [2]part
		n, shape := 1, shape16x16
		switch {
		case !b && t == 0:
			parts[0] = part{w: 16, h: 16, pred: 1}
		case !b:
			n = 2
			if t == 1 {
				shape = shape16x8
				parts[0] = part{w: 16, h: 8, pred: 1}
				parts[1] = part{y: 8, w: 16, h: 8, pred: 1}
			} else {
				shape = shape8x16
				parts[0] = part{w: 8, h: 16, pred: 1}
				parts[1] = part{x: 8, w: 8, h: 16, pred: 1}
			}
		case t <= 3:
			parts[0] = part{w: 16, h: 16, pred: t}
		default:
			n = 2
			pp := bPartPred[t-4]
			if t%2 == 0 {
				shape = shape16x8
				parts[0] = part{w: 16, h: 8, pred: pp[0]}
				parts[1] = part{y: 8, w: 16, h: 8, pred: pp[1]}
			} else {
				shape = shape8x16
				parts[0] = part{w: 8, h: 16, pred: pp[0]}
				parts[1] = part{x: 8, w: 8, h: 16, pred: pp[1]}
			}
		}
		for l := 0; l < 2; l++ {
			for i := 0; i < n; i++ {
				p := &parts[i]
				if p.pred>>l&1 == 0 {
					continue
				}
				if s.h.numRefIdxActive[l] > 1 {
					p.ref[l] = s.readRef(l, p.x, p.y)
				}
				s.fillRef(l, p.x, p.y, p.w, p.h, p.ref[l])
			}
		}
		for l := 0; l < 2; l++ {
			for i := 0; i < n; i++ {
				if p := &parts[i]; p.pred>>l&1 != 0 {
					s.readMvd(l, p)
				}
			}
		}
		for i := 0; i < n; i++ {
			s.partMotion(&parts[i], shape, i)
		}
	}
	if s.cabac {
		m.cbp = uint8(s.cabacCBP())
	} else {
		m.cbp = interCBP[r.uei(47)]
	}
	if m.cbp&15 != 0 && s.pps.transform8x8 && noSmall {
		m.t8 = s.cabac && s.cabacT8x8() || !s.cabac && r.flag()
	}
	s.residual()
	s.inter()
}

func (s *sliceDec) readRef(l, x, y int) int {
	var ref int
	if s.cabac {
		ref = s.cabacRefIdx(l, x/4, y/4)
	} else {
		ref = s.r.te(s.h.numRefIdxActive[l] - 1)
	}
	if ref >= s.h.numRefIdxActive[l] {
		panic(ErrCorrupt)
	}
	return ref
}

func (s *sliceDec) fillRef(l, x, y, w, h, ref int) {
	for j := y / 4; j < (y+h)/4; j++ {
		for i := x / 4; i < (x+w)/4; i++ {
			s.mb.mot[j*4+i].ref[l] = int8(ref)
		}
	}
}

func (s *sliceDec) readMvd(l int, p *part) {
	if s.cabac {
		p.mvd[l][0] = s.cabacMvd(l, 0, p.x/4, p.y/4)
		p.mvd[l][1] = s.cabacMvd(l, 1, p.x/4, p.y/4)
	} else {
		p.mvd[l][0] = s.r.se()
		p.mvd[l][1] = s.r.se()
	}
	ax, ay := uint8(min(abs(p.mvd[l][0]), 64)), uint8(min(abs(p.mvd[l][1]), 64))
	for j := p.y / 4; j < (p.y+p.h)/4; j++ {
		for i := p.x / 4; i < (p.x+p.w)/4; i++ {
			s.mb.mvd[l][j*4+i] = [2]uint8{ax, ay}
		}
	}
}

// refCond is ref_idx's condTermFlagN for the 4x4 block at (x, y) (in 4x4
// blocks, relative to the current macroblock).
func (s *sliceDec) refCond(l, x, y int) bool {
	m, xn, yn := s.nb(x*4, y*4)
	if m == nil || m.skip() || m.intra() {
		return false
	}
	i := yn/4*4 + xn/4
	if m.direct>>(yn/8*2+xn/8)&1 != 0 {
		return false
	}
	return m.mot[i].ref[l] > 0
}

func (s *sliceDec) mvdAbs(l, comp, x, y int) int {
	m, xn, yn := s.nb(x*4, y*4)
	if m == nil {
		return 0
	}
	return int(m.mvd[l][yn/4*4+xn/4][comp])
}

// partMotion works out a partition's motion vectors (mvp + mvd).
func (s *sliceDec) partMotion(p *part, shape, idx int) {
	var mo [2][2]int16
	for l := 0; l < 2; l++ {
		if p.pred>>l&1 == 0 {
			continue
		}
		mvp := s.mvPred(l, p.ref[l], p.x, p.y, p.w, p.h, shape, idx)
		mo[l] = [2]int16{int16(int(mvp[0]) + p.mvd[l][0]), int16(int(mvp[1]) + p.mvd[l][1])}
	}
	r0, r1 := -1, -1
	if p.pred&1 != 0 {
		r0 = p.ref[0]
	}
	if p.pred&2 != 0 {
		r1 = p.ref[1]
	}
	s.setMotion2(p.x, p.y, p.w, p.h, [2]int{r0, r1}, mo)
}

func (s *sliceDec) setMotion(x, y, w, h, l, ref int, mv [2]int16) {
	var refs [2]int
	var mvs [2][2]int16
	refs[l], refs[1-l] = ref, -1
	mvs[l] = mv
	s.setMotion2(x, y, w, h, refs, mvs)
}

func (s *sliceDec) setMotion2(x, y, w, h int, refs [2]int, mvs [2][2]int16) {
	var mo motion
	for l := 0; l < 2; l++ {
		mo.ref[l] = int8(refs[l])
		if refs[l] >= 0 {
			mo.mv[l] = mvs[l]
			if refs[l] < len(s.lists[l]) && s.lists[l][refs[l]] != nil {
				mo.pic[l] = s.lists[l][refs[l]].id
			}
		}
	}
	for j := y / 4; j < (y+h)/4; j++ {
		for i := x / 4; i < (x+w)/4; i++ {
			s.mb.mot[j*4+i] = mo
			s.done |= 1 << (j*4 + i)
		}
	}
}

// nbMotion is the motion of list l at luma sample (x, y) relative to the
// current macroblock: whether it's available, its reference index (-1:
// not used, intra) and motion vector.
func (s *sliceDec) nbMotion(l, x, y int) (bool, int, [2]int16) {
	m, xn, yn := s.nb(x, y)
	if m == nil {
		return false, -1, [2]int16{}
	}
	i := yn/4*4 + xn/4
	if m == s.mb && s.done>>i&1 == 0 {
		return false, -1, [2]int16{}
	}
	mo := &m.mot[i]
	if mo.ref[l] < 0 {
		return true, -1, [2]int16{}
	}
	return true, int(mo.ref[l]), mo.mv[l]
}

// mvPred is the motion vector predicted for a partition (8.4.1.3).
func (s *sliceDec) mvPred(l, ref, x, y, w, h, shape, idx int) [2]int16 {
	aAv, refA, mvA := s.nbMotion(l, x-1, y)
	bAv, refB, mvB := s.nbMotion(l, x, y-1)
	cAv, refC, mvC := s.nbMotion(l, x+w, y-1)
	if !cAv {
		cAv, refC, mvC = s.nbMotion(l, x-1, y-1)
	}
	switch shape {
	case shape16x8:
		if idx == 0 && refB == ref {
			return mvB
		}
		if idx == 1 && refA == ref {
			return mvA
		}
	case shape8x16:
		if idx == 0 && refA == ref {
			return mvA
		}
		if idx == 1 && refC == ref {
			return mvC
		}
	}
	if !bAv && !cAv && aAv {
		mvB, mvC, refB, refC = mvA, mvA, refA, refA
	}
	switch {
	case refA == ref && refB != ref && refC != ref:
		return mvA
	case refA != ref && refB == ref && refC != ref:
		return mvB
	case refA != ref && refB != ref && refC == ref:
		return mvC
	}
	return [2]int16{median(mvA[0], mvB[0], mvC[0]), median(mvA[1], mvB[1], mvC[1])}
}

func median(a, b, c int16) int16 {
	return max(min(a, b), min(max(a, b), c))
}

// ---- direct prediction (8.4.1.2)

// colocated is the motion of the co-located 4x4 block of the one at
// raster index i: mvCol, refIdxCol (-1: intra) and the picture it refers
// to.
func (s *sliceDec) colocated(i int) ([2]int16, int, int32) {
	col := s.lists[1][0]
	if col == nil || col.intra[s.addr] {
		return [2]int16{}, -1, 0
	}
	if s.sps.direct8x8 {
		x, y := i%4, i/4
		i = y/2*3*4 + x/2*3
	}
	mo := &col.mot[s.addr*16+i]
	if mo.ref[0] >= 0 {
		return mo.mv[0], int(mo.ref[0]), mo.pic[0]
	}
	if mo.ref[1] >= 0 {
		return mo.mv[1], int(mo.ref[1]), mo.pic[1]
	}
	return [2]int16{}, -1, 0
}

// directBlock works out the motion of 8x8 block b, predicted in direct
// mode.
func (s *sliceDec) directBlock(b int) {
	x0, y0 := b&1*2, b>>1*2
	if len(s.lists[1]) == 0 {
		panic(ErrCorrupt)
	}
	if s.h.directSpatial {
		s.spatialDirect()
		col := s.lists[1][0]
		for j := y0; j < y0+2; j++ {
			for i := x0; i < x0+2; i++ {
				var mvs [2][2]int16
				refs := s.spatialRef
				if !s.spatialZero {
					mvCol, refCol, _ := s.colocated(j*4 + i)
					colZero := col != nil && col.ref == refShort && refCol == 0 && mvCol[0] >= -1 && mvCol[0] <= 1 && mvCol[1] >= -1 && mvCol[1] <= 1
					for l := 0; l < 2; l++ {
						if refs[l] > 0 || refs[l] == 0 && !colZero {
							mvs[l] = s.spatialMv[l]
						}
					}
				}
				s.setMotion2(i*4, j*4, 4, 4, refs, mvs)
			}
		}
		return
	}
	// Temporal.
	pic1 := s.lists[1][0]
	for j := y0; j < y0+2; j++ {
		for i := x0; i < x0+2; i++ {
			mvCol, refCol, picCol := s.colocated(j*4 + i)
			ref0 := 0
			if refCol >= 0 {
				for k, q := range s.lists[0] {
					if q != nil && q.id == picCol {
						ref0 = k
						break
					}
				}
			}
			pic0 := s.lists[0][ref0]
			var mv0, mv1 [2]int16
			if pic0 == nil || pic1 == nil {
				mv0 = mvCol
			} else {
				tb := clip3(-128, 127, s.pic.poc-pic0.poc)
				td := clip3(-128, 127, pic1.poc-pic0.poc)
				if td == 0 || pic0.ref == refLong {
					mv0 = mvCol
				} else {
					tx := (16384 + abs(td/2)) / td
					dsf := clip3(-1024, 1023, (tb*tx+32)>>6)
					for c := 0; c < 2; c++ {
						mv0[c] = int16((dsf*int(mvCol[c]) + 128) >> 8)
						mv1[c] = mv0[c] - mvCol[c]
					}
				}
			}
			s.setMotion2(i*4, j*4, 4, 4, [2]int{ref0, 0}, [2][2]int16{mv0, mv1})
		}
	}
}

// spatialDirect works out the macroblock's spatial direct prediction's
// reference indices and motion vectors (8.4.1.2.2), once.
func (s *sliceDec) spatialDirect() {
	if s.spatialDone {
		return
	}
	s.spatialDone = true
	done := s.done
	s.done = 0 // (as for the macroblock as a whole)
	for l := 0; l < 2; l++ {
		_, refA, _ := s.nbMotion(l, -1, 0)
		_, refB, _ := s.nbMotion(l, 0, -1)
		cAv, refC, _ := s.nbMotion(l, 16, -1)
		if !cAv {
			_, refC, _ = s.nbMotion(l, -1, -1)
		}
		s.spatialRef[l] = minPositive(refA, minPositive(refB, refC))
	}
	s.spatialZero = false
	if s.spatialRef[0] < 0 && s.spatialRef[1] < 0 {
		s.spatialRef = [2]int{0, 0}
		s.spatialZero = true
	} else {
		for l := 0; l < 2; l++ {
			s.spatialMv[l] = [2]int16{}
			if s.spatialRef[l] >= 0 {
				s.spatialMv[l] = s.mvPred(l, s.spatialRef[l], 0, 0, 16, 16, shape16x16, 0)
			}
		}
	}
	s.done = done
}

func minPositive(a, b int) int {
	if a >= 0 && b >= 0 {
		return min(a, b)
	}
	return max(a, b)
}

// implicitWeights works out implicit bi-prediction's weights (8.4.2.3.1).
func (s *sliceDec) implicitWeights() {
	cur := s.pic.poc
	for i, p0 := range s.lists[0] {
		for j, p1 := range s.lists[1] {
			w := 32
			if p0 != nil && p1 != nil && p0.ref != refLong && p1.ref != refLong {
				tb := clip3(-128, 127, cur-p0.poc)
				td := clip3(-128, 127, p1.poc-p0.poc)
				if td != 0 {
					tx := (16384 + abs(td/2)) / td
					dsf := clip3(-1024, 1023, (tb*tx+32)>>6)
					if dsf>>2 >= -64 && dsf>>2 <= 128 {
						w = dsf >> 2
					}
				}
			}
			s.implicit[i][j] = w
		}
	}
}

// saveMotion keeps the macroblock's motion in the picture (for later
// pictures' direct prediction).
func (s *sliceDec) saveMotion() {
	copy(s.pic.mot[s.addr*16:], s.mb.mot[:])
}

// ---- residual (7.3.5.3)

var blkX = [16]int{0, 4, 0, 4, 8, 12, 8, 12, 0, 4, 0, 4, 8, 12, 8, 12}
var blkY = [16]int{0, 0, 4, 4, 0, 0, 4, 4, 8, 8, 12, 12, 8, 8, 12, 12}

func (s *sliceDec) residual() {
	m := s.mb
	if m.cbp == 0 && m.kind != mbI16 {
		s.lastDQ = 0
		m.qp = int8(s.qp)
		return
	}
	var dq int
	if s.cabac {
		dq = s.cabacQPDelta()
	} else {
		dq = s.r.se()
	}
	if dq < -26 || dq > 25 {
		panic(ErrCorrupt)
	}
	s.lastDQ = dq
	s.qp = (s.qp + dq + 52) % 52
	m.qp = int8(s.qp)
	var lv [64]int32
	if m.kind == mbI16 {
		clear(lv[:16])
		var n int
		if s.cabac {
			n = s.cabacResidual(lv[:16], catLumaDC, s.cbfInc(catLumaDC, 0, 0, 0))
		} else {
			n = cavlcResidual(s.r, lv[:16], 16, s.nC(0, 0, 0))
		}
		if n > 0 {
			m.dcbf |= 1
		}
		for k := 0; k < 16; k++ {
			s.dc[zigzag4x4[k]] = lv[k]
		}
	}
	for b8 := 0; b8 < 4; b8++ {
		if m.cbp>>b8&1 == 0 {
			continue
		}
		if m.t8 && s.cabac {
			clear(lv[:64])
			n := s.cabacResidual(lv[:64], catLuma8x8, -1)
			for k := 0; k < 64; k++ {
				s.lv8[b8][zigzag8x8[k]] = lv[k]
			}
			x4, y4 := b8&1*2, b8>>1*2
			for _, i := range [4]int{0, 1, 4, 5} {
				m.nz[y4*4+x4+i] = uint8(n)
			}
			continue
		}
		for b4 := 0; b4 < 4; b4++ {
			blk := b8*4 + b4
			x4, y4 := blkX[blk]/4, blkY[blk]/4
			var n int
			switch {
			case m.kind == mbI16:
				clear(lv[:15])
				if s.cabac {
					n = s.cabacResidual(lv[:15], catLumaAC, s.cbfInc(catLumaAC, 0, x4, y4))
				} else {
					n = cavlcResidual(s.r, lv[:15], 15, s.nC(0, x4, y4))
				}
				for k := 0; k < 15; k++ {
					s.lv[blk][zigzag4x4[k+1]] = lv[k]
				}
			default:
				clear(lv[:16])
				if s.cabac {
					n = s.cabacResidual(lv[:16], catLuma4x4, s.cbfInc(catLuma4x4, 0, x4, y4))
				} else {
					n = cavlcResidual(s.r, lv[:16], 16, s.nC(0, x4, y4))
				}
				if m.t8 { // (CAVLC: the 8x8 block's levels, interleaved)
					for k := 0; k < 16; k++ {
						s.lv8[b8][zigzag8x8[4*k+b4]] = lv[k]
					}
				} else {
					for k := 0; k < 16; k++ {
						s.lv[blk][zigzag4x4[k]] = lv[k]
					}
				}
			}
			m.nz[y4*4+x4] = uint8(n)
		}
	}
	if m.cbp>>4 != 0 {
		for c := 0; c < 2; c++ {
			clear(lv[:4])
			var n int
			if s.cabac {
				n = s.cabacResidual(lv[:4], catChromaDC, s.cbfInc(catChromaDC, c+1, 0, 0))
			} else {
				n = cavlcResidual(s.r, lv[:4], 4, -1)
			}
			if n > 0 {
				m.dcbf |= 2 << c
			}
			copy(s.cdc[c][:], lv[:4])
		}
	}
	if m.cbp>>4 == 2 {
		for c := 0; c < 2; c++ {
			for b := 0; b < 4; b++ {
				clear(lv[:15])
				x, y := b&1, b>>1
				var n int
				if s.cabac {
					n = s.cabacResidual(lv[:15], catChromaAC, s.cbfInc(catChromaAC, c+1, x, y))
				} else {
					n = cavlcResidual(s.r, lv[:15], 15, s.nC(c+1, x, y))
				}
				for k := 0; k < 15; k++ {
					s.cac[c][b][zigzag4x4[k+1]] = lv[k]
				}
				m.nz[16+c*4+b] = uint8(n)
			}
		}
	}
}

// nzAt is the levels-not-0 count of the 4x4 block at (x, y) of plane p
// (0 luma, 1 Cb, 2 Cr; in 4x4 blocks relative to the current macroblock,
// -1 a neighbour's): its macroblock (nil if not available) and count.
func (s *sliceDec) nzAt(p, x, y int) (*mbInfo, int) {
	if p == 0 {
		m, xn, yn := s.nb(x*4, y*4)
		if m == nil {
			return nil, 0
		}
		return m, int(m.nz[yn/4*4+xn/4])
	}
	m := s.mb
	switch {
	case x < 0:
		m, x = s.mbA, 1
	case y < 0:
		m, y = s.mbB, 1
	}
	if m == nil {
		return nil, 0
	}
	return m, int(m.nz[16+(p-1)*4+y*2+x])
}

// nC is CAVLC's coeff_token table selector for the 4x4 block at (x, y).
func (s *sliceDec) nC(p, x, y int) int {
	ma, na := s.nzAt(p, x-1, y)
	mb, nb := s.nzAt(p, x, y-1)
	switch {
	case ma != nil && mb != nil:
		return (na + nb + 1) >> 1
	case ma != nil:
		return na
	case mb != nil:
		return nb
	}
	return 0
}

// cbfInc is coded_block_flag's ctxIdxInc (9.3.3.1.1.9).
func (s *sliceDec) cbfInc(cat, p, x, y int) int {
	cond := func(dx, dy int) int {
		var m *mbInfo
		var n int
		switch cat {
		case catLumaDC, catChromaDC:
			if dx < 0 {
				m = s.mbA
			} else {
				m = s.mbB
			}
			if m != nil {
				bit := uint8(1)
				if cat == catChromaDC {
					bit = 1 << p
				}
				n = int(m.dcbf & bit)
			}
		default:
			m, n = s.nzAt(p, x+dx, y+dy)
		}
		switch {
		case m == nil:
			return b2i(s.mb.intra())
		case m.kind == mbPCM:
			return 1
		}
		return b2i(n != 0)
	}
	return cond(-1, 0) + 2*cond(0, -1)
}
