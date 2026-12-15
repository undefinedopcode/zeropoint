package h264

// Reconstruction: intra prediction (8.3), inter prediction (8.4.2),
// scaling and transforms (8.5).

var normAdjust4 = [6][3]int32{{10, 16, 13}, {11, 18, 14}, {13, 20, 16}, {14, 23, 18}, {16, 25, 20}, {18, 29, 23}}
var normAdjust8 = [6][6]int32{{20, 18, 32, 19, 25, 24}, {22, 19, 35, 21, 28, 26}, {26, 23, 42, 24, 33, 31}, {28, 25, 45, 26, 35, 33}, {32, 28, 51, 30, 40, 38}, {36, 32, 58, 34, 46, 43}}

func norm4(m, i, j int) int32 {
	switch {
	case i%2 == 0 && j%2 == 0:
		return normAdjust4[m][0]
	case i%2 == 1 && j%2 == 1:
		return normAdjust4[m][1]
	}
	return normAdjust4[m][2]
}

func norm8(m, i, j int) int32 {
	switch {
	case i%4 == 0 && j%4 == 0:
		return normAdjust8[m][0]
	case i%2 == 1 && j%2 == 1:
		return normAdjust8[m][1]
	case i%4 == 2 && j%4 == 2:
		return normAdjust8[m][2]
	case i%4 == 0 && j%2 == 1 || i%2 == 1 && j%4 == 0:
		return normAdjust8[m][3]
	case i%4 == 0 && j%4 == 2 || i%4 == 2 && j%4 == 0:
		return normAdjust8[m][4]
	}
	return normAdjust8[m][5]
}

type scaleTabs struct {
	s4 [6][6][16]int32
	s8 [2][6][64]int32
}

// scales are a PPS's LevelScale4x4 and LevelScale8x8 (8.5.9).
func (d *Decoder) scales(p *pps) (*[6][6][16]int32, *[2][6][64]int32) {
	if d.scaleFor == p && d.scaleTab != nil {
		return &d.scaleTab.s4, &d.scaleTab.s8
	}
	t := &scaleTabs{}
	for l := 0; l < 6; l++ {
		for m := 0; m < 6; m++ {
			for k := 0; k < 16; k++ {
				t.s4[l][m][k] = int32(p.scaling4[l][k]) * norm4(m, k/4, k%4)
			}
		}
	}
	for l := 0; l < 2; l++ {
		for m := 0; m < 6; m++ {
			for k := 0; k < 64; k++ {
				t.s8[l][m][k] = int32(p.scaling8[l][k]) * norm8(m, k/8, k%8)
			}
		}
	}
	d.scaleFor, d.scaleTab = p, t
	return &t.s4, &t.s8
}

// ---- transforms

// idct4 adds the inverse transform of the scaled 4x4 block c to dst.
func idct4(c *[16]int32, dst []byte, stride int) {
	var t [16]int32
	for i := 0; i < 4; i++ {
		d0, d1, d2, d3 := c[i*4], c[i*4+1], c[i*4+2], c[i*4+3]
		e0, e1 := d0+d2, d0-d2
		e2, e3 := d1>>1-d3, d1+d3>>1
		t[i*4], t[i*4+1], t[i*4+2], t[i*4+3] = e0+e3, e1+e2, e1-e2, e0-e3
	}
	for j := 0; j < 4; j++ {
		d0, d1, d2, d3 := t[j], t[4+j], t[8+j], t[12+j]
		e0, e1 := d0+d2, d0-d2
		e2, e3 := d1>>1-d3, d1+d3>>1
		r := [4]int32{e0 + e3, e1 + e2, e1 - e2, e0 - e3}
		for i := 0; i < 4; i++ {
			o := &dst[i*stride+j]
			*o = clip1(int(*o) + int((r[i]+32)>>6))
		}
	}
}

func idct8(c *[64]int32, dst []byte, stride int) {
	var t [64]int32
	tr := func(d [8]int32) [8]int32 {
		a0 := d[0] + d[4]
		a4 := d[0] - d[4]
		a2 := d[2]>>1 - d[6]
		a6 := d[2] + d[6]>>1
		b0, b2, b4, b6 := a0+a6, a4+a2, a4-a2, a0-a6
		a1 := -d[3] + d[5] - d[7] - d[7]>>1
		a3 := d[1] + d[7] - d[3] - d[3]>>1
		a5 := -d[1] + d[7] + d[5] + d[5]>>1
		a7 := d[3] + d[5] + d[1] + d[1]>>1
		b1 := a1 + a7>>2
		b7 := a7 - a1>>2
		b3 := a3 + a5>>2
		b5 := a3>>2 - a5
		return [8]int32{b0 + b7, b2 + b5, b4 + b3, b6 + b1, b6 - b1, b4 - b3, b2 - b5, b0 - b7}
	}
	for i := 0; i < 8; i++ {
		var d [8]int32
		copy(d[:], c[i*8:i*8+8])
		r := tr(d)
		copy(t[i*8:], r[:])
	}
	for j := 0; j < 8; j++ {
		var d [8]int32
		for i := 0; i < 8; i++ {
			d[i] = t[i*8+j]
		}
		r := tr(d)
		for i := 0; i < 8; i++ {
			o := &dst[i*stride+j]
			*o = clip1(int(*o) + int((r[i]+32)>>6))
		}
	}
}

