package aac

import "math"

// Parametric Stereo (HE-AAC v2), as the baseline decodes it: ISO/IEC
// 14496-3 8.6.4. A mono element's QMF subband signal is split further at
// its lowest bands (into 71 hybrid bands), decorrelated, and mixed into
// two channels by 20 bands' inter-channel level differences (IID) and
// correlations (ICC). 34-band parameters are mapped onto the 20, and the
// phase parameters (IPD/OPD, in the extension) are left out, as the
// baseline does.

const (
	psBands    = 71 // 10 hybrid, then QMF 3..63
	psParBands = 20
	psAllpass  = 30 // bands decorrelated by all-pass filters; then delays
	psShort    = 42 // from here, the delay's 1 slot (before, 14)
	psSlots    = 32
)

var (
	psKToI    [psBands]int // a band's parameter band
	psPhi     [psAllpass]complex128
	psQ       [psAllpass][3]complex128
	psDecay   [psAllpass]float64
	psIIDdB   = []float64{-25, -18, -14, -10, -7, -4, -2, 0, 2, 4, 7, 10, 14, 18, 25}
	psIIDFine = []float64{-50, -45, -40, -35, -30, -25, -22, -19, -16, -13, -10, -8, -6, -4, -2,
		0, 2, 4, 6, 8, 10, 13, 16, 19, 22, 25, 30, 35, 40, 45, 50}
	psICC = []float64{1, 0.937, 0.84118, 0.60092, 0.36764, 0, -0.589, -1}
	// The hybrid filters' prototypes (13 taps, symmetric).
	psG8 = [13]float64{0.00746082949812, 0.02270420949825, 0.04546865930473, 0.07266113929591,
		0.09885108575264, 0.11793710567217, 0.125, 0.11793710567217, 0.09885108575264,
		0.07266113929591, 0.04546865930473, 0.02270420949825, 0.00746082949812}
	psG2 = [13]float64{0, 0.01899487526049, 0, -0.07293139167538, 0, 0.30596630545168, 0.5,
		0.30596630545168, 0, -0.07293139167538, 0, 0.01899487526049, 0}
	psH8 [8][13]complex128 // the 8-band filters (QMF band 0)
)

func init() {
	// Bands' parameter bands: the hybrid bands' (in frequency order: -3/8,
	// -1/8, 1/8, 3/8, 5/8, 7/8 of QMF band 0, the halves of 1 and of 2),
	// then QMF bands'.
	copy(psKToI[:], []int{1, 0, 0, 1, 2, 3, 4, 5, 6, 7})
	borders := []int{3, 4, 5, 6, 7, 8, 9, 11, 14, 18, 23, 35, 64}
	for i := range len(borders) - 1 {
		for k := borders[i]; k < borders[i+1]; k++ {
			psKToI[k+7] = 8 + i
		}
	}
	// The decorrelators' all-pass filters: fractional delays by each
	// band's centre frequency.
	centres := []float64{-3, -1, 1, 3, 5, 7, 10, 14, 18, 22}
	q := []float64{0.43, 0.75, 0.347}
	for k := range psAllpass {
		f := float64(k-7) + 0.5
		decay := 1.0
		if k < 10 {
			f = centres[k] / 8
		} else {
			decay = min(1, max(0, 1-0.05*float64(k-10)))
		}
		psDecay[k] = decay
		psPhi[k] = expi(-math.Pi * 0.39 * f)
		for m := range 3 {
			psQ[k][m] = expi(-math.Pi * q[m] * f)
		}
	}
	for k := range 8 {
		for n := range 13 {
			psH8[k][n] = complex(psG8[n], 0) * expi(2*math.Pi/8*(float64(k)+0.5)*float64(n-6))
		}
	}
}

func expi(a float64) complex128 { return complex(math.Cos(a), math.Sin(a)) }

type psState struct {
	have                 bool // a header's come
	enableIID, enableICC bool
	enableExt            bool
	iidMode, iccMode     int
	numEnv               int
	border               [7]int
	iid, icc             [6][34]int
	nIIDLast, nICCLast   int
	ok                   bool // this frame's parameters are good

	// The signal processing's state.
	hybIn    [3][44]complex128 // QMF bands 0-2: 6 slots before this frame's, its 32, 6 after
	delay    [psBands][14 + psSlots]complex128
	apDelay  [psAllpass][3][5 + psSlots]complex128
	peak     [psParBands]float64
	smooth   [psParBands]float64
	peakDiff [psParBands]float64
	h        [4][psParBands]float64 // the last envelope's mixing (h11, h12, h21, h22)
}

func newPS() *psState {
	p := &psState{}
	for b := range psParBands {
		p.h[0][b], p.h[1][b] = 1, 1
	}
	return p
}

