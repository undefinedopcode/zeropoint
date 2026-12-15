package h264

import "math/bits"

// CABAC: the arithmetic decoding engine (9.3.1.2, 9.3.3.2) and the
// binarizations and context selection of each syntax element (9.3.2,
// 9.3.3.1).

type cabacDec struct {
	r        *bitReader
	rng, off uint32
	ctx      [460]uint8 // pStateIdx<<1 | valMPS
}

func (c *cabacDec) start(r *bitReader, typ, idc, qp int) {
	c.r = r
	col := 0
	if typ != sliceI {
		col = idc + 1
	}
	qp = clip3(0, 51, qp)
	for i := range c.ctx {
		m, n := int(cabacInit[i][col][0]), int(cabacInit[i][col][1])
		pre := clip3(1, 126, (m*qp)>>4+n)
		if pre <= 63 {
			c.ctx[i] = uint8(63-pre) << 1
		} else {
			c.ctx[i] = uint8(pre-64)<<1 | 1
		}
	}
	c.engine()
}

// engine (re)starts the arithmetic decoder at the reader's position.
func (c *cabacDec) engine() {
	c.rng = 510
	c.off = c.read(9)
	if c.off >= 510 {
		panic(ErrCorrupt)
	}
}

// read reads n bits, zeros past the end (the decoder may look a little
// past a slice's last bit).
func (c *cabacDec) read(n int) uint32 {
	r := c.r
	v := r.peek(n)
	r.pos += n
	if r.pos > r.end+64 {
		panic(ErrCorrupt)
	}
	return v
}

func (c *cabacDec) decision(i int) int {
	s := c.ctx[i]
	st, mps := s>>1, s&1
	lps := uint32(rangeTabLPS[st][(c.rng>>6)&3])
	c.rng -= lps
	var bin uint8
	if c.off >= c.rng {
		bin = 1 - mps
		c.off -= c.rng
		c.rng = lps
		if st == 0 {
			mps = 1 - mps
		}
		st = transIdx[st][0]
	} else {
		bin = mps
		st = transIdx[st][1]
	}
	c.ctx[i] = st<<1 | mps
	if c.rng < 256 {
		n := bits.LeadingZeros32(c.rng) - 23
		c.rng <<= n
		c.off = c.off<<n | c.read(n)
	}
	return int(bin)
}

func (c *cabacDec) bypass() int {
	c.off = c.off<<1 | c.read(1)
	if c.off >= c.rng {
		c.off -= c.rng
		return 1
	}
	return 0
}

func (c *cabacDec) terminate() int {
	c.rng -= 2
	if c.off >= c.rng {
		return 1
	}
	if c.rng < 256 {
		c.rng <<= 1
		c.off = c.off<<1 | c.read(1)
	}
	return 0
}

// ---- syntax elements

func (s *sliceDec) cabacSkip() bool {
	inc := 0
	if a := s.mbA; a != nil && !a.skip() {
		inc++
	}
	if b := s.mbB; b != nil && !b.skip() {
		inc++
	}
	if s.h.typ == sliceB {
		return s.cb.decision(24+inc) == 1
	}
	return s.cb.decision(11+inc) == 1
}

// cabacMbTypeI is an I mb_type, from ctxIdxOffset off (3 in I slices; 17
// in P, 32 in B, where it's the suffix of the mb_type).
func (s *sliceDec) cabacMbTypeI(off int, suffix bool) int {
	c := &s.cb
	inc := 0
	if !suffix {
		if a := s.mbA; a != nil && a.kind != mbI4 && a.kind != mbI8 {
			inc++
		}
		if b := s.mbB; b != nil && b.kind != mbI4 && b.kind != mbI8 {
			inc++
		}
	}
	if c.decision(off+inc) == 0 {
		return 0 // I_NxN
	}
	if c.terminate() == 1 {
		return 25 // I_PCM
	}
	luma, chroma, chroma2, p0, p1 := off+3, off+4, off+5, off+6, off+7
	if suffix {
		luma, chroma, chroma2, p0, p1 = off+1, off+2, off+2, off+3, off+3
	}
	t := 1 + 12*c.decision(luma)
	if c.decision(chroma) == 1 {
		t += 4 + 4*c.decision(chroma2)
	}
	t += 2 * c.decision(p0)
	t += c.decision(p1)
	return t
}