// scale4 scales a 4x4 block's levels (8.5.12.1), but for its DC if dc
// (Intra16x16's and chroma's, scaled already).
func scale4(c *[16]int32, ls *[16]int32, qp int, dc bool) {
	k := 0
	if dc {
		k = 1
	}
	if qp >= 24 {
		sh := uint(qp/6 - 4)
		for ; k < 16; k++ {
			c[k] = c[k] * ls[k] << sh
		}
		return
	}
	sh := uint(4 - qp/6)
	rnd := int32(1) << (sh - 1)
	for ; k < 16; k++ {
		c[k] = (c[k]*ls[k] + rnd) >> sh
	}
}

func scale8(c *[64]int32, ls *[64]int32, qp int) {
	if qp >= 36 {
		sh := uint(qp/6 - 6)
		for k := range c {
			c[k] = c[k] * ls[k] << sh
		}
		return
	}
	sh := uint(6 - qp/6)
	rnd := int32(1) << (sh - 1)
	for k := range c {
		c[k] = (c[k]*ls[k] + rnd) >> sh
	}
}

// lumaResidual adds the macroblock's luma residual to the picture.
func (s *sliceDec) lumaResidual() {
	m := s.mb
	p := s.pic
	base := s.mbY*16*p.stride + s.mbX*16
	intra := m.intra()
	qp := int(m.qp)
	list := 3
	if intra {
		list = 0
	}
	ls := &s.scale4[list][qp%6]
	if m.t8 {
		ls8 := &s.scale8[list/3][qp%6]
		for b8 := 0; b8 < 4; b8++ {
			if m.cbp>>b8&1 == 0 {
				continue
			}
			c := &s.lv8[b8]
			scale8(c, ls8, qp)
			x, y := b8&1*8, b8>>1*8
			if m.kind != mbI8 { // (intra 8x8 blocks are added as they're predicted)
				idct8(c, p.y[base+y*p.stride+x:], p.stride)
				clear(c[:])
			}
		}
		return
	}
	if m.kind == mbI16 {
		// The DC levels' transform (8.5.10).
		c := &s.dc
		if m.dcbf&1 != 0 {
			var f [16]int32
			for i := 0; i < 4; i++ {
				a, b, cc, d := c[i*4], c[i*4+1], c[i*4+2], c[i*4+3]
				f[i*4], f[i*4+1], f[i*4+2], f[i*4+3] = a+b+cc+d, a+b-cc-d, a-b-cc+d, a-b+cc-d
			}
			for j := 0; j < 4; j++ {
				a, b, cc, d := f[j], f[4+j], f[8+j], f[12+j]
				f[j], f[4+j], f[8+j], f[12+j] = a+b+cc+d, a+b-cc-d, a-b-cc+d, a-b+cc-d
			}
			l0 := ls[0]
			for k := 0; k < 16; k++ {
				if qp >= 36 {
					c[k] = f[k] * l0 << uint(qp/6-6)
				} else {
					c[k] = (f[k]*l0 + 1<<uint(5-qp/6)) >> uint(6-qp/6)
				}
			}
		}
		for blk := 0; blk < 16; blk++ {
			x, y := blkX[blk], blkY[blk]
			r := y/4*4 + x/4
			lv := &s.lv[blk]
			if m.nz[r] == 0 && c[r] == 0 {
				continue
			}
			scale4(lv, ls, qp, true)
			lv[0] = c[r]
			idct4(lv, p.y[base+y*p.stride+x:], p.stride)
			clear(lv[:])
		}
		clear(c[:])
		return
	}
	if m.kind == mbI4 {
		return // (added as they're predicted)
	}
	for blk := 0; blk < 16; blk++ {
		x, y := blkX[blk], blkY[blk]
		if m.nz[y/4*4+x/4] == 0 {
			continue
		}
		lv := &s.lv[blk]
		scale4(lv, ls, qp, false)
		idct4(lv, p.y[base+y*p.stride+x:], p.stride)
		clear(lv[:])
	}
}

