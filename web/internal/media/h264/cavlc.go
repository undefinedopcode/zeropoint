package h264

// CAVLC residual blocks (9.2).

// vlc is a table to decode a variable length code by its next bits:
// value<<5 | length, by the next bits bits (length 0: no such code).
type vlc struct {
	bits int
	tab  []uint16
}

func newVLC(bits int) vlc { return vlc{bits, make([]uint16, 1<<bits)} }

func (v vlc) add(code, length, value int) {
	if length == 0 {
		return
	}
	lo := code << (v.bits - length)
	for i := 0; i < 1<<(v.bits-length); i++ {
		v.tab[lo+i] = uint16(value<<5 | length)
	}
}

func (v vlc) read(r *bitReader) int {
	e := v.tab[r.peek(v.bits)]
	n := int(e & 31)
	if n == 0 {
		panic(ErrCorrupt)
	}
	if r.pos+n > r.end {
		panic(ErrCorrupt)
	}
	r.pos += n
	return int(e >> 5)
}

var (
	coeffTokenVLC [5]vlc  // TotalCoeff<<2 | TrailingOnes
	totalZerosVLC [16]vlc // by TotalCoeff
	totalZerosDC  [4]vlc  // (chroma DC, 4:2:0)
	runBeforeVLC  [8]vlc  // by min(zerosLeft, 7)
)

func init() {
	for t := range coeffTokenVLC {
		v := newVLC(16)
		for tc := 0; tc <= 16; tc++ {
			for t1 := 0; t1 < 4; t1++ {
				c := coeffTokenCodes[t][tc][t1]
				v.add(int(c[0]), int(c[1]), tc<<2|t1)
			}
		}
		coeffTokenVLC[t] = v
	}
	for tc := 1; tc < 16; tc++ {
		v := newVLC(9)
		for tz := 0; tz < 16; tz++ {
			c := totalZerosCodes[tc][tz]
			v.add(int(c[0]), int(c[1]), tz)
		}
		totalZerosVLC[tc] = v
	}
	for tc := 1; tc < 4; tc++ {
		v := newVLC(3)
		for tz := 0; tz < 4; tz++ {
			c := totalZerosChromaDCCodes[tc][tz]
			v.add(int(c[0]), int(c[1]), tz)
		}
		totalZerosDC[tc] = v
	}
	for zl := 1; zl < 8; zl++ {
		v := newVLC(11)
		for rb := 0; rb < 15; rb++ {
			c := runBeforeCodes[zl][rb]
			v.add(int(c[0]), int(c[1]), rb)
		}
		runBeforeVLC[zl] = v
	}
}

// cavlcResidual reads a residual block of max levels (in scan order)
// into lv, given nC (-1: chroma DC): its TotalCoeff.
func cavlcResidual(r *bitReader, lv []int32, max, nC int) int {
	t := 4
	switch {
	case nC < 0:
	case nC < 2:
		t = 0
	case nC < 4:
		t = 1
	case nC < 8:
		t = 2
	default:
		t = 3
	}
	tok := coeffTokenVLC[t].read(r)
	total, t1 := tok>>2, tok&3
	if total == 0 {
		return 0
	}
	if total > max {
		panic(ErrCorrupt)
	}
	var level [16]int
	suffixLength := 0
	if total > 10 && t1 < 3 {
		suffixLength = 1
	}
	for i := 0; i < total; i++ {
		if i < t1 {
			level[i] = 1 - 2*int(r.u(1))
			continue
		}
		prefix := 0
		for r.u(1) == 0 {
			prefix++
			if prefix > 32 {
				panic(ErrCorrupt)
			}
		}
		code := min(15, prefix) << suffixLength
		size := suffixLength
		if prefix == 14 && suffixLength == 0 {
			size = 4
		}
		if prefix >= 15 {
			size = prefix - 3
		}
		if size > 0 {
			code += int(r.u(size))
		}
		if prefix >= 15 && suffixLength == 0 {
			code += 15
		}
		if prefix >= 16 {
			code += 1<<(prefix-3) - 4096
		}
		if i == t1 && t1 < 3 {
			code += 2
		}
		if code&1 == 0 {
			level[i] = (code + 2) >> 1
		} else {
			level[i] = (-code - 1) >> 1
		}
		if suffixLength == 0 {
			suffixLength = 1
		}
		if abs(level[i]) > 3<<(suffixLength-1) && suffixLength < 6 {
			suffixLength++
		}
	}
	zeros := 0
	if total < max {
		if nC < 0 {
			zeros = totalZerosDC[total].read(r)
		} else {
			zeros = totalZerosVLC[total].read(r)
		}
	}
	if total+zeros > max {
		panic(ErrCorrupt)
	}
	var run [16]int
	left := zeros
	for i := 0; i < total-1; i++ {
		if left > 0 {
			run[i] = runBeforeVLC[min(left, 7)].read(r)
			if run[i] > left {
				panic(ErrCorrupt)
			}
			left -= run[i]
		}
	}
	run[total-1] = left
	k := -1
	for i := total - 1; i >= 0; i-- {
		k += run[i] + 1
		lv[k] = int32(level[i])
	}
	return total
}
