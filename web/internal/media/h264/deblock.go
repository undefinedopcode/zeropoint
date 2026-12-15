package h264

// The deblocking filter (8.7).

// nzMask is which of a macroblock's 4x4 luma blocks have levels that
// aren't 0, as the filter sees them (an 8x8 transform's block: all four).
func nzMask(m *mbInfo) uint16 {
	var k uint16
	for i := 0; i < 16; i++ {
		if m.nz[i] != 0 {
			k |= 1 << i
		}
	}
	if m.t8 {
		for b8 := 0; b8 < 4; b8++ {
			q := uint16(0x33) << (b8&1*2 + b8>>1*8)
			if k&q != 0 {
				k |= q
			}
		}
	}
	return k
}

func (d *Decoder) deblock(p *picture) {
	mbW, mbH := p.mbW, p.mbH
	masks := make([]uint16, len(d.mbs))
	for i := range d.mbs {
		masks[i] = nzMask(&d.mbs[i])
	}
	for my := 0; my < mbH; my++ {
		for mx := 0; mx < mbW; mx++ {
			addr := my*mbW + mx
			q := &d.mbs[addr]
			if q.slice == 0 {
				continue
			}
			sp := &d.slicePs[q.slice-1]
			if sp.disable == 1 {
				continue
			}
			var left, top *mbInfo
			if mx > 0 {
				if l := &d.mbs[addr-1]; l.slice != 0 && (sp.disable != 2 || l.slice == q.slice) {
					left = l
				}
			}
			if my > 0 {
				if t := &d.mbs[addr-mbW]; t.slice != 0 && (sp.disable != 2 || t.slice == q.slice) {
					top = t
				}
			}
			d.deblockMB(p, mx, my, q, left, top, masks, sp)
		}
	}
}

func qpOf(m *mbInfo) int {
	if m.kind == mbPCM {
		return 0
	}
	return int(m.qp)
}

func (d *Decoder) deblockMB(p *picture, mx, my int, q, left, top *mbInfo, masks []uint16, sp *sliceParams) {
	addr := my*p.mbW + mx
	qMask := masks[addr]
	for dir := 0; dir < 2; dir++ { // vertical edges, then horizontal
		nb := left
		if dir == 1 {
			nb = top
		}
		var bs [4][4]int // by edge, then 4-sample segment
		for e := 0; e < 4; e++ {
			if e == 0 && nb == nil {
				continue
			}
			for k := 0; k < 4; k++ {
				// The 4x4 blocks either side: q's at (x, y), p's before it.
				x, y := e, k
				if dir == 1 {
					x, y = k, e
				}
				qi := y*4 + x
				pm, pMask, pi := q, qMask, 0
				if e == 0 {
					pm = nb
					if dir == 0 {
						pMask, pi = masks[addr-1], y*4+3
					} else {
						pMask, pi = masks[addr-p.mbW], 12+x
					}
				} else if dir == 0 {
					pi = qi - 1
				} else {
					pi = qi - 4
				}
				switch {
				case q.intra() || pm.intra():
					bs[e][k] = 3
					if e == 0 {
						bs[e][k] = 4
					}
				case qMask>>qi&1 != 0 || pMask>>pi&1 != 0:
					bs[e][k] = 2
				case motionDiffers(&pm.mot[pi], &q.mot[qi]):
					bs[e][k] = 1
				}
			}
		}
		// Luma.
		qpQ := qpOf(q)
		for e := 0; e < 4; e++ {
			if e == 0 && nb == nil || q.t8 && e&1 == 1 {
				continue
			}
			qpP := qpQ
			if e == 0 {
				qpP = qpOf(nb)
			}
			qav := (qpP + qpQ + 1) >> 1
			var off, step, along int
			if dir == 0 {
				off, step, along = (my*16)*p.stride+mx*16+e*4, 1, p.stride
			} else {
				off, step, along = (my*16+e*4)*p.stride+mx*16, p.stride, 1
			}
			filterEdge(p.y, off, step, along, 16, &bs[e], qav, sp, false)
		}
		// Chroma: its edges 0 and 4 are luma's 0 and 8.
		for c := 0; c < 2; c++ {
			pl := p.cb
			if c == 1 {
				pl = p.cr
			}
			for _, e := range [2]int{0, 2} {
				if e == 0 && nb == nil {
					continue
				}
				qcQ := chromaQPFor(qpQ, sp.chromaQPOffset[c])
				qcP := qcQ
				if e == 0 {
					qcP = chromaQPFor(qpOf(nb), sp.chromaQPOffset[c])
				}
				qav := (qcP + qcQ + 1) >> 1
				var off, step, along int
				if dir == 0 {
					off, step, along = (my*8)*p.cstride+mx*8+e*2, 1, p.cstride
				} else {
					off, step, along = (my*8+e*2)*p.cstride+mx*8, p.cstride, 1
				}
				filterEdge(pl, off, step, along, 8, &bs[e], qav, sp, true)
			}
		}
	}
}

func chromaQPFor(qp, offset int) int { return int(chromaQP[clip3(0, 51, qp+offset)]) }