// chromaResidual adds the macroblock's chroma residual to the picture.
func (s *sliceDec) chromaResidual() {
	m := s.mb
	if m.cbp>>4 == 0 {
		return
	}
	p := s.pic
	base := s.mbY*8*p.cstride + s.mbX*8
	list := 4
	if m.intra() {
		list = 1
	}
	for c := 0; c < 2; c++ {
		qp := chromaQPFor(int(m.qp), s.pps.chromaQPOffset[c])
		ls := &s.scale4[list+c][qp%6]
		dc := &s.cdc[c]
		var f [4]int32
		f[0] = dc[0] + dc[1] + dc[2] + dc[3]
		f[1] = dc[0] - dc[1] + dc[2] - dc[3]
		f[2] = dc[0] + dc[1] - dc[2] - dc[3]
		f[3] = dc[0] - dc[1] - dc[2] + dc[3]
		for k := range f {
			f[k] = (f[k] * ls[0] << uint(qp/6)) >> 5
		}
		clear(dc[:])
		pl := p.cb
		if c == 1 {
			pl = p.cr
		}
		for b := 0; b < 4; b++ {
			lv := &s.cac[c][b]
			if m.nz[16+c*4+b] == 0 && f[b] == 0 {
				continue
			}
			scale4(lv, ls, qp, true)
			lv[0] = f[b]
			x, y := b&1*4, b>>1*4
			idct4(lv, pl[base+y*p.cstride+x:], p.cstride)
			clear(lv[:])
		}
	}
}

// ---- intra prediction

func (s *sliceDec) intraOK(m *mbInfo) bool {
	return m != nil && (!s.pps.constrainedIntra || m.intra())
}

// availAt says whether the luma sample at (x, y) relative to the
// macroblock can be used to predict the block decoded order-th
// (luma4x4BlkIdx) in it.
func (s *sliceDec) availAt(x, y, order int) bool {
	if x >= 0 && x < 16 && y >= 0 && y < 16 {
		return blkOrder[y/4*4+x/4] < order
	}
	m, _, _ := s.nb(x, y)
	return s.intraOK(m)
}

var blkOrder = func() (o [16]int) {
	for b := 0; b < 16; b++ {
		o[blkY[b]/4*4+blkX[b]/4] = b
	}
	return
}()

// refs gathers a luma block's neighbouring samples: t[0] is p[-1,-1],
// t[1+x] p[x,-1] (x < 2n), l[1+y] p[-1,y] (l[0] = t[0]); and which are
// available (left, top, top-right, top-left).
func (s *sliceDec) refs(x, y, n, order int, t, l []int) (a, b, c, d bool) {
	p := s.pic
	px, py := s.mbX*16+x, s.mbY*16+y
	a = s.availAt(x-1, y, order)
	b = s.availAt(x, y-1, order)
	c = s.availAt(x+n, y-1, order)
	d = s.availAt(x-1, y-1, order)
	if b {
		row := p.y[(py-1)*p.stride+px:]
		for i := 0; i < n; i++ {
			t[1+i] = int(row[i])
		}
		if c {
			for i := n; i < 2*n; i++ {
				t[1+i] = int(row[i])
			}
		} else {
			for i := n; i < 2*n; i++ {
				t[1+i] = t[n]
			}
		}
	}
	if a {
		for j := 0; j < n; j++ {
			l[1+j] = int(p.y[(py+j)*p.stride+px-1])
		}
	}
	if d {
		t[0] = int(p.y[(py-1)*p.stride+px-1])
		l[0] = t[0]
	}
	return
}