func (s *sliceDec) cabacMbType() int {
	c := &s.cb
	switch s.h.typ {
	case sliceI:
		return s.cabacMbTypeI(3, false)
	case sliceP:
		if c.decision(14) == 1 {
			return 5 + s.cabacMbTypeI(17, true)
		}
		if c.decision(15) == 0 {
			if c.decision(16) == 1 {
				return 3
			}
			return 0
		}
		if c.decision(17) == 1 {
			return 1
		}
		return 2
	}
	inc := 0
	if a := s.mbA; a != nil && a.kind != mbBSkip && a.kind != mbBDirect {
		inc++
	}
	if b := s.mbB; b != nil && b.kind != mbBSkip && b.kind != mbBDirect {
		inc++
	}
	if c.decision(27+inc) == 0 {
		return 0
	}
	if c.decision(27+3) == 0 {
		return 1 + c.decision(27+5)
	}
	v := c.decision(27+4) << 3
	v |= c.decision(27+5) << 2
	v |= c.decision(27+5) << 1
	v |= c.decision(27 + 5)
	switch {
	case v < 8:
		return v + 3
	case v == 13:
		return 23 + s.cabacMbTypeI(32, true)
	case v == 14:
		return 11
	case v == 15:
		return 22
	}
	v = v<<1 | c.decision(27+5)
	return v - 4
}

func (s *sliceDec) cabacSubMbType() int {
	c := &s.cb
	if s.h.typ == sliceP {
		if c.decision(21) == 1 {
			return 0
		}
		if c.decision(22) == 0 {
			return 1
		}
		if c.decision(23) == 1 {
			return 2
		}
		return 3
	}
	if c.decision(36) == 0 {
		return 0
	}
	if c.decision(37) == 0 {
		return 1 + c.decision(39)
	}
	t := 3
	if c.decision(38) == 1 {
		if c.decision(39) == 1 {
			return 11 + c.decision(39)
		}
		t += 4
	}
	t += 2 * c.decision(39)
	t += c.decision(39)
	return t
}

// cabacRefIdx is ref_idx_lX of the partition whose top-left 4x4 block is
// at (x, y) (in 4x4 blocks).
func (s *sliceDec) cabacRefIdx(l, x, y int) int {
	inc := 0
	if s.refCond(l, x-1, y) {
		inc++
	}
	if s.refCond(l, x, y-1) {
		inc += 2
	}
	c := &s.cb
	v := 0
	for c.decision(54+inc) == 1 {
		v++
		if v == 1 {
			inc = 4
		} else {
			inc = 5
		}
		if v > 32 {
			panic(ErrCorrupt)
		}
	}
	return v
}

// cabacMvd is a component (0: x, 1: y) of mvd_lX of the partition whose
// top-left 4x4 block is at (x, y).
func (s *sliceDec) cabacMvd(l, comp, x, y int) int {
	sum := s.mvdAbs(l, comp, x-1, y) + s.mvdAbs(l, comp, x, y-1)
	base := 40
	if comp == 1 {
		base = 47
	}
	inc := 0
	if sum > 32 {
		inc = 2
	} else if sum > 2 {
		inc = 1
	}
	c := &s.cb
	if c.decision(base+inc) == 0 {
		return 0
	}
	v := 1
	for v < 9 && c.decision(base+mvdCtx[v]) == 1 {
		v++
	}
	if v >= 9 {
		k := 3
		for c.bypass() == 1 {
			v += 1 << k
			k++
			if k > 24 {
				panic(ErrCorrupt)
			}
		}
		for k > 0 {
			k--
			v += c.bypass() << k
		}
	}
	if c.bypass() == 1 {
		return -v
	}
	return v
}

var mvdCtx = [9]int{0, 3, 4, 5, 6, 6, 6, 6, 6}

func (s *sliceDec) cabacCBP() int {
	c := &s.cb
	cbp := 0
	for b := 0; b < 4; b++ {
		bx, by := b&1, b>>1
		inc := 0
		// A: the 8x8 block to the left; B: above.
		if bx == 0 {
			if a := s.mbA; a != nil && int(a.cbp)>>(b+1)&1 == 0 {
				inc++
			}
		} else if cbp>>(b-1)&1 == 0 {
			inc++
		}
		if by == 0 {
			if bb := s.mbB; bb != nil && int(bb.cbp)>>(b+2)&1 == 0 {
				inc += 2
			}
		} else if cbp>>(b-2)&1 == 0 {
			inc += 2
		}
		cbp |= c.decision(73+inc) << b
	}
	inc := 0
	if a := s.mbA; a != nil && a.cbp>>4 != 0 {
		inc++
	}
	if b := s.mbB; b != nil && b.cbp>>4 != 0 {
		inc += 2
	}
	if c.decision(77+inc) == 1 {
		inc = 4
		if a := s.mbA; a != nil && a.cbp>>4 == 2 {
			inc++
		}
		if b := s.mbB; b != nil && b.cbp>>4 == 2 {
			inc += 2
		}
		cbp |= (1 + c.decision(77+inc)) << 4
	}
	return cbp
}