// motionDiffers says whether two inter blocks' motion makes their edge's
// bS 1 (8.7.2.1).
func motionDiffers(p, q *motion) bool {
	np, nq := 0, 0
	for l := 0; l < 2; l++ {
		if p.ref[l] >= 0 {
			np++
		}
		if q.ref[l] >= 0 {
			nq++
		}
	}
	if np != nq {
		return true
	}
	far := func(a, b [2]int16) bool { return abs(int(a[0])-int(b[0])) >= 4 || abs(int(a[1])-int(b[1])) >= 4 }
	if np == 1 {
		lp, lq := 0, 0
		if p.ref[0] < 0 {
			lp = 1
		}
		if q.ref[0] < 0 {
			lq = 1
		}
		return p.pic[lp] != q.pic[lq] || far(p.mv[lp], q.mv[lq])
	}
	p0, p1, q0, q1 := p.pic[0], p.pic[1], q.pic[0], q.pic[1]
	if !(p0 == q0 && p1 == q1 || p0 == q1 && p1 == q0) {
		return true
	}
	if p0 != p1 {
		if p0 == q0 {
			return far(p.mv[0], q.mv[0]) || far(p.mv[1], q.mv[1])
		}
		return far(p.mv[0], q.mv[1]) || far(p.mv[1], q.mv[0])
	}
	return (far(p.mv[0], q.mv[0]) || far(p.mv[1], q.mv[1])) && (far(p.mv[0], q.mv[1]) || far(p.mv[1], q.mv[0]))
}

// filterEdge filters n samples along an edge: at off the first q0,
// step across the edge, along to the next; bs by 4 luma samples.
func filterEdge(pl []byte, off, step, along, n int, bs *[4]int, qav int, sp *sliceParams, chroma bool) {
	ia := clip3(0, 51, qav+sp.alpha)
	ib := clip3(0, 51, qav+sp.beta)
	alpha, beta := int(alphaTab[ia]), int(betaTab[ib])
	if alpha == 0 || beta == 0 {
		return
	}
	per := 4
	if chroma {
		per = 2
	}
	for k := 0; k < n; k++ {
		b := bs[k/per]
		if b == 0 {
			continue
		}
		o := off + k*along
		p0, q0 := int(pl[o-step]), int(pl[o])
		p1, q1 := int(pl[o-2*step]), int(pl[o+step])
		if abs(p0-q0) >= alpha || abs(p1-p0) >= beta || abs(q1-q0) >= beta {
			continue
		}
		if chroma {
			if b < 4 {
				tc := int(tc0Tab[ia][b-1]) + 1
				delta := clip3(-tc, tc, ((q0-p0)<<2+(p1-q1)+4)>>3)
				pl[o-step] = clip1(p0 + delta)
				pl[o] = clip1(q0 - delta)
			} else {
				pl[o-step] = uint8((2*p1 + p0 + q1 + 2) >> 2)
				pl[o] = uint8((2*q1 + q0 + p1 + 2) >> 2)
			}
			continue
		}
		p2, q2 := int(pl[o-3*step]), int(pl[o+2*step])
		ap, aq := abs(p2-p0), abs(q2-q0)
		if b < 4 {
			tc0 := int(tc0Tab[ia][b-1])
			tc := tc0 + b2i(ap < beta) + b2i(aq < beta)
			delta := clip3(-tc, tc, ((q0-p0)<<2+(p1-q1)+4)>>3)
			pl[o-step] = clip1(p0 + delta)
			pl[o] = clip1(q0 - delta)
			if ap < beta {
				pl[o-2*step] = uint8(p1 + clip3(-tc0, tc0, (p2+(p0+q0+1)>>1-p1<<1)>>1))
			}
			if aq < beta {
				pl[o+step] = uint8(q1 + clip3(-tc0, tc0, (q2+(p0+q0+1)>>1-q1<<1)>>1))
			}
			continue
		}
		p3, q3 := int(pl[o-4*step]), int(pl[o+3*step])
		small := abs(p0-q0) < alpha>>2+2
		if ap < beta && small {
			pl[o-step] = uint8((p2 + 2*p1 + 2*p0 + 2*q0 + q1 + 4) >> 3)
			pl[o-2*step] = uint8((p2 + p1 + p0 + q0 + 2) >> 2)
			pl[o-3*step] = uint8((2*p3 + 3*p2 + p1 + p0 + q0 + 4) >> 3)
		} else {
			pl[o-step] = uint8((2*p1 + p0 + q1 + 2) >> 2)
		}
		if aq < beta && small {
			pl[o] = uint8((p1 + 2*p0 + 2*q0 + 2*q1 + q2 + 4) >> 3)
			pl[o+step] = uint8((p0 + q0 + q1 + q2 + 2) >> 2)
			pl[o+2*step] = uint8((2*q3 + 3*q2 + q1 + q0 + p0 + 4) >> 3)
		} else {
			pl[o] = uint8((2*q1 + q0 + p1 + 2) >> 2)
		}
	}
}