// predDir predicts an n×n block in Intra4x4/8x8 mode (8.3.1.2, 8.3.2.2).
func predDir(dst []byte, stride, n, mode int, t, l []int, a, b bool) {
	T := func(x int) int { return t[x+1] }
	L := func(y int) int { return l[y+1] }
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var v int
			switch mode {
			case 0:
				v = T(x)
			case 1:
				v = L(y)
			case 2:
				sum := 0
				switch {
				case a && b:
					for i := 0; i < n; i++ {
						sum += T(i) + L(i)
					}
					v = (sum + n) / (2 * n)
				case a:
					for i := 0; i < n; i++ {
						sum += L(i)
					}
					v = (sum + n/2) / n
				case b:
					for i := 0; i < n; i++ {
						sum += T(i)
					}
					v = (sum + n/2) / n
				default:
					v = 128
				}
			case 3: // diagonal down left
				if x == n-1 && y == n-1 {
					v = (T(2*n-2) + 3*T(2*n-1) + 2) >> 2
				} else {
					v = (T(x+y) + 2*T(x+y+1) + T(x+y+2) + 2) >> 2
				}
			case 4: // diagonal down right
				switch {
				case x > y:
					v = (T(x-y-2) + 2*T(x-y-1) + T(x-y) + 2) >> 2
				case x < y:
					v = (L(y-x-2) + 2*L(y-x-1) + L(y-x) + 2) >> 2
				default:
					v = (T(0) + 2*T(-1) + L(0) + 2) >> 2
				}
			case 5: // vertical right
				z := 2*x - y
				switch {
				case z >= 0 && z&1 == 0:
					v = (T(x-y>>1-1) + T(x-y>>1) + 1) >> 1
				case z > 0:
					v = (T(x-y>>1-2) + 2*T(x-y>>1-1) + T(x-y>>1) + 2) >> 2
				case z == -1:
					v = (L(0) + 2*L(-1) + T(0) + 2) >> 2
				default:
					v = (L(y-2*x-1) + 2*L(y-2*x-2) + L(y-2*x-3) + 2) >> 2
				}
			case 6: // horizontal down
				z := 2*y - x
				switch {
				case z >= 0 && z&1 == 0:
					v = (L(y-x>>1-1) + L(y-x>>1) + 1) >> 1
				case z > 0:
					v = (L(y-x>>1-2) + 2*L(y-x>>1-1) + L(y-x>>1) + 2) >> 2
				case z == -1:
					v = (L(0) + 2*L(-1) + T(0) + 2) >> 2
				default:
					v = (T(x-2*y-1) + 2*T(x-2*y-2) + T(x-2*y-3) + 2) >> 2
				}
			case 7: // vertical left
				if y&1 == 0 {
					v = (T(x+y>>1) + T(x+y>>1+1) + 1) >> 1
				} else {
					v = (T(x+y>>1) + 2*T(x+y>>1+1) + T(x+y>>1+2) + 2) >> 2
				}
			case 8: // horizontal up
				z := x + 2*y
				switch {
				case z < 2*n-3 && z&1 == 0:
					v = (L(y+x>>1) + L(y+x>>1+1) + 1) >> 1
				case z < 2*n-3:
					v = (L(y+x>>1) + 2*L(y+x>>1+1) + L(y+x>>1+2) + 2) >> 2
				case z == 2*n-3:
					v = (L(n-2) + 3*L(n-1) + 2) >> 2
				default:
					v = L(n - 1)
				}
			}
			dst[y*stride+x] = uint8(v)
		}
	}
}

// filter8 filters an 8x8 block's reference samples (8.3.2.2.1).
func filter8(t, l []int, a, b, c, d bool) (ft, fl [17]int) {
	_ = c
	if b {
		if d {
			ft[1] = (t[0] + 2*t[1] + t[2] + 2) >> 2
		} else {
			ft[1] = (3*t[1] + t[2] + 2) >> 2
		}
		for x := 1; x < 15; x++ {
			ft[1+x] = (t[x] + 2*t[1+x] + t[2+x] + 2) >> 2
		}
		ft[16] = (t[15] + 3*t[16] + 2) >> 2
	}
	if d {
		switch {
		case b && a:
			ft[0] = (t[1] + 2*t[0] + l[1] + 2) >> 2
		case b:
			ft[0] = (3*t[0] + t[1] + 2) >> 2
		case a:
			ft[0] = (3*t[0] + l[1] + 2) >> 2
		default:
			ft[0] = t[0]
		}
		fl[0] = ft[0]
	}
	if a {
		if d {
			fl[1] = (l[0] + 2*l[1] + l[2] + 2) >> 2
		} else {
			fl[1] = (3*l[1] + l[2] + 2) >> 2
		}
		for y := 1; y < 7; y++ {
			fl[1+y] = (l[y] + 2*l[1+y] + l[2+y] + 2) >> 2
		}
		fl[8] = (l[7] + 3*l[8] + 2) >> 2
	}
	return
}

// intraPredict predicts the intra macroblock and adds its residual.
func (s *sliceDec) intraPredict(i16mode int) {
	m := s.mb
	p := s.pic
	base := s.mbY*16*p.stride + s.mbX*16
	qp := int(m.qp)
	switch m.kind {
	case mbI4:
		ls := &s.scale4[0][qp%6]
		var t, l [17]int
		for blk := 0; blk < 16; blk++ {
			x, y := blkX[blk], blkY[blk]
			r := y/4*4 + x/4
			a, b, _, _ := s.refs(x, y, 4, blk, t[:], l[:])
			dst := p.y[base+y*p.stride+x:]
			predDir(dst, p.stride, 4, int(m.modes[r]), t[:], l[:], a, b)
			if m.nz[r] != 0 {
				lv := &s.lv[blk]
				scale4(lv, ls, qp, false)
				idct4(lv, dst, p.stride)
				clear(lv[:])
			}
		}
	case mbI8:
		var t, l [17]int
		for b8 := 0; b8 < 4; b8++ {
			x, y := b8&1*8, b8>>1*8
			a, b, c, d := s.refs(x, y, 8, b8*4, t[:], l[:])
			ft, fl := filter8(t[:], l[:], a, b, c, d)
			dst := p.y[base+y*p.stride+x:]
			predDir(dst, p.stride, 8, int(m.modes[y/4*4+x/4]), ft[:], fl[:], a, b)
			if m.cbp>>b8&1 != 0 {
				c8 := &s.lv8[b8]
				scale8(c8, &s.scale8[0][qp%6], qp)
				idct8(c8, dst, p.stride)
				clear(c8[:])
			}
		}
	case mbI16:
		s.pred16(i16mode)
		s.lumaResidual()
	}
	s.predChroma()
	s.chromaResidual()
	p.intra[s.addr] = true
	s.saveMotion()
}

