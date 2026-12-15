package aac

import (
	"math"
	"math/cmplx"
)

// sbrQMF is a channel's QMF banks, and its subband samples.
type sbrQMF struct {
	ana   [320]float64
	syn   [1280]float64
	xLow  [40][32]complex128 // by slot (t_HFGen of the frame before's, then this frame's 32) and subband
	xHigh [40][64]complex128 // (the same slots)
	y     [38][64]complex128 // the high band made this frame, in envelope time
	yPrev [38][64]complex128
}

var (
	anaCos, anaSin [32][64]float64
	synCos, synSin [128][64]float64
)

func init() {
	for k := range 32 {
		for n := range 64 {
			a := math.Pi * (float64(k) + 0.5) * (2*float64(n) - 0.5) / 64
			anaCos[k][n], anaSin[k][n] = 2*math.Cos(a), 2*math.Sin(a)
		}
	}
	for n := range 128 {
		for k := range 64 {
			a := math.Pi * (float64(k) + 0.5) * (2*float64(n) - 255) / 128
			synCos[n][k], synSin[n][k] = math.Cos(a)/64, math.Sin(a)/64
		}
	}
}

// analysis splits 1024 samples into 32 slots of 32 subbands (4.6.18.4.1),
// after the last t_HFGen slots of the frame before.
func (q *sbrQMF) analysis(in []float64) {
	copy(q.xLow[:sbrHFGen], q.xLow[32:])
	var u [64]float64
	for l := range 32 {
		copy(q.ana[32:], q.ana[:288])
		for n := range 32 {
			q.ana[31-n] = in[32*l+n]
		}
		for n := range 64 {
			sum := 0.0
			for j := range 5 {
				sum += q.ana[n+64*j] * qmfWindow[2*(n+64*j)]
			}
			u[n] = sum
		}
		for k := range 32 {
			re, im := 0.0, 0.0
			for n, v := range u {
				re += v * anaCos[k][n]
				im += v * anaSin[k][n]
			}
			q.xLow[sbrHFGen+l][k] = complex(re, im)
		}
	}
}

// synthesis joins 32 slots of 64 subbands into 2048 samples (4.6.18.4.2).
func (q *sbrQMF) synthesis(x *[32][64]complex128, out []float64) {
	var re, im [64]float64
	for l := range 32 {
		copy(q.syn[128:], q.syn[:1152])
		for k := range 64 {
			re[k], im[k] = real(x[l][k]), imag(x[l][k])
		}
		for n := range 128 {
			s := 0.0
			c, sn := &synCos[n], &synSin[n]
			for k := range 64 {
				s += re[k]*c[k] - im[k]*sn[k]
			}
			q.syn[n] = s
		}
		for n := range 64 {
			s := 0.0
			for i := range 5 {
				s += q.syn[256*i+n]*qmfWindow[128*i+n] + q.syn[256*i+192+n]*qmfWindow[128*i+64+n]
			}
			out[64*l+n] = s
		}
	}
}

// subbands makes a channel's frame of QMF subband samples: the core's
// low band, and (if this frame has SBR data) the high band made from it.
func (s *sbrState) subbands(ci int, in []float64, x *[32][64]complex128) {
	c := s.ch[ci]
	q := &c.qmf
	q.analysis(in)
	on := s.data && s.have
	if on {
		s.hfGenerate(c)
		s.hfAdjust(c)
	}
	// The frame before's high band, where its envelopes ran on into this
	// frame; then this frame's.
	lTemp := max(2*c.tELast-32, 0)
	for l := range 32 {
		kx, m, y := c.kxPrev, c.mPrev, &q.yPrev[min(l+32, 37)]
		if l >= lTemp {
			kx, m, y = 32, 0, &q.y[l]
			if on {
				kx, m = s.kx, s.m
			}
		}
		for k := range kx {
			x[l][k] = q.xLow[l+sbrHFAdj][k]
		}
		for k := kx; k < kx+m; k++ {
			x[l][k] = y[k]
		}
		for k := kx + m; k < 64; k++ {
			x[l][k] = 0
		}
	}
	if on {
		c.tELast, c.kxPrev, c.mPrev = c.tE[c.numEnv], s.kx, s.m
		q.yPrev = q.y
	} else {
		c.tELast, c.kxPrev, c.mPrev = sbrSlots, 32, 0
		c.histOK = false
	}
}

// process is a channel's frame: 1024 core samples in, 2048 out.
func (s *sbrState) process(ci int, in, out []float64) {
	var x [32][64]complex128
	s.subbands(ci, in, &x)
	s.ch[ci].qmf.synthesis(&x, out)
}