// parse reads ps_data(), of at most left bits: the bits it read.
func (p *psState) parse(b *sbrReader, left int) int {
	start := b.r.Position()
	used := func() int { return b.r.Position() - start }
	p.ok = false
	if b.flag() {
		p.enableIID = b.flag()
		if p.enableIID {
			p.iidMode = b.u(3)
		}
		p.enableICC = b.flag()
		if p.enableICC {
			p.iccMode = b.u(3)
		}
		p.enableExt = b.flag()
		p.have = true
	}
	class := b.u(1)
	oldEnv := p.numEnv
	idx := b.u(2)
	if class == 0 {
		p.numEnv = [4]int{0, 1, 2, 4}[idx]
	} else {
		p.numEnv = idx + 1
	}
	p.border[0] = -1
	for e := 1; e <= p.numEnv; e++ {
		if class == 1 {
			p.border[e] = b.u(5)
		} else {
			p.border[e] = e*psSlots/p.numEnv - 1
		}
	}
	bad := !p.have || p.iidMode > 5 || p.iccMode > 5
	nIID := [3]int{10, 20, 34}[p.iidMode%3]
	nICC := [3]int{10, 20, 34}[p.iccMode%3]
	fine := p.iidMode >= 3
	maxIID := 7
	if fine {
		maxIID = 15
	}
	read := func(par *[6][34]int, n, nLast, tBook, fBook, lo, hi int) {
		for e := range p.numEnv {
			dt := b.flag()
			if !dt {
				v := 0
				for k := range n {
					v += b.huff2(fBook)
					par[e][k] = v
				}
			} else {
				prev, pn := par[max(e-1, 0)], n
				if e == 0 {
					prev, pn = par[max(oldEnv-1, 0)], nLast
					if oldEnv == 0 {
						prev = par[0]
					}
				}
				for k := range n {
					pk := k
					switch {
					case pn == 2*n:
						pk = 2 * k
					case 2*pn == n:
						pk = k / 2
					case pn != n:
						pk = -1
					}
					v := 0
					if pk >= 0 {
						v = prev[pk]
					}
					par[e][k] = v + b.huff2(tBook)
				}
			}
			for k := range n {
				if par[e][k] < lo || par[e][k] > hi {
					bad = true
				}
			}
		}
	}
	if p.enableIID {
		t, f := 0, 1
		if fine {
			t, f = 2, 3
		}
		read(&p.iid, nIID, p.nIIDLast, t, f, -maxIID, maxIID)
	}
	if p.enableICC {
		read(&p.icc, nICC, p.nICCLast, 4, 5, 0, 7)
	}
	if p.enableExt {
		n := b.u(4)
		if n == 15 {
			n += b.u(8)
		}
		for k := 8 * n; k > 0 && b.err == nil; k -= min(k, 32) {
			b.u(min(k, 32))
		}
	}
	if b.err != nil || used() > left {
		return used()
	}
	for e := 1; e <= p.numEnv; e++ {
		if p.border[e] <= p.border[e-1] || p.border[e] >= psSlots {
			bad = true
		}
	}
	if bad {
		p.numEnv = 0
		return used()
	}
	if !p.enableIID {
		p.iid = [6][34]int{}
	}
	if !p.enableICC {
		p.icc = [6][34]int{}
	}
	// An envelope to the frame's end, holding the last's parameters (or,
	// with none this frame, the frame before's).
	if p.numEnv == 0 || p.border[p.numEnv] < psSlots-1 {
		src := p.numEnv - 1
		if p.numEnv == 0 {
			src = oldEnv - 1
		}
		if src >= 0 && src != p.numEnv {
			p.iid[p.numEnv], p.icc[p.numEnv] = p.iid[src], p.icc[src]
		}
		p.numEnv++
		p.border[p.numEnv] = psSlots - 1
	}
	if p.numEnv > 5 {
		p.numEnv = 0
		return used()
	}
	p.nIIDLast, p.nICCLast = nIID, nICC
	if !p.enableIID {
		p.nIIDLast = 20
	}
	if !p.enableICC {
		p.nICCLast = 20
	}
	p.ok = true
	return used()
}

// huff2 reads a PS codeword.
func (b *sbrReader) huff2(book int) int {
	t := psBooks[book]
	i := 0
	for range 32 {
		v := t[i][b.u(1)]
		if b.err != nil {
			return 0
		}
		if v < 0 {
			return int(v) + 64
		}
		if int(v) >= len(t) {
			break
		}
		i = int(v)
	}
	b.err = errSBR
	return 0
}

