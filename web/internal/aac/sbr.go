package aac

// SBR, spectral band replication (HE-AAC): ISO/IEC 14496-3 4.6.18, its
// syntax 4.4.2.8. The core AAC decodes the low band at half the output
// rate; SBR rebuilds the high band from it, in a 64-band QMF domain, as
// envelopes of energy, noise and sinusoids the bitstream says.

import (
	"errors"
	"math"
	"slices"

	"github.com/undefinedopcode/zeropoint/web/internal/aac/internal/bits"
)

var errSBR = errors.New("aac: bad SBR data")

const (
	sbrSlots = 16 // numTimeSlots, of RATE (2) QMF slots each
	sbrHFAdj = 2  // t_HFAdj
	sbrHFGen = 8  // t_HFGen
)

// Frame classes.
const (
	fixfix = iota
	fixvar
	varfix
	varvar
)

type sbrHeader struct {
	ampRes, startFreq, stopFreq, xover int
	freqScale, alterScale, noiseBands  int
	limiterBands, limiterGains         int
	interpolFreq, smoothingMode        int
}

// sbrState is a channel element's SBR: its header's frequency tables,
// and each channel's.
type sbrState struct {
	rate     int // the output's (twice the core's)
	cpe      bool
	hdr      sbrHeader
	have     bool // a good header's come
	reset    bool // the tables changed (this frame)
	data     bool // this frame's sbr_data was read
	coupling bool

	k0, k2, kx, m int
	master        []int
	high, low     []int // the high and low resolution bands' borders (subbands)
	noise         []int
	lim           []int
	patchSize     []int
	patchStart    []int

	ch [2]*sbrChannel
	ps *psState // (Parametric Stereo: a mono element's, once it's seen)
}

// sbrChannel is a channel's SBR: this frame's data, what's carried from
// the frame before, and its QMF banks.
type sbrChannel struct {
	class, numEnv, numNoise, pointer, lA int
	ampRes                               int
	freqRes                              [6]int
	tE                                   [6]int
	tQ                                   [3]int
	dfEnv                                [5]bool
	dfNoise                              [2]bool
	invf                                 [5]int
	env                                  [5][64]int
	noiseQ                               [2][5]int
	harmonic                             bool
	addHarmonic                          [64]bool

	eOrig [5][64]float64 // dequantized, by envelope and band
	qOrig [2][5]float64  // by noise envelope and noise band

	// Carried from the frame before.
	envLast    [64]int
	resLast    int
	noiseLast  [5]int
	invfPrev   [5]int
	bwPrev     [5]float64
	lAWasLast  bool // its transient was at its end (l_A == L_E)
	tELast     int  // its t_E(L_E)
	sIndexLast [64]bool
	kxPrev     int
	mPrev      int
	gHist      [4][64]float64
	qHist      [4][64]float64
	histOK     bool
	indexNoise int
	indexSine  int

	qmf sbrQMF
}

func newSBR(coreRate int, cpe bool) *sbrState {
	s := &sbrState{rate: 2 * coreRate, cpe: cpe}
	for i := range s.ch {
		s.ch[i] = &sbrChannel{tELast: sbrSlots}
	}
	return s
}

// sbrReader reads bits, keeping the first error.
type sbrReader struct {
	r   *bits.BitReader
	err error
}

func (b *sbrReader) u(n int) int {
	if b.err != nil || n == 0 {
		return 0
	}
	v, err := b.r.ReadBits(n)
	if err != nil {
		b.err = err
	}
	return int(v)
}

func (b *sbrReader) flag() bool { return b.u(1) == 1 }