// hfGenerate copies the low band up, its spectral flatness evened by
// inverse filtering as the bitstream says (4.6.18.6).
func (s *sbrState) hfGenerate(c *sbrChannel) {
	q := &c.qmf
	nq := len(s.noise) - 1
	var bw [5]float64
	for i := range nq {
		nb := 0.0
		switch c.invf[i] {
		case 0:
			if c.invfPrev[i] == 1 {
				nb = 0.6
			}
		case 1:
			nb = 0.75
			if c.invfPrev[i] == 0 {
				nb = 0.6
			}
		case 2:
			nb = 0.9
		case 3:
			nb = 0.98
		}
		b := 0.90625*nb + 0.09375*c.bwPrev[i]
		if nb < c.bwPrev[i] {
			b = 0.75*nb + 0.25*c.bwPrev[i]
		}
		if b < 0.015625 {
			b = 0
		}
		bw[i] = min(b, 0.99609375)
	}
	c.bwPrev, c.invfPrev = bw, c.invf
	var a0, a1 [32]complex128
	var done [32]bool
	l0, l1 := 2*c.tE[0], 2*c.tE[c.numEnv]
	k := s.kx
	for i, size := range s.patchSize {
		for x := range size {
			p := s.patchStart[i] + x
			if !done[p] {
				a0[p], a1[p] = predict(&q.xLow, p)
				done[p] = true
			}
			g := 0
			for g+1 < nq && s.noise[g+1] <= k {
				g++
			}
			b := bw[g]
			c0, c1 := complex(b, 0)*a0[p], complex(b*b, 0)*a1[p]
			for l := l0; l < l1; l++ {
				q.xHigh[l+sbrHFAdj][k] = q.xLow[l+sbrHFAdj][p] + c0*q.xLow[l+sbrHFAdj-1][p] + c1*q.xLow[l+sbrHFAdj-2][p]
			}
			k++
		}
	}
}

// predict is a subband's second order linear prediction coefficients, by
// the covariance method.
func predict(x *[40][32]complex128, p int) (a0, a1 complex128) {
	var p01, p02, p12 complex128
	var p11, p22 float64
	for n := range 2*sbrSlots + 6 {
		x0, x1, x2 := x[n+2][p], x[n+1][p], x[n][p]
		p01 += x0 * cmplx.Conj(x1)
		p02 += x0 * cmplx.Conj(x2)
		p12 += x1 * cmplx.Conj(x2)
		p11 += real(x1)*real(x1) + imag(x1)*imag(x1)
		p22 += real(x2)*real(x2) + imag(x2)*imag(x2)
	}
	d := p22*p11 - (real(p12)*real(p12)+imag(p12)*imag(p12))/(1+1e-6)
	if d != 0 {
		a1 = (p01*p12 - p02*complex(p11, 0)) / complex(d, 0)
	}
	if p11 != 0 {
		a0 = -(p01 + a1*cmplx.Conj(p12)) / complex(p11, 0)
	}
	if cmplx.Abs(a0) >= 4 || cmplx.Abs(a1) >= 4 {
		return 0, 0
	}
	return a0, a1
}

var sbrSmooth = [5]float64{0.33333333333333, 0.30150283239582, 0.21816949906249, 0.11516383427084, 0.03183050093751}