func (s *sliceDec) cabacQPDelta() int {
	c := &s.cb
	inc := 0
	if s.lastDQ != 0 {
		inc = 1
	}
	k := 0
	for c.decision(60+inc) == 1 {
		k++
		if k == 1 {
			inc = 2
		} else {
			inc = 3
		}
		if k > 104 {
			panic(ErrCorrupt)
		}
	}
	if k&1 == 1 {
		return (k + 1) / 2
	}
	return -k / 2
}

func (s *sliceDec) cabacChromaPredMode() int {
	c := &s.cb
	inc := 0
	if a := s.mbA; a != nil && a.intra() && a.kind != mbPCM && a.cmode != 0 {
		inc++
	}
	if b := s.mbB; b != nil && b.intra() && b.kind != mbPCM && b.cmode != 0 {
		inc++
	}
	if c.decision(64+inc) == 0 {
		return 0
	}
	if c.decision(67) == 0 {
		return 1
	}
	if c.decision(67) == 0 {
		return 2
	}
	return 3
}

// cabacIntraMode is prev_intra_pred_mode_flag and rem_intra_pred_mode:
// -1 for the predicted mode.
func (s *sliceDec) cabacIntraMode() int {
	c := &s.cb
	if c.decision(68) == 1 {
		return -1
	}
	return c.decision(69) | c.decision(69)<<1 | c.decision(69)<<2
}

func (s *sliceDec) cabacT8x8() bool {
	inc := 0
	if a := s.mbA; a != nil && a.t8 {
		inc++
	}
	if b := s.mbB; b != nil && b.t8 {
		inc++
	}
	return s.cb.decision(399+inc) == 1
}

// Residual blocks' categories (ctxBlockCat).
const (
	catLumaDC = iota
	catLumaAC
	catLuma4x4
	catChromaDC
	catChromaAC
	catLuma8x8
)

var (
	cbfOff  = [5]int{0, 4, 8, 12, 16}
	sigOff  = [6]int{0, 15, 29, 44, 47, 0}
	absOff  = [6]int{0, 10, 20, 30, 39, 0}
	maxCoef = [6]int{16, 15, 16, 4, 15, 64}
)

// cabacResidual reads a residual block's levels (in scan order) into
// lv, given its coded_block_flag's ctxIdxInc (-1: there's none): the
// number of levels that aren't 0.
func (s *sliceDec) cabacResidual(lv []int32, cat, cbfInc int) int {
	c := &s.cb
	if cbfInc >= 0 && c.decision(85+cbfOff[cat]+cbfInc) == 0 {
		return 0
	}
	n := maxCoef[cat]
	sig, last, abs := 105+sigOff[cat], 166+sigOff[cat], 227+absOff[cat]
	if cat == catLuma8x8 {
		sig, last, abs = 402, 417, 426
	}
	var idx [64]uint8
	cnt := 0
	numCoeff := n
	for i := 0; i < numCoeff-1; i++ {
		si, li := i, i
		switch cat {
		case catChromaDC:
			si = min(i, 2)
			li = si
		case catLuma8x8:
			si, li = int(sig8x8Ctx[i]), int(last8x8Ctx[i])
		}
		if c.decision(sig+si) == 1 {
			idx[cnt] = uint8(i)
			cnt++
			if c.decision(last+li) == 1 {
				numCoeff = i + 1
				break
			}
		}
	}
	if numCoeff == n {
		idx[cnt] = uint8(n - 1)
		cnt++
	}
	gt1, eq1 := 0, 0
	maxGt := 4
	if cat == catChromaDC {
		maxGt = 3
	}
	for k := cnt - 1; k >= 0; k-- {
		inc := 0
		if gt1 == 0 {
			inc = min(4, 1+eq1)
		}
		v := 1
		if c.decision(abs+inc) == 1 {
			inc = 5 + min(maxGt, gt1)
			v = 2
			for v < 15 && c.decision(abs+inc) == 1 {
				v++
			}
			if v == 15 {
				k0 := 0
				for c.bypass() == 1 {
					v += 1 << k0
					k0++
					if k0 > 24 {
						panic(ErrCorrupt)
					}
				}
				for k0 > 0 {
					k0--
					v += c.bypass() << k0
				}
			}
			gt1++
		} else {
			eq1++
		}
		if c.bypass() == 1 {
			v = -v
		}
		lv[idx[k]] = int32(v)
	}
	return cnt
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