func (s *sliceDec) pred16(mode int) {
	p := s.pic
	px, py := s.mbX*16, s.mbY*16
	a, b, d := s.intraOK(s.mbA), s.intraOK(s.mbB), s.intraOK(s.mbD)
	var t, l [17]int // t[0], l[0]: p[-1,-1]
	if b {
		for i := 0; i < 16; i++ {
			t[1+i] = int(p.y[(py-1)*p.stride+px+i])
		}
	}
	if a {
		for j := 0; j < 16; j++ {
			l[1+j] = int(p.y[(py+j)*p.stride+px-1])
		}
	}
	if d {
		t[0] = int(p.y[(py-1)*p.stride+px-1])
		l[0] = t[0]
	}
	planeOrFlat(p.y[py*p.stride+px:], p.stride, 16, 16, mode, t[:], l[:], a, b)
}

// planeOrFlat predicts a w×h block in Intra16x16 or chroma mode (0:
// vertical, 1: horizontal, 2: DC, 3: plane); chroma DC is per 4x4 (see
// predChroma).
func planeOrFlat(dst []byte, stride, w, h, mode int, t, l []int, a, b bool) {
	switch mode {
	case 0:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst[y*stride+x] = uint8(t[1+x])
			}
		}
	case 1:
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst[y*stride+x] = uint8(l[1+y])
			}
		}
	case 2:
		v, sum := 128, 0
		switch {
		case a && b:
			for i := 0; i < 16; i++ {
				sum += t[1+i] + l[1+i]
			}
			v = (sum + 16) >> 5
		case a:
			for i := 0; i < 16; i++ {
				sum += l[1+i]
			}
			v = (sum + 8) >> 4
		case b:
			for i := 0; i < 16; i++ {
				sum += t[1+i]
			}
			v = (sum + 8) >> 4
		}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst[y*stride+x] = uint8(v)
			}
		}
	case 3:
		// t[0] is p[-1,-1].
		hh, vv := 0, 0
		xc, yc := w/2, h/2
		for i := 0; i < xc; i++ {
			hh += (i + 1) * (t[1+xc+i] - t[1+xc-2-i])
		}
		for i := 0; i < yc; i++ {
			vv += (i + 1) * (l[1+yc+i] - l[1+yc-2-i])
		}
		aa := 16 * (l[h] + t[w])
		var bb, cc int
		if w == 16 {
			bb, cc = (5*hh+32)>>6, (5*vv+32)>>6
		} else {
			bb, cc = (34*hh+32)>>6, (34*vv+32)>>6
		}
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst[y*stride+x] = clip1((aa + bb*(x-xc+1) + cc*(y-yc+1) + 16) >> 5)
			}
		}
	}
}

// predChroma predicts the intra macroblock's chroma (8.3.4).
func (s *sliceDec) predChroma() {
	p := s.pic
	m := s.mb
	cx, cy := s.mbX*8, s.mbY*8
	a, b, d := s.intraOK(s.mbA), s.intraOK(s.mbB), s.intraOK(s.mbD)
	mode := [4]int{2, 1, 0, 3}[m.cmode]
	for _, pl := range [][]byte{p.cb, p.cr} {
		var t, l [17]int
		if b {
			for i := 0; i < 8; i++ {
				t[1+i] = int(pl[(cy-1)*p.cstride+cx+i])
			}
		}
		if a {
			for j := 0; j < 8; j++ {
				l[1+j] = int(pl[(cy+j)*p.cstride+cx-1])
			}
		}
		if d {
			t[0] = int(pl[(cy-1)*p.cstride+cx-1])
			l[0] = t[0]
		}
		dst := pl[cy*p.cstride+cx:]
		if mode != 2 {
			planeOrFlat(dst, p.cstride, 8, 8, mode, t[:], l[:], a, b)
			continue
		}
		for blk := 0; blk < 4; blk++ {
			xo, yo := blk&1*4, blk>>1*4
			st, sl := 0, 0
			for i := 0; i < 4; i++ {
				st += t[1+xo+i]
				sl += l[1+yo+i]
			}
			v := 128
			switch {
			case xo == yo: // (0,0) and (4,4)
				switch {
				case a && b:
					v = (st + sl + 4) >> 3
				case a:
					v = (sl + 2) >> 2
				case b:
					v = (st + 2) >> 2
				}
			case xo > 0: // (4,0)
				switch {
				case b:
					v = (st + 2) >> 2
				case a:
					v = (sl + 2) >> 2
				}
			default: // (0,4)
				switch {
				case a:
					v = (sl + 2) >> 2
				case b:
					v = (st + 2) >> 2
				}
			}
			for y := 0; y < 4; y++ {
				for x := 0; x < 4; x++ {
					dst[(yo+y)*p.cstride+xo+x] = uint8(v)
				}
			}
		}
	}
}