// hfAdjust brings the copied high band to the envelopes' energies, and
// adds the noise floor and sinusoids (4.6.18.7).
func (s *sbrState) hfAdjust(c *sbrChannel) {
	q := &c.qmf
	kx, M, ne := s.kx, s.m, c.numEnv
	reset := s.reset || !c.histOK || c.kxPrev != kx || c.mPrev != M
	if reset {
		c.sIndexLast = [64]bool{}
	}
	eA0, eA1 := -1, c.lA
	if c.lAWasLast {
		eA0 = 0
	}
	limGain := [4]float64{0.70795, 1, 1.41254, 1e10}[s.hdr.limiterGains]
	const eps = 1e-12
	var G, Qm, Sm [5][64]float64
	var sIdx [5][64]bool
	for l := range ne {
		table := s.low
		if c.freqRes[l] == 1 {
			table = s.high
		}
		nl := 0
		if c.numNoise == 2 && c.tE[l] >= c.tQ[1] {
			nl = 1
		}
		if c.harmonic {
			for i := range len(s.high) - 1 {
				mm := (s.high[i]+s.high[i+1])/2 - kx
				sIdx[l][mm] = c.addHarmonic[i] && (l >= eA1 || c.sIndexLast[mm])
			}
		}
		var eOrig, qOrig, eCurr [64]float64
		var sMapped [64]bool
		for b := range len(table) - 1 {
			lo, hi := table[b]-kx, table[b+1]-kx
			any := false
			for m := lo; m < hi; m++ {
				any = any || sIdx[l][m]
			}
			for m := lo; m < hi; m++ {
				eOrig[m], sMapped[m] = c.eOrig[l][b], any
			}
		}
		for b := range len(s.noise) - 1 {
			for m := s.noise[b] - kx; m < s.noise[b+1]-kx; m++ {
				qOrig[m] = c.qOrig[nl][b]
			}
		}
		i0, i1 := 2*c.tE[l], 2*c.tE[l+1]
		energy := func(m int) float64 {
			sum := 0.0
			for i := i0; i < i1; i++ {
				v := q.xHigh[i+sbrHFAdj][m+kx]
				sum += real(v)*real(v) + imag(v)*imag(v)
			}
			return sum
		}
		if s.hdr.interpolFreq == 1 {
			for m := range M {
				eCurr[m] = energy(m) / float64(i1-i0)
			}
		} else {
			for b := range len(table) - 1 {
				lo, hi := table[b]-kx, table[b+1]-kx
				sum := 0.0
				for m := lo; m < hi; m++ {
					sum += energy(m)
				}
				for m := lo; m < hi; m++ {
					eCurr[m] = sum / float64((hi-lo)*(i1-i0))
				}
			}
		}
		delta := l != eA0 && l != eA1
		for m := range M {
			t := eOrig[m] / (1 + qOrig[m])
			Qm[l][m] = math.Sqrt(t * qOrig[m])
			if sIdx[l][m] {
				Sm[l][m] = math.Sqrt(t)
			}
			if !sMapped[m] {
				d := 1.0
				if delta {
					d = 1 + qOrig[m]
				}
				G[l][m] = math.Sqrt(eOrig[m] / ((1 + eCurr[m]) * d))
			} else {
				G[l][m] = math.Sqrt(eOrig[m] * qOrig[m] / ((1 + eCurr[m]) * (1 + qOrig[m])))
			}
		}
		// The limiter, and its boost.
		for j := 0; j+1 < len(s.lim); j++ {
			lo, hi := max(s.lim[j]-kx, 0), min(s.lim[j+1]-kx, M)
			sumO, sumC := 0.0, 0.0
			for m := lo; m < hi; m++ {
				sumO += eOrig[m]
				sumC += eCurr[m]
			}
			gMax := min(limGain*math.Sqrt((eps+sumO)/(eps+sumC)), 1e5)
			for m := lo; m < hi; m++ {
				if g := G[l][m]; g > gMax {
					Qm[l][m] *= gMax / g
					G[l][m] = gMax
				}
			}
			sumB := 0.0
			for m := lo; m < hi; m++ {
				sumB += eCurr[m] * G[l][m] * G[l][m]
				if Sm[l][m] != 0 {
					sumB += Sm[l][m] * Sm[l][m]
				} else if delta {
					sumB += Qm[l][m] * Qm[l][m]
				}
			}
			boost := min(math.Sqrt((eps+sumO)/(eps+sumB)), 1.584893192)
			for m := lo; m < hi; m++ {
				G[l][m] *= boost
				Qm[l][m] *= boost
				Sm[l][m] *= boost
			}
		}
	}
	// Assembling: the gains smoothed over time (but not over a
	// transient), the noise, and the sinusoids.
	smoothing := s.hdr.smoothingMode == 0
	if reset {
		for j := range c.gHist {
			c.gHist[j], c.qHist[j] = G[0], Qm[0]
		}
	}
	q.y = [38][64]complex128{}
	noise, sine := c.indexNoise, c.indexSine
	h := &sbrSmooth
	for l := range ne {
		transient := l == eA0 || l == eA1
		for i := 2 * c.tE[l]; i < 2*c.tE[l+1]; i++ {
			for m := range M {
				k := m + kx
				g, qf := G[l][m], Qm[l][m]
				if smoothing && !transient {
					g = h[0]*g + h[1]*c.gHist[3][m] + h[2]*c.gHist[2][m] + h[3]*c.gHist[1][m] + h[4]*c.gHist[0][m]
					qf = h[0]*qf + h[1]*c.qHist[3][m] + h[2]*c.qHist[2][m] + h[3]*c.qHist[1][m] + h[4]*c.qHist[0][m]
				}
				v := q.xHigh[i+sbrHFAdj][k] * complex(g, 0)
				noise = (noise + 1) & 511
				if sm := Sm[l][m]; sm != 0 {
					if k&1 == 1 && sine&1 == 1 {
						sm = -sm
					}
					switch sine {
					case 0:
						v += complex(sm, 0)
					case 1:
						v += complex(0, sm)
					case 2:
						v -= complex(sm, 0)
					case 3:
						v -= complex(0, sm)
					}
				} else if !transient {
					v += complex(qf*sbrNoise[noise][0], qf*sbrNoise[noise][1])
				}
				q.y[i][k] = v
			}
			copy(c.gHist[:3], c.gHist[1:])
			copy(c.qHist[:3], c.qHist[1:])
			c.gHist[3], c.qHist[3] = G[l], Qm[l]
			sine = (sine + 1) & 3
		}
	}
	c.indexNoise, c.indexSine = noise, sine
	c.lAWasLast = c.lA == ne
	c.sIndexLast = sIdx[ne-1]
	c.histOK = true
}