// to20 maps an envelope's parameters (of 10, 20 or 34 bands) onto 20.
func to20(par []int, n int) [psParBands]int {
	var o [psParBands]int
	switch n {
	case 10:
		for b := range 10 {
			o[2*b], o[2*b+1] = par[b], par[b]
		}
	case 20:
		copy(o[:], par[:20])
	case 34:
		o[0] = (2*par[0] + par[1]) / 3
		o[1] = (par[1] + 2*par[2]) / 3
		o[2] = (2*par[3] + par[4]) / 3
		o[3] = (par[4] + 2*par[5]) / 3
		o[4] = (par[6] + par[7]) / 2
		o[5] = (par[8] + par[9]) / 2
		o[6] = par[10]
		o[7] = par[11]
		o[8] = (par[12] + par[13]) / 2
		o[9] = (par[14] + par[15]) / 2
		o[10] = par[16]
		o[11] = par[17]
		o[12] = par[18]
		o[13] = par[19]
		o[14] = (par[20] + par[21]) / 2
		o[15] = (par[22] + par[23]) / 2
		o[16] = (par[24] + par[25]) / 2
		o[17] = (par[26] + par[27]) / 2
		o[18] = (par[28] + par[29] + par[30] + par[31]) / 4
		o[19] = (par[32] + par[33]) / 2
	}
	return o
}

// mixing is a parameter band's mixing matrix (h11, h12, h21, h22), by
// its IID and ICC (the "Ra" mixing; "Rb" for ICC modes from 3).
func (p *psState) mixing(iid, icc int) [4]float64 {
	db := psIIDdB
	if p.iidMode >= 3 {
		db = psIIDFine
	}
	c := math.Pow(10, db[iid+len(db)/2]/20)
	if p.iccMode < 3 {
		c1 := math.Sqrt2 / math.Sqrt(1+c*c)
		c2 := c * c1
		alpha := 0.5 * math.Acos(psICC[icc])
		beta := alpha * (c1 - c2) / math.Sqrt2
		return [4]float64{c2 * math.Cos(beta+alpha), c1 * math.Cos(beta-alpha), c2 * math.Sin(beta+alpha), c1 * math.Sin(beta-alpha)}
	}
	rho := max(psICC[icc], 0.05)
	alpha := 0.5 * math.Atan2(2*c*rho, c*c-1)
	mu := c + 1/c
	mu = math.Sqrt(1 + (4*rho*rho-4)/(mu*mu))
	gamma := math.Atan(math.Sqrt((1 - mu) / (1 + mu)))
	if alpha < 0 {
		alpha += math.Pi / 2
	}
	return [4]float64{math.Sqrt2 * math.Cos(alpha) * math.Cos(gamma), math.Sqrt2 * math.Sin(alpha) * math.Cos(gamma),
		-math.Sqrt2 * math.Sin(alpha) * math.Sin(gamma), math.Sqrt2 * math.Cos(alpha) * math.Sin(gamma)}
}

// processPS is a mono element's frame made stereo.
func (s *sbrState) processPS(in, l, r []float64) {
	var x [32][64]complex128
	s.subbands(0, in, &x)
	p := s.ps
	if p == nil || !p.have {
		s.ch[0].qmf.synthesis(&x, l)
		copy(r, l)
		return
	}
	var xl, xr [32][64]complex128
	p.apply(&x, &s.ch[0].qmf.xLow, &xl, &xr)
	s.ch[0].qmf.synthesis(&xl, l)
	s.ch[1].qmf.synthesis(&xr, r)
}