// ---- inter prediction

// inter predicts the inter macroblock from its motion and adds its
// residual.
func (s *sliceDec) inter() {
	m := s.mb
	same := func(i, j int) bool { return m.mot[i].ref == m.mot[j].ref && m.mot[i].mv == m.mot[j].mv }
	all := true
	for i := 1; i < 16 && all; i++ {
		all = same(0, i)
	}
	if all {
		s.mc(0, 0, 16, 16, &m.mot[0])
	} else {
		for b8 := 0; b8 < 4; b8++ {
			x4, y4 := b8&1*2, b8>>1*2
			i := y4*4 + x4
			if same(i, i+1) && same(i, i+4) && same(i, i+5) {
				s.mc(x4*4, y4*4, 8, 8, &m.mot[i])
				continue
			}
			for _, k := range [4]int{0, 1, 4, 5} {
				s.mc((x4+k%4)*4, (y4+k/4)*4, 4, 4, &m.mot[i+k])
			}
		}
	}
	if m.kind != mbPSkip && m.kind != mbBSkip {
		s.lumaResidual()
		s.chromaResidual()
	}
	s.pic.intra[s.addr] = false
	s.saveMotion()
}

// mc predicts the w×h block at (x, y) in the macroblock from its motion.
func (s *sliceDec) mc(x, y, w, h int, mo *motion) {
	var pred [2][3][256]uint8 // by list: Y, Cb, Cr
	n := 0
	var used [2]bool
	for l := 0; l < 2; l++ {
		if mo.ref[l] < 0 {
			continue
		}
		used[l] = true
		n++
		var ref *picture
		if int(mo.ref[l]) < len(s.lists[l]) {
			ref = s.lists[l][mo.ref[l]]
		}
		px, py := s.mbX*16+x, s.mbY*16+y
		if ref == nil {
			for c := 0; c < 3; c++ {
				for i := range pred[l][c] {
					pred[l][c][i] = 128
				}
			}
			continue
		}
		mv := mo.mv[l]
		lumaMC(ref, px, py, int(mv[0]), int(mv[1]), w, h, pred[l][0][:])
		chromaMC(ref.cb, ref, px/2, py/2, int(mv[0]), int(mv[1]), w/2, h/2, pred[l][1][:])
		chromaMC(ref.cr, ref, px/2, py/2, int(mv[0]), int(mv[1]), w/2, h/2, pred[l][2][:])
	}
	p := s.pic
	h0 := s.h
	r0, r1 := int(mo.ref[0]), int(mo.ref[1])
	for c := 0; c < 3; c++ {
		pl, stride, bx, by, bw, bh := p.y, p.stride, s.mbX*16+x, s.mbY*16+y, w, h
		if c > 0 {
			pl, stride, bx, by, bw, bh = p.cb, p.cstride, bx/2, by/2, w/2, h/2
			if c == 2 {
				pl = p.cr
			}
		}
		dst := pl[by*stride+bx:]
		switch {
		case h0.weighted:
			logWD := h0.lumaLog2WD
			var w0, w1, o0, o1 int
			if c == 0 {
				if used[0] {
					w0, o0 = h0.lumaW[0][r0], h0.lumaO[0][r0]
				}
				if used[1] {
					w1, o1 = h0.lumaW[1][r1], h0.lumaO[1][r1]
				}
			} else {
				logWD = h0.chromaLog2WD
				if used[0] {
					w0, o0 = h0.chromaW[0][r0][c-1], h0.chromaO[0][r0][c-1]
				}
				if used[1] {
					w1, o1 = h0.chromaW[1][r1][c-1], h0.chromaO[1][r1][c-1]
				}
			}
			if n == 2 {
				weightBi(dst, stride, bw, bh, pred[0][c][:], pred[1][c][:], w0, w1, o0, o1, logWD)
			} else if used[0] {
				weight1(dst, stride, bw, bh, pred[0][c][:], w0, o0, logWD)
			} else {
				weight1(dst, stride, bw, bh, pred[1][c][:], w1, o1, logWD)
			}
		case n == 2 && h0.typ == sliceB && s.pps.weightedBipred == 2:
			w1 := s.implicit[r0][r1]
			weightBi(dst, stride, bw, bh, pred[0][c][:], pred[1][c][:], 64-w1, w1, 0, 0, 5)
		case n == 2:
			for j := 0; j < bh; j++ {
				for i := 0; i < bw; i++ {
					dst[j*stride+i] = uint8((int(pred[0][c][j*bw+i]) + int(pred[1][c][j*bw+i]) + 1) >> 1)
				}
			}
		default:
			src := pred[0][c][:]
			if !used[0] {
				src = pred[1][c][:]
			}
			for j := 0; j < bh; j++ {
				copy(dst[j*stride:j*stride+bw], src[j*bw:j*bw+bw])
			}
		}
	}
}