// huff reads a codeword of a codebook: its delta.
func (b *sbrReader) huff(book int) int {
	t := sbrBooks[book]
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

// parse reads sbr_extension_data(): its header (if it has one) and data.
func (s *sbrState) parse(r *bits.BitReader, crc bool) error {
	b := &sbrReader{r: r}
	s.data = false
	if crc {
		b.u(10)
	}
	if b.flag() {
		h := sbrHeader{ampRes: b.u(1), startFreq: b.u(4), stopFreq: b.u(4), xover: b.u(3)}
		b.u(2)
		extra1, extra2 := b.flag(), b.flag()
		h.freqScale, h.alterScale, h.noiseBands = 2, 1, 2
		if extra1 {
			h.freqScale, h.alterScale, h.noiseBands = b.u(2), b.u(1), b.u(2)
		}
		h.limiterBands, h.limiterGains, h.interpolFreq, h.smoothingMode = 2, 2, 1, 1
		if extra2 {
			h.limiterBands, h.limiterGains, h.interpolFreq, h.smoothingMode = b.u(2), b.u(2), b.u(1), b.u(1)
		}
		if b.err != nil {
			return b.err
		}
		old := s.hdr
		s.hdr = h
		if !s.have || old.startFreq != h.startFreq || old.stopFreq != h.stopFreq || old.xover != h.xover ||
			old.freqScale != h.freqScale || old.alterScale != h.alterScale || old.noiseBands != h.noiseBands {
			s.reset = true
			s.have = s.tables() == nil
		} else if old.limiterBands != h.limiterBands {
			s.limiter()
		}
	}
	if !s.have {
		return nil
	}
	if s.cpe {
		s.channelPair(b)
	} else {
		s.single(b)
	}
	if b.err != nil {
		return b.err
	}
	s.dequant()
	s.data = true
	return nil
}

func (s *sbrState) single(b *sbrReader) {
	c := s.ch[0]
	if b.flag() {
		b.u(4)
	}
	s.coupling = false
	if !s.grid(b, c) {
		return
	}
	s.dtdf(b, c)
	s.invf(b, c)
	s.envelope(b, c, false)
	s.noiseFloor(b, c, false)
	s.sinusoids(b, c)
	s.extended(b)
}

func (s *sbrState) channelPair(b *sbrReader) {
	c0, c1 := s.ch[0], s.ch[1]
	if b.flag() {
		b.u(8)
	}
	s.coupling = b.flag()
	if s.coupling {
		if !s.grid(b, c0) {
			return
		}
		c1.copyGrid(c0)
		s.dtdf(b, c0)
		s.dtdf(b, c1)
		s.invf(b, c0)
		c1.invf = c0.invf
		s.envelope(b, c0, false)
		s.noiseFloor(b, c0, false)
		s.envelope(b, c1, true)
		s.noiseFloor(b, c1, true)
	} else {
		if !s.grid(b, c0) || !s.grid(b, c1) {
			return
		}
		s.dtdf(b, c0)
		s.dtdf(b, c1)
		s.invf(b, c0)
		s.invf(b, c1)
		s.envelope(b, c0, false)
		s.envelope(b, c1, false)
		s.noiseFloor(b, c0, false)
		s.noiseFloor(b, c1, false)
	}
	s.sinusoids(b, c0)
	s.sinusoids(b, c1)
	s.extended(b)
}

func (c *sbrChannel) copyGrid(o *sbrChannel) {
	c.class, c.numEnv, c.numNoise, c.pointer, c.lA, c.ampRes = o.class, o.numEnv, o.numNoise, o.pointer, o.lA, o.ampRes
	c.freqRes, c.tE, c.tQ = o.freqRes, o.tE, o.tQ
}

// grid reads sbr_grid(): the frame's envelopes' and noise floors' times.
func (s *sbrState) grid(b *sbrReader, c *sbrChannel) bool {
	c.class = b.u(2)
	c.ampRes = s.hdr.ampRes
	var lead, trail []int
	absLead, absTrail := 0, sbrSlots
	ptrBits := func(n int) int { return bitsFor(n + 1) }
	switch c.class {
	case fixfix:
		c.numEnv = 1 << b.u(2)
		if c.numEnv > 4 {
			b.err = errSBR
			return false
		}
		if c.numEnv == 1 {
			c.ampRes = 0
		}
		r := b.u(1)
		for e := range c.numEnv {
			c.freqRes[e] = r
		}
		for range c.numEnv - 1 {
			lead = append(lead, sbrSlots/c.numEnv)
		}
		c.pointer = 0
	case fixvar:
		absTrail = b.u(2) + sbrSlots
		n := b.u(2)
		c.numEnv = n + 1
		for range n {
			trail = append(trail, 2*b.u(2)+2)
		}
		c.pointer = b.u(ptrBits(c.numEnv))
		for e := range c.numEnv {
			c.freqRes[c.numEnv-1-e] = b.u(1)
		}
	case varfix:
		absLead = b.u(2)
		n := b.u(2)
		c.numEnv = n + 1
		for range n {
			lead = append(lead, 2*b.u(2)+2)
		}
		c.pointer = b.u(ptrBits(c.numEnv))
		for e := range c.numEnv {
			c.freqRes[e] = b.u(1)
		}
	case varvar:
		absLead = b.u(2)
		absTrail = b.u(2) + sbrSlots
		n0, n1 := b.u(2), b.u(2)
		c.numEnv = n0 + n1 + 1
		if c.numEnv > 5 {
			b.err = errSBR
			return false
		}
		for range n0 {
			lead = append(lead, 2*b.u(2)+2)
		}
		for range n1 {
			trail = append(trail, 2*b.u(2)+2)
		}
		c.pointer = b.u(ptrBits(c.numEnv))
		for e := range c.numEnv {
			c.freqRes[e] = b.u(1)
		}
	}
	if b.err != nil || c.pointer > c.numEnv+1 {
		b.err = errSBR
		return false
	}
	// The envelopes' borders: from the start, then from the end.
	c.tE[0], c.tE[c.numEnv] = absLead, absTrail
	for l := 1; l <= len(lead); l++ {
		c.tE[l] = c.tE[l-1] + lead[l-1]
	}
	for j, d := range trail {
		c.tE[c.numEnv-1-j] = c.tE[c.numEnv-j] - d
	}
	for l := range c.numEnv {
		if c.tE[l] >= c.tE[l+1] {
			b.err = errSBR
			return false
		}
	}
	// The transient's envelope.
	c.lA = -1
	switch c.class {
	case fixvar, varvar:
		if c.pointer > 0 {
			c.lA = c.numEnv + 1 - c.pointer
		}
	case varfix:
		if c.pointer > 1 {
			c.lA = c.pointer - 1
		}
	}
	// The noise floors'.
	c.numNoise = 1
	c.tQ[0], c.tQ[1] = c.tE[0], c.tE[c.numEnv]
	if c.numEnv > 1 {
		c.numNoise = 2
		mid := 0
		switch c.class {
		case fixfix:
			mid = c.numEnv / 2
		case varfix:
			switch c.pointer {
			case 0:
				mid = 1
			case 1:
				mid = c.numEnv - 1
			default:
				mid = c.pointer - 1
			}
		default:
			if c.pointer > 1 {
				mid = c.numEnv + 1 - c.pointer
			} else {
				mid = c.numEnv - 1
			}
		}
		c.tQ[1], c.tQ[2] = c.tE[mid], c.tE[c.numEnv]
	}
	return true
}

// bitsFor is ceil(log2(n)).
func bitsFor(n int) int {
	b := 0
	for 1<<b < n {
		b++
	}
	return b
}

func (s *sbrState) dtdf(b *sbrReader, c *sbrChannel) {
	for e := range c.numEnv {
		c.dfEnv[e] = b.flag()
	}
	for n := range c.numNoise {
		c.dfNoise[n] = b.flag()
	}
}

func (s *sbrState) invf(b *sbrReader, c *sbrChannel) {
	for n := range len(s.noise) - 1 {
		c.invf[n] = b.u(2)
	}
}

// bands are the number of bands at a resolution.
func (s *sbrState) bands(res int) int {
	if res == 1 {
		return len(s.high) - 1
	}
	return len(s.low) - 1
}

// envelope reads sbr_envelope(): the envelopes' scalefactors, as deltas
// in frequency or from the envelope before. (balance: the second
// channel's of a coupled pair, as balance.)
func (s *sbrState) envelope(b *sbrReader, c *sbrChannel, balance bool) {
	bitsN, tBook, fBook := 7, 0, 1
	if balance {
		bitsN, tBook, fBook = 6, 2, 3
	}
	if c.ampRes == 1 {
		bitsN--
		tBook += 4
		fBook += 4
	}
	delta := 1
	if balance {
		delta = 2
	}
	prev, prevRes := &c.envLast, c.resLast
	for e := range c.numEnv {
		res := c.freqRes[e]
		n := s.bands(res)
		cur := &c.env[e]
		if !c.dfEnv[e] {
			cur[0] = delta * b.u(bitsN)
			for k := 1; k < n; k++ {
				cur[k] = cur[k-1] + delta*b.huff(fBook)
			}
		} else {
			for k := range n {
				var p int
				switch {
				case res == prevRes:
					p = prev[k]
				case res == 1: // (from the low resolution band that holds it)
					i := 0
					for i+1 < len(s.low)-1 && s.low[i+1] <= s.high[k] {
						i++
					}
					p = prev[i]
				default: // (from the high resolution band that starts it)
					i := 0
					for i < len(s.high)-1 && s.high[i] != s.low[k] {
						i++
					}
					p = prev[min(i, 63)]
				}
				cur[k] = p + delta*b.huff(tBook)
			}
		}
		prev, prevRes = cur, res
	}
	c.envLast, c.resLast = *prev, prevRes
}

// noiseFloor reads sbr_noise().
func (s *sbrState) noiseFloor(b *sbrReader, c *sbrChannel, balance bool) {
	tBook, fBook, delta := 8, 5, 1
	if balance {
		tBook, fBook, delta = 9, 7, 2
	}
	nq := len(s.noise) - 1
	prev := c.noiseLast
	for n := range c.numNoise {
		cur := &c.noiseQ[n]
		if !c.dfNoise[n] {
			cur[0] = delta * b.u(5)
			for k := 1; k < nq; k++ {
				cur[k] = cur[k-1] + delta*b.huff(fBook)
			}
		} else {
			for k := range nq {
				cur[k] = prev[k] + delta*b.huff(tBook)
			}
		}
		prev = *cur
	}
	c.noiseLast = prev
}

func (s *sbrState) sinusoids(b *sbrReader, c *sbrChannel) {
	c.harmonic = b.flag()
	c.addHarmonic = [64]bool{}
	if c.harmonic {
		for i := range len(s.high) - 1 {
			c.addHarmonic[i] = b.flag()
		}
	}
}

// extended reads the extended data: Parametric Stereo's, in a mono
// element's.
func (s *sbrState) extended(b *sbrReader) {
	if !b.flag() {
		return
	}
	n := b.u(4)
	if n == 15 {
		n += b.u(8)
	}
	left := 8 * n
	for left > 7 && b.err == nil {
		id := b.u(2)
		left -= 2
		if id == 2 && !s.cpe { // EXTENSION_ID_PS
			if s.ps == nil {
				s.ps = newPS()
			}
			used := s.ps.parse(b, left)
			left -= used
			if left < 0 {
				b.err = errSBR
				return
			}
		}
		// (what's not read is skipped)
		for left > 0 && b.err == nil {
			k := min(left, 32)
			b.u(k)
			left -= k
		}
	}
	b.u(left)
}

// dequant works out the envelopes' energies and the noise floors' levels.
func (s *sbrState) dequant() {
	if s.cpe && s.coupling {
		c0, c1 := s.ch[0], s.ch[1]
		a, pan := 2.0, 24.0
		if c0.ampRes == 1 {
			a, pan = 1, 12
		}
		for e := range c0.numEnv {
			for k := range s.bands(c0.freqRes[e]) {
				base := 64 * math.Exp2(float64(c0.env[e][k])/a+1)
				r := float64(c1.env[e][k])
				c0.eOrig[e][k] = base / (1 + math.Exp2((pan-r)/a))
				c1.eOrig[e][k] = base / (1 + math.Exp2((r-pan)/a))
			}
		}
		for n := range c0.numNoise {
			for k := range len(s.noise) - 1 {
				base := math.Exp2(6 - float64(c0.noiseQ[n][k]) + 1)
				r := float64(c1.noiseQ[n][k])
				c0.qOrig[n][k] = base / (1 + math.Exp2(12-r))
				c1.qOrig[n][k] = base / (1 + math.Exp2(r-12))
			}
		}
		return
	}
	chans := 1
	if s.cpe {
		chans = 2
	}
	for _, c := range s.ch[:chans] {
		a := 2.0
		if c.ampRes == 1 {
			a = 1
		}
		for e := range c.numEnv {
			for k := range s.bands(c.freqRes[e]) {
				c.eOrig[e][k] = 64 * math.Exp2(float64(c.env[e][k])/a)
			}
		}
		for n := range c.numNoise {
			for k := range len(s.noise) - 1 {
				c.qOrig[n][k] = math.Exp2(6 - float64(c.noiseQ[n][k]))
			}
		}
	}
}

// tables works out the frequency band tables, the patches and the
// limiter's bands (4.6.18.3.2, 4.6.18.6.3).
func (s *sbrState) tables() error {
	h, fs := s.hdr, s.rate
	// k0: the start.
	startMin := 5000
	switch {
	case fs < 32000:
		startMin = 3000
	case fs < 64000:
		startMin = 4000
	}
	row := 0
	switch {
	case fs == 16000:
		row = 0
	case fs == 22050:
		row = 1
	case fs == 24000:
		row = 2
	case fs == 32000:
		row = 3
	case fs >= 44100 && fs <= 64000:
		row = 4
	case fs > 64000:
		row = 5
	}
	s.k0 = int(math.Round(float64(startMin)*128/float64(fs))) + sbrStartOffset[row][h.startFreq]
	// k2: the stop.
	switch h.stopFreq {
	case 14:
		s.k2 = 2 * s.k0
	case 15:
		s.k2 = 3 * s.k0
	default:
		s.k2 = sbrStop(fs, h.stopFreq)
	}
	s.k2 = min(s.k2, 64)
	maxBands := 48
	switch {
	case fs == 44100:
		maxBands = 35
	case fs >= 48000:
		maxBands = 32
	}
	if s.k0 <= 0 || s.k2 <= s.k0 || s.k2-s.k0 > maxBands {
		return errSBR
	}
	// The master table.
	k0, k2 := s.k0, s.k2
	var master []int
	if h.freqScale == 0 {
		dk, n := 1, 0
		if h.alterScale == 0 {
			n = 2 * ((k2 - k0) / 2)
		} else {
			dk = 2
			n = 2 * int(math.Round(float64(k2-k0)/4))
		}
		if n <= 0 {
			return errSBR
		}
		d := make([]int, n)
		for i := range d {
			d[i] = dk
		}
		diff := k2 - (k0 + n*dk)
		// (spread k2's difference over the bands, from the end if
		// there's more, from the start if less)
		if diff < 0 {
			for k := 0; diff != 0 && k < n; k++ {
				d[k]--
				diff++
			}
		} else {
			for k := n - 1; diff != 0 && k >= 0; k-- {
				d[k]++
				diff--
			}
		}
		master = append(master, k0)
		for _, x := range d {
			master = append(master, master[len(master)-1]+x)
		}
	} else {
		bands := []float64{12, 10, 8}[h.freqScale-1]
		warp := 1.0
		if h.alterScale == 1 {
			warp = 1.3
		}
		two := float64(k2)/float64(k0) > 2.2449
		k1 := k2
		if two {
			k1 = 2 * k0
		}
		n0 := 2 * int(math.Round(bands*math.Log(float64(k1)/float64(k0))/(2*math.Ln2)))
		if n0 <= 0 {
			return errSBR
		}
		d0 := geoSteps(k0, k1, n0)
		master = append(master, k0)
		for _, x := range d0 {
			master = append(master, master[len(master)-1]+x)
		}
		if two {
			n1 := 2 * int(math.Round(bands*math.Log(float64(k2)/float64(k1))/(2*math.Ln2*warp)))
			if n1 <= 0 {
				return errSBR
			}
			d1 := geoSteps(k1, k2, n1)
			if d1[0] < d0[len(d0)-1] {
				change := d0[len(d0)-1] - d1[0]
				d1[0] += change
				d1[len(d1)-1] -= change
				slices.Sort(d1)
			}
			for _, x := range d1 {
				master = append(master, master[len(master)-1]+x)
			}
		}
	}
	for i := 1; i < len(master); i++ {
		if master[i] <= master[i-1] {
			return errSBR
		}
	}
	nMaster := len(master) - 1
	if h.xover >= nMaster {
		return errSBR
	}
	s.master = master
	s.high = master[h.xover:]
	nHigh := len(s.high) - 1
	nLow := nHigh/2 + nHigh%2
	s.low = make([]int, nLow+1)
	s.low[0] = s.high[0]
	for k := 1; k <= nLow; k++ {
		if nHigh%2 == 0 {
			s.low[k] = s.high[2*k]
		} else {
			s.low[k] = s.high[2*k-1]
		}
	}
	s.kx = s.high[0]
	s.m = s.high[nHigh] - s.kx
	if s.kx > 32 || s.kx+s.m > 64 || s.m <= 0 {
		return errSBR
	}
	nq := max(1, int(math.Round(float64(h.noiseBands)*math.Log2(float64(k2)/float64(s.kx)))))
	if nq > 5 {
		return errSBR
	}
	s.noise = make([]int, nq+1)
	s.noise[0] = s.low[0]
	for k, i := 1, 0; k <= nq; k++ {
		i += (nLow - i) / (nq + 1 - k)
		s.noise[k] = s.low[i]
	}
	if err := s.patches(); err != nil {
		return err
	}
	s.limiter()
	return nil
}

// sbrStop is k2 for a bs_stop_freq below 14.
func sbrStop(fs, stopFreq int) int {
	stopMin := 10000
	switch {
	case fs < 32000:
		stopMin = 6000
	case fs < 64000:
		stopMin = 8000
	}
	sm := int(math.Round(float64(stopMin) * 128 / float64(fs)))
	d := make([]int, 13)
	at := func(p int) int {
		return int(math.Round(float64(sm) * math.Pow(64/float64(sm), float64(p)/13)))
	}
	for p := range d {
		d[p] = at(p+1) - at(p)
	}
	slices.Sort(d)
	k2 := sm
	for p := range min(stopFreq, 13) {
		k2 += d[p]
	}
	return k2
}

// geoSteps are n steps from a to b growing geometrically, smallest first.
func geoSteps(a, b, n int) []int {
	d := make([]int, n)
	at := func(k int) int {
		return int(math.Round(float64(a) * math.Pow(float64(b)/float64(a), float64(k)/float64(n))))
	}
	for k := range d {
		d[k] = at(k+1) - at(k)
	}
	slices.Sort(d)
	return d
}

// patches works out where the high band's copied from (4.6.18.6.3).
func (s *sbrState) patches() error {
	s.patchSize, s.patchStart = s.patchSize[:0], s.patchStart[:0]
	goal := int(math.Round(2.048e6 / float64(s.rate)))
	master, k0, kx, m := s.master, s.k0, s.kx, s.m
	nMaster := len(master) - 1
	msb, usb := k0, kx
	k := nMaster
	if goal < kx+m {
		k = 0
		for k < nMaster && master[k] < goal {
			k++
		}
	}
	for {
		j := k + 1
		sb, odd := 0, 0
		for {
			j--
			if j < 0 {
				return errSBR
			}
			sb = master[j]
			odd = (sb - 2 + k0) % 2
			if sb <= k0-1+msb-odd {
				break
			}
		}
		size := max(sb-usb, 0)
		start := k0 - odd - size
		if size > 0 {
			if start < 0 || len(s.patchSize) >= 5 {
				return errSBR
			}
			s.patchSize = append(s.patchSize, size)
			s.patchStart = append(s.patchStart, start)
			usb, msb = sb, sb
		} else {
			msb = kx
		}
		if master[k]-sb < 3 {
			k = nMaster
		}
		if sb == kx+m {
			break
		}
	}
	if n := len(s.patchSize); n > 1 && s.patchSize[n-1] < 3 {
		s.patchSize, s.patchStart = s.patchSize[:n-1], s.patchStart[:n-1]
	}
	if len(s.patchSize) == 0 {
		return errSBR
	}
	return nil
}

// limiter works out the limiter's bands (4.6.18.3.2.3).
func (s *sbrState) limiter() {
	if s.hdr.limiterBands == 0 {
		s.lim = append(s.lim[:0], s.low...)
		return
	}
	per := []float64{1.2, 2, 3}[s.hdr.limiterBands-1]
	borders := []int{s.kx}
	for _, n := range s.patchSize {
		borders = append(borders, borders[len(borders)-1]+n)
	}
	lim := append([]int(nil), s.low...)
	lim = append(lim, borders[1:len(borders)-1]...)
	slices.Sort(lim)
	isBorder := func(v int) bool { return slices.Contains(borders, v) }
	for k := 1; k < len(lim); {
		oct := math.Log2(float64(lim[k]) / float64(lim[k-1]))
		if oct*per >= 0.49 {
			k++
			continue
		}
		switch {
		case lim[k] == lim[k-1] || !isBorder(lim[k]):
			lim = slices.Delete(lim, k, k+1)
		case !isBorder(lim[k-1]):
			lim = slices.Delete(lim, k-1, k)
		default:
			k++
		}
	}
	s.lim = lim
}