// apply makes a frame's two channels' subband samples.
func (p *psState) apply(x *[32][64]complex128, xLow *[40][32]complex128, xl, xr *[32][64]complex128) {
	var sig, dec [psBands][psSlots]complex128
	// Hybrid analysis. QMF bands 0-2 are filtered about each slot (6
	// slots either side: those after this frame's are the low band's, in
	// the QMF analysis's look-ahead).
	for k := range 3 {
		in := &p.hybIn[k]
		for n := range 32 {
			in[n+6] = x[n][k]
		}
		for n := 32; n < 38; n++ {
			in[n+6] = xLow[n+sbrHFAdj][k]
		}
	}
	for n := range psSlots {
		var t [8]complex128
		w := p.hybIn[0][n : n+13]
		for k := range 8 {
			var v complex128
			for j := range 13 {
				v += psH8[k][j] * w[12-j]
			}
			t[k] = v
		}
		sig[0][n], sig[1][n] = t[6], t[7]
		sig[2][n], sig[3][n] = t[0], t[1]
		sig[4][n], sig[5][n] = t[2]+t[5], t[3]+t[4]
		for qb, at := range [2]int{1, 2} {
			w := p.hybIn[at][n : n+13]
			var lo, hi complex128
			for j := range 13 {
				g := complex(psG2[j], 0) * w[12-j]
				lo += g
				if (j-6)&1 == 0 {
					hi += g
				} else {
					hi -= g
				}
			}
			if at == 1 { // (an odd QMF band's spectrum is mirrored)
				lo, hi = hi, lo
			}
			sig[6+2*qb][n], sig[7+2*qb][n] = lo, hi
		}
		for k := 3; k < 64; k++ {
			sig[k+7][n] = x[n][k]
		}
	}
	for k := range 3 {
		copy(p.hybIn[k][:6], p.hybIn[k][32:38])
	}

	// Transients: a band's decorrelated signal is turned down when its
	// power falls away fast from a peak.
	var gain [psParBands][psSlots]float64
	{
		var power [psParBands][psSlots]float64
		for k := range psBands {
			i := psKToI[k]
			for n, v := range sig[k] {
				power[i][n] += real(v)*real(v) + imag(v)*imag(v)
			}
		}
		for i := range psParBands {
			for n := range psSlots {
				pw := power[i][n]
				p.peak[i] = max(0.76592833836465*p.peak[i], pw)
				p.smooth[i] += 0.25 * (pw - p.smooth[i])
				p.peakDiff[i] += 0.25 * (p.peak[i] - pw - p.peakDiff[i])
				g := 1.0
				if d := 1.5 * p.peakDiff[i]; d > p.smooth[i] {
					g = p.smooth[i] / d
				}
				gain[i][n] = g
			}
		}
	}

	// Decorrelation: all-pass filters (with fractional delays) for the low
	// bands, plain delays above.
	a := [3]float64{0.65143905753106, 0.56471812200776, 0.48954165955695}
	for k := range psBands {
		d := &p.delay[k]
		copy(d[:14], d[psSlots:])
		copy(d[14:], sig[k][:])
		g := &gain[psKToI[k]]
		switch {
		case k < psAllpass:
			ap := &p.apDelay[k]
			for m := range 3 {
				copy(ap[m][:5], ap[m][psSlots:])
			}
			var ag [3]float64
			for m := range 3 {
				ag[m] = a[m] * psDecay[k]
			}
			for n := range psSlots {
				v := d[14+n-2] * psPhi[k]
				for m := range 3 {
					apd := v
					v = ap[m][n+2-m]*psQ[k][m] - complex(ag[m], 0)*v
					ap[m][n+5] = apd + complex(ag[m], 0)*v
				}
				dec[k][n] = v * complex(g[n], 0)
			}
		case k < psShort:
			for n := range psSlots {
				dec[k][n] = d[14+n-14] * complex(g[n], 0)
			}
		default:
			for n := range psSlots {
				dec[k][n] = d[14+n-1] * complex(g[n], 0)
			}
		}
	}

	// Mixing, each envelope's matrices interpolated from the one before.
	var outL, outR [psBands][psSlots]complex128
	if !p.ok {
		// (the frame's parameters are bad: the last envelope's again)
		p.numEnv, p.border[0], p.border[1] = 1, -1, psSlots-1
	}
	for e := range p.numEnv {
		var hNew [4][psParBands]float64
		if p.ok {
			iid := to20(p.iid[e][:], [3]int{10, 20, 34}[p.iidMode%3])
			icc := to20(p.icc[e][:], [3]int{10, 20, 34}[p.iccMode%3])
			if !p.enableIID {
				iid = [psParBands]int{}
			}
			if !p.enableICC {
				icc = [psParBands]int{}
			}
			for b := range psParBands {
				m := p.mixing(iid[b], icc[b])
				for j := range 4 {
					hNew[j][b] = m[j]
				}
			}
		} else {
			hNew = p.h
		}
		start, stop := p.border[e], p.border[e+1]
		width := 1 / float64(max(stop-start, 1))
		for k := range psBands {
			b := psKToI[k]
			var h, step [4]float64
			for j := range 4 {
				h[j] = p.h[j][b]
				step[j] = (hNew[j][b] - h[j]) * width
			}
			for n := start + 1; n <= stop; n++ {
				for j := range 4 {
					h[j] += step[j]
				}
				s, dd := sig[k][n], dec[k][n]
				outL[k][n] = complex(h[0], 0)*s + complex(h[2], 0)*dd
				outR[k][n] = complex(h[1], 0)*s + complex(h[3], 0)*dd
			}
		}
		p.h = hNew
	}

	// Hybrid synthesis.
	for n := range psSlots {
		for c, out := range [2]*[psBands][psSlots]complex128{&outL, &outR} {
			dst := xl
			if c == 1 {
				dst = xr
			}
			dst[n][0] = out[0][n] + out[1][n] + out[2][n] + out[3][n] + out[4][n] + out[5][n]
			dst[n][1] = out[6][n] + out[7][n]
			dst[n][2] = out[8][n] + out[9][n]
			for k := 3; k < 64; k++ {
				dst[n][k] = out[k+7][n]
			}
		}
	}
}