func weight1(dst []byte, stride, w, h int, p []uint8, wt, o, logWD int) {
	for j := 0; j < h; j++ {
		for i := 0; i < w; i++ {
			v := int(p[j*w+i]) * wt
			if logWD >= 1 {
				v = (v + 1<<(logWD-1)) >> logWD
			}
			dst[j*stride+i] = clip1(v + o)
		}
	}
}

func weightBi(dst []byte, stride, w, h int, p0, p1 []uint8, w0, w1, o0, o1, logWD int) {
	for j := 0; j < h; j++ {
		for i := 0; i < w; i++ {
			v := (int(p0[j*w+i])*w0 + int(p1[j*w+i])*w1 + 1<<logWD) >> (logWD + 1)
			dst[j*stride+i] = clip1(v + (o0+o1+1)>>1)
		}
	}
}

// lumaMC predicts a w×h luma block at (px, py) from ref, moved by
// (mvx, mvy) quarter samples (8.4.2.2.1).
func lumaMC(ref *picture, px, py, mvx, mvy, w, h int, out []uint8) {
	W, H := ref.mbW*16, ref.mbH*16
	x0, y0 := px+mvx>>2, py+mvy>>2
	fx, fy := mvx&3, mvy&3
	// src and o: where sample (x0, y0) is, with 2 samples before it and 3
	// after on each side (the picture's own, or a copy with its edges
	// carried on).
	src, stride := ref.y, ref.stride
	o := y0*stride + x0
	if x0 < 2 || y0 < 2 || x0+w+3 > W || y0+h+3 > H {
		var win [21 * 21]uint8
		ww := w + 5
		for j := 0; j < h+5; j++ {
			row := ref.y[clip3(0, H-1, y0-2+j)*ref.stride:]
			for i := 0; i < ww; i++ {
				win[j*ww+i] = row[clip3(0, W-1, x0-2+i)]
			}
		}
		src, stride, o = win[:], ww, 2*ww+2
	}
	if fx == 0 && fy == 0 {
		for j := 0; j < h; j++ {
			copy(out[j*w:j*w+w], src[o+j*stride:])
		}
		return
	}
	// Half samples: b (horizontal) at rows j0..j0+n, h (vertical) at
	// columns i0..i0+n, j (centre).
	hb := func(j int, dst []int32) { // b1 of row j (relative to y0)
		r := src[o+j*stride-2:]
		for i := 0; i < w; i++ {
			dst[i] = int32(r[i]) - 5*int32(r[i+1]) + 20*int32(r[i+2]) + 20*int32(r[i+3]) - 5*int32(r[i+4]) + int32(r[i+5])
		}
	}
	c := func(v int32) uint8 {
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return uint8(v)
	}
	G := func(i, j int) int32 { return int32(src[o+j*stride+i]) }
	var bv [16]int32
	switch {
	case fy == 0: // b, a, c
		for j := 0; j < h; j++ {
			hb(j, bv[:])
			for i := 0; i < w; i++ {
				v := c((bv[i] + 16) >> 5)
				switch fx {
				case 1:
					v = uint8((int32(v) + G(i, j) + 1) >> 1)
				case 3:
					v = uint8((int32(v) + G(i+1, j) + 1) >> 1)
				}
				out[j*w+i] = v
			}
		}
		return
	case fx == 0: // h, d, n
		for j := 0; j < h; j++ {
			for i := 0; i < w; i++ {
				k := o + j*stride + i
				v := c((int32(src[k-2*stride]) - 5*int32(src[k-stride]) + 20*int32(src[k]) + 20*int32(src[k+stride]) - 5*int32(src[k+2*stride]) + int32(src[k+3*stride]) + 16) >> 5)
				switch fy {
				case 1:
					v = uint8((int32(v) + G(i, j) + 1) >> 1)
				case 3:
					v = uint8((int32(v) + G(i, j+1) + 1) >> 1)
				}
				out[j*w+i] = v
			}
		}
		return
	}
	vh := func(i, j int) uint8 { // h at (i, j)
		k := o + j*stride + i
		return c((int32(src[k-2*stride]) - 5*int32(src[k-stride]) + 20*int32(src[k]) + 20*int32(src[k+stride]) - 5*int32(src[k+2*stride]) + int32(src[k+3*stride]) + 16) >> 5)
	}
	if fx != 2 && fy != 2 { // e, g, p, r: b and h averaged
		bj := 0
		if fy == 3 {
			bj = 1
		}
		hi := 0
		if fx == 3 {
			hi = 1
		}
		for j := 0; j < h; j++ {
			hb(j+bj, bv[:])
			for i := 0; i < w; i++ {
				out[j*w+i] = uint8((int32(c((bv[i]+16)>>5)) + int32(vh(i+hi, j)) + 1) >> 1)
			}
		}
		return
	}
	// j, and f, q, i, k: j averaged with b or h.
	var b1 [21][16]int32 // b1 of rows -2..h+2
	for j := -2; j < h+3; j++ {
		hb(j, b1[j+2][:])
	}
	for j := 0; j < h; j++ {
		for i := 0; i < w; i++ {
			jj := c((b1[j][i] - 5*b1[j+1][i] + 20*b1[j+2][i] + 20*b1[j+3][i] - 5*b1[j+4][i] + b1[j+5][i] + 512) >> 10)
			var v uint8
			switch {
			case fx == 2 && fy == 2:
				v = jj
			case fx == 2: // f, q
				bj := j
				if fy == 3 {
					bj = j + 1
				}
				v = uint8((int32(jj) + int32(c((b1[bj+2][i]+16)>>5)) + 1) >> 1)
			default: // i, k
				hi := i
				if fx == 3 {
					hi = i + 1
				}
				v = uint8((int32(jj) + int32(vh(hi, j)) + 1) >> 1)
			}
			out[j*w+i] = v
		}
	}
}

// chromaMC predicts a w×h chroma block at (cx, cy) of plane pl, moved by
// (mvx, mvy) eighth samples (8.4.2.2.2).
func chromaMC(pl []byte, ref *picture, cx, cy, mvx, mvy, w, h int, out []uint8) {
	W, H := ref.mbW*8, ref.mbH*8
	x0, y0 := cx+mvx>>3, cy+mvy>>3
	fx, fy := mvx&7, mvy&7
	src, stride := pl, ref.cstride
	o := y0*stride + x0
	if x0 < 0 || y0 < 0 || x0+w+1 > W || y0+h+1 > H {
		var win [9 * 9]uint8
		ww := w + 1
		for j := 0; j <= h; j++ {
			row := pl[clip3(0, H-1, y0+j)*stride:]
			for i := 0; i <= w; i++ {
				win[j*ww+i] = row[clip3(0, W-1, x0+i)]
			}
		}
		src, stride, o = win[:], ww, 0
	}
	if fx == 0 && fy == 0 {
		for j := 0; j < h; j++ {
			copy(out[j*w:j*w+w], src[o+j*stride:])
		}
		return
	}
	wa, wb, wc, wd := (8-fx)*(8-fy), fx*(8-fy), (8-fx)*fy, fx*fy
	for j := 0; j < h; j++ {
		r0 := src[o+j*stride:]
		r1 := src[o+(j+1)*stride:]
		for i := 0; i < w; i++ {
			out[j*w+i] = uint8((wa*int(r0[i]) + wb*int(r0[i+1]) + wc*int(r1[i]) + wd*int(r1[i+1]) + 32) >> 6)
		}
	}
}

// conceal fills the macroblocks no slice gave from the last reference
// picture (or grey).
func (d *Decoder) conceal(p *picture) {
	var prev *picture
	for _, q := range d.dpb {
		if q != p && q.ref != unused && (prev == nil || q.id > prev.id) {
			prev = q
		}
	}
	for addr := range d.mbs {
		if d.mbs[addr].slice != 0 {
			continue
		}
		x, y := addr%p.mbW*16, addr/p.mbW*16
		for j := 0; j < 16; j++ {
			o := (y+j)*p.stride + x
			if prev != nil {
				copy(p.y[o:o+16], prev.y[o:o+16])
			} else {
				for i := 0; i < 16; i++ {
					p.y[o+i] = 128
				}
			}
		}
		for j := 0; j < 8; j++ {
			o := (y/2+j)*p.cstride + x/2
			if prev != nil {
				copy(p.cb[o:o+8], prev.cb[o:o+8])
				copy(p.cr[o:o+8], prev.cr[o:o+8])
			} else {
				for i := 0; i < 8; i++ {
					p.cb[o+i], p.cr[o+i] = 128, 128
				}
			}
		}
		for i := addr * 16; i < addr*16+16; i++ {
			p.mot[i] = motion{ref: [2]int8{-1, -1}}
		}
		p.intra[addr] = true
	}
}
