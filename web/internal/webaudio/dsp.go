package webaudio

import (
	"math"
	"math/cmplx"
)

// fft transforms x in place (its length a power of two; inverse: the
// inverse transform, unscaled).
func fft(x []complex128, inverse bool) {
	n := len(x)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			x[i], x[j] = x[j], x[i]
		}
	}
	sign := -1.0
	if inverse {
		sign = 1
	}
	for size := 2; size <= n; size <<= 1 {
		w := cmplx.Exp(complex(0, sign*2*math.Pi/float64(size)))
		for start := 0; start < n; start += size {
			wk := complex(1, 0)
			for k := 0; k < size/2; k++ {
				a, b := x[start+k], x[start+k+size/2]*wk
				x[start+k], x[start+k+size/2] = a+b, a-b
				wk *= w
			}
		}
	}
}

// ---------------------------------------------------------- analyser --

// NewAnalyser makes an AnalyserNode.
func (g *Graph) NewAnalyser() *Node {
	a := &Analyser{FFTSize: 2048, MinDB: -100, MaxDB: -30, Smoothing: 0.8, ring: make([]float32, 32768)}
	return g.newNode(1, 1, a, 2, ModeMax, Speakers)
}

// Analyser is an AnalyserNode's state: its settings, the time domain's
// last samples, and its smoothed spectrum.
type Analyser struct {
	FFTSize      int
	MinDB, MaxDB float64
	Smoothing    float64
	ring         []float32
	w            int
	smoothed     []float64
	computedAt   int64 // (the frame its spectrum's of, +1)
}

// AnalyserOf is n's analyser state.
func AnalyserOf(n *Node) *Analyser { return n.Proc.(*Analyser) }

func (a *Analyser) Process(n *Node, in, out []Bus, t int64) {
	x := in[0]
	mono := newBus(1)
	MixInto(mono, x, Speakers)
	for _, v := range mono[0] {
		a.ring[a.w] = v
		a.w = (a.w + 1) % len(a.ring)
	}
	out[0] = x
}

// TimeDomain is the last n samples (n ≤ the FFT size).
func (a *Analyser) TimeDomain(n int) []float32 {
	n = min(n, a.FFTSize)
	out := make([]float32, n)
	start := a.w - a.FFTSize
	for i := range n {
		out[i] = a.ring[((start+i)%len(a.ring)+len(a.ring))%len(a.ring)]
	}
	return out
}

// Spectrum is the smoothed spectrum in dB (FFTSize/2 bins), computed
// once for the frame now.
func (a *Analyser) Spectrum(now int64) []float64 {
	n := a.FFTSize
	if len(a.smoothed) != n/2 {
		a.smoothed = make([]float64, n/2)
		a.computedAt = 0
	}
	if a.computedAt != now+1 {
		a.computedAt = now + 1
		td := a.TimeDomain(n)
		x := make([]complex128, n)
		const alpha = 0.16
		a0, a1, a2 := (1-alpha)/2, 0.5, alpha/2
		for i, v := range td {
			f := float64(i) / float64(n)
			w := a0 - a1*math.Cos(2*math.Pi*f) + a2*math.Cos(4*math.Pi*f)
			x[i] = complex(float64(v)*w, 0)
		}
		fft(x, false)
		tau := a.Smoothing
		for k := range a.smoothed {
			m := cmplx.Abs(x[k]) / float64(n)
			v := tau*a.smoothed[k] + (1-tau)*m
			if math.IsNaN(v) || math.IsInf(v, 0) {
				v = 0
			}
			a.smoothed[k] = v
		}
	}
	db := make([]float64, n/2)
	for k, v := range a.smoothed {
		db[k] = 20 * math.Log10(v)
	}
	return db
}

// ---------------------------------------------------------- convolver --

// NewConvolver makes a ConvolverNode.
func (g *Graph) NewConvolver() *Node {
	return g.newNode(1, 1, &convolver{}, 2, ModeClampedMax, Speakers)
}

type convolver struct {
	ir    [][][]complex128 // per response channel: its partitions' spectra
	chans int
	parts int
	fdl   [][][]complex128 // per input channel: past blocks' spectra (newest first)
	last  [][]float64      // per input channel: the previous block
	quiet int
	wide  int // (frames more its channels stay as many as they've been)
}

// SetResponse sets a convolver's impulse response (nil: none), scaled by
// scale.
func SetResponse(n *Node, b *Buffer, normalize bool) {
	c := n.Proc.(*convolver)
	c.ir, c.fdl, c.last, c.chans, c.parts = nil, nil, nil, 0, 0
	if b == nil || b.frames() == 0 {
		return
	}
	scale := 1.0
	if normalize {
		scale = normalization(b)
	}
	frames := b.frames()
	c.chans = len(b.Chans)
	c.parts = (frames + Quantum - 1) / Quantum
	for _, ch := range b.Chans {
		var parts [][]complex128
		for p := range c.parts {
			x := make([]complex128, 2*Quantum)
			for i := 0; i < Quantum && p*Quantum+i < frames; i++ {
				x[i] = complex(float64(ch[p*Quantum+i])*scale, 0)
			}
			fft(x, false)
			parts = append(parts, x)
		}
		c.ir = append(c.ir, parts)
	}
}

func normalization(b *Buffer) float64 {
	const gainCal, calRate, minPower = 0.00125, 44100.0, 0.000125
	power := 0.0
	for _, ch := range b.Chans {
		for _, v := range ch {
			power += float64(v) * float64(v)
		}
	}
	power = math.Sqrt(power / float64(len(b.Chans)*b.frames()))
	if math.IsNaN(power) || math.IsInf(power, 0) || power < minPower {
		power = minPower
	}
	scale := 1 / power * gainCal
	if b.Rate > 0 {
		scale *= calRate / b.Rate
	}
	if len(b.Chans) == 4 {
		scale *= 0.5
	}
	return scale
}

// convolve gives input channel ch's block x convolved with response
// channel r.
func (c *convolver) convolve(ch int, spec []complex128, r int) []float32 {
	_ = ch
	y := make([]complex128, 2*Quantum)
	for p := 0; p < c.parts && p < len(c.fdl[ch]); p++ {
		h, x := c.ir[r][p], c.fdl[ch][p]
		for k := range y {
			y[k] += x[k] * h[k]
		}
	}
	_ = spec
	fft(y, true)
	out := make([]float32, Quantum)
	for i := range out {
		out[i] = float32(real(y[Quantum+i]) / (2 * Quantum))
	}
	return out
}

func (c *convolver) Process(n *Node, in, out []Bus, t int64) {
	x := in[0]
	if c.chans == 0 {
		out[0] = newBus(1)
		return
	}
	// The input's channels, as many as there are to convolve: true stereo
	// (a four-channel response) and a stereo response take two.
	nin := len(x)
	if c.chans >= 2 && nin == 1 {
		x = Bus{x[0], x[0]}
		nin = 2
	}
	// Fewer channels than it's had: up-mixed to them while what they had
	// still rings.
	switch {
	case nin >= len(c.fdl):
		c.wide = (c.parts + 1) * Quantum
	case c.wide > 0:
		u := newBus(len(c.fdl))
		MixInto(u, x, n.Interp)
		x, nin = u, len(u)
		c.wide -= Quantum
	default:
		c.fdl, c.last = c.fdl[:nin], c.last[:nin]
	}
	for len(c.fdl) < nin {
		c.fdl = append(c.fdl, nil)
		c.last = append(c.last, make([]float64, Quantum))
	}
	for ch := 0; ch < nin; ch++ {
		blk := make([]complex128, 2*Quantum)
		for i := range Quantum {
			blk[i] = complex(c.last[ch][i], 0)
			blk[Quantum+i] = complex(float64(x[ch][i]), 0)
			c.last[ch][i] = float64(x[ch][i])
		}
		fft(blk, false)
		c.fdl[ch] = append([][]complex128{blk}, c.fdl[ch]...)
		if len(c.fdl[ch]) > c.parts {
			c.fdl[ch] = c.fdl[ch][:c.parts]
		}
	}
	var o Bus
	switch {
	case c.chans == 1:
		o = make(Bus, nin)
		for ch := range nin {
			o[ch] = c.convolve(ch, nil, 0)
		}
	case c.chans == 2 || c.chans == 3:
		o = Bus{c.convolve(0, nil, 0), c.convolve(1, nil, 1)}
	default:
		l := c.convolve(0, nil, 0)
		r := c.convolve(0, nil, 1)
		l2 := c.convolve(1, nil, 2)
		r2 := c.convolve(1, nil, 3)
		for i := range l {
			l[i] += l2[i]
			r[i] += r2[i]
		}
		o = Bus{l, r}
	}
	out[0] = o
	if silent(in[0]) {
		c.quiet += Quantum
	} else {
		c.quiet = 0
	}
}

func (c *convolver) Done() bool { return c.quiet > (c.parts+1)*Quantum }

// --------------------------------------------------------- compressor --

// NewCompressor makes a DynamicsCompressorNode.
func (g *Graph) NewCompressor() *Node {
	n := g.newNode(1, 1, &compressor{}, 2, ModeClampedMax, Speakers)
	n.NewParam("threshold", -24, -100, 0, false)
	n.NewParam("knee", 30, 0, 40, false)
	n.NewParam("ratio", 12, 1, 20, false)
	n.NewParam("attack", 0.003, 0, 1, false)
	n.NewParam("release", 0.25, 0, 1, false)
	for _, p := range n.Params {
		p.FixedRate = true
	}
	return n
}

type compressor struct {
	gainDB    float64 // the gain applied now (dB, ≤ 0)
	Reduction float32
	quiet     int
	// delay holds each channel's last compPreDelay of input: the gain
	// is the input's now, applied to it that much later (it looks ahead,
	// as Blink's and Gecko's do, so their output starts that late too).
	delay [][]float32
	at    int
}

// compPreDelay is how far a compressor looks ahead (s).
const compPreDelay = 0.006

// Reduction is a compressor's gain reduction now (dB).
func Reduction(n *Node) float32 { return n.Proc.(*compressor).Reduction }

func curveDB(x, th, knee, ratio float64) float64 {
	switch {
	case x < th-knee/2:
		return x
	case knee > 0 && x <= th+knee/2:
		d := x - th + knee/2
		return x + (1/ratio-1)*d*d/(2*knee)
	}
	return th + (x-th)/ratio
}

func (c *compressor) Process(n *Node, in, out []Bus, t int64) {
	x := in[0]
	p := func(k string) float64 { return float64(n.Params[k].Vals[0]) }
	th, knee, ratio, att, rel := p("threshold"), p("knee"), p("ratio"), p("attack"), p("release")
	rate := n.g.Rate
	ca := math.Exp(-1 / math.Max(att*rate, 1))
	cr := math.Exp(-1 / math.Max(rel*rate, 1))
	makeup := math.Pow(math.Pow(10, -curveDB(0, th, knee, ratio)/20), 0.6)
	o := newBus(len(x))
	if len(x) == 0 {
		out[0] = o
		return
	}
	if d := max(int(math.Round(compPreDelay*rate)), 1); len(c.delay) != len(x) || len(c.delay[0]) != d {
		// (a new channel count: a new line, silent)
		c.delay, c.at = make([][]float32, len(x)), 0
		for ch := range c.delay {
			c.delay[ch] = make([]float32, d)
		}
	}
	for i := range Quantum {
		peak := 0.0
		for ch := range x {
			peak = math.Max(peak, math.Abs(float64(x[ch][i])))
		}
		want := 0.0
		if peak > 0 {
			db := 20 * math.Log10(peak)
			want = curveDB(db, th, knee, ratio) - db
		}
		if want < c.gainDB {
			c.gainDB = want + (c.gainDB-want)*ca
		} else {
			c.gainDB = want + (c.gainDB-want)*cr
		}
		g := float32(math.Pow(10, c.gainDB/20) * makeup)
		for ch := range x {
			line := c.delay[ch]
			o[ch][i], line[c.at] = line[c.at]*g, x[ch][i]
		}
		if c.at++; c.at == len(c.delay[0]) {
			c.at = 0
		}
	}
	c.Reduction = float32(c.gainDB)
	out[0] = o
	if silent(x) {
		c.quiet += Quantum
	} else {
		c.quiet = 0
	}
}

func (c *compressor) Done() bool { return c.quiet > 1<<16 && c.gainDB > -0.01 }

// ------------------------------------------------------------- panner --

// Listener is an AudioListener: its params, on a node of their own (they
// render with the graph).
type Listener struct{ Node *Node }

func newListener(g *Graph) *Listener {
	n := g.newNode(0, 0, listenerProc{}, 1, ModeMax, Speakers)
	for _, k := range []string{"positionX", "positionY", "positionZ", "forwardX", "forwardY", "upX", "upZ"} {
		n.NewParam(k, 0, -math.MaxFloat32, math.MaxFloat32, true)
	}
	n.NewParam("forwardZ", -1, -math.MaxFloat32, math.MaxFloat32, true)
	n.NewParam("upY", 1, -math.MaxFloat32, math.MaxFloat32, true)
	return &Listener{Node: n}
}

type listenerProc struct{}

func (listenerProc) Process(n *Node, in, out []Bus, t int64) {}

// NewPanner makes a PannerNode.
func (g *Graph) NewPanner() *Node {
	p := &Panner{Model: "equalpower", Distance: "inverse", Ref: 1, MaxD: 10000, Rolloff: 1, Inner: 360, Outer: 360, OuterGain: 0}
	n := g.newNode(1, 1, p, 2, ModeClampedMax, Speakers)
	for _, k := range []string{"positionX", "positionY", "positionZ", "orientationY", "orientationZ"} {
		n.NewParam(k, 0, -math.MaxFloat32, math.MaxFloat32, true)
	}
	n.NewParam("orientationX", 1, -math.MaxFloat32, math.MaxFloat32, true)
	return n
}

// Panner is a PannerNode's settings.
type Panner struct {
	Model, Distance         string
	Ref, MaxD, Rolloff      float64
	Inner, Outer, OuterGain float64
}

// PannerOf is n's settings.
func PannerOf(n *Node) *Panner { return n.Proc.(*Panner) }

type vec [3]float64

func (a vec) sub(b vec) vec     { return vec{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func (a vec) dot(b vec) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func (a vec) cross(b vec) vec {
	return vec{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}
func (a vec) len() float64 { return math.Sqrt(a.dot(a)) }
func (a vec) norm() vec {
	l := a.len()
	if l == 0 {
		return a
	}
	return vec{a[0] / l, a[1] / l, a[2] / l}
}
func (a vec) scale(k float64) vec { return vec{a[0] * k, a[1] * k, a[2] * k} }

func (p *Panner) azimuth(src, lis, fwd, up vec) float64 {
	sl := src.sub(lis)
	if sl.len() == 0 {
		return 0
	}
	sl = sl.norm()
	right := fwd.cross(up).norm()
	front := fwd.norm()
	upv := right.cross(front)
	proj := sl.sub(upv.scale(sl.dot(upv))).norm()
	az := 180 / math.Pi * math.Acos(math.Max(-1, math.Min(1, proj.dot(right))))
	if proj.dot(front) < 0 {
		az = 360 - az
	}
	if az >= 0 && az <= 270 {
		az = 90 - az
	} else {
		az = 450 - az
	}
	return az
}

func (p *Panner) distanceGain(d float64) float64 {
	switch p.Distance {
	case "linear":
		lo, hi := math.Min(p.Ref, p.MaxD), math.Max(p.Ref, p.MaxD)
		d = math.Max(lo, math.Min(hi, d))
		if p.MaxD == p.Ref {
			return 1 - math.Min(1, math.Max(0, p.Rolloff))
		}
		return 1 - math.Min(1, math.Max(0, p.Rolloff))*(d-p.Ref)/(p.MaxD-p.Ref)
	case "exponential":
		d = math.Max(d, p.Ref)
		if p.Ref == 0 {
			return 0
		}
		return math.Pow(d/p.Ref, -p.Rolloff)
	}
	d = math.Max(d, p.Ref)
	if p.Ref+p.Rolloff*(d-p.Ref) == 0 {
		return 0
	}
	return p.Ref / (p.Ref + p.Rolloff*(d-p.Ref))
}

func (p *Panner) coneGain(src, orient, lis vec) float64 {
	if orient.len() == 0 || p.Inner == 360 && p.Outer == 360 {
		return 1
	}
	stl := lis.sub(src).norm()
	angle := 180 / math.Pi * math.Acos(math.Max(-1, math.Min(1, stl.dot(orient.norm()))))
	abs, in, out := math.Abs(angle), math.Abs(p.Inner)/2, math.Abs(p.Outer)/2
	switch {
	case abs <= in:
		return 1
	case abs >= out:
		return p.OuterGain
	}
	x := (abs - in) / (out - in)
	return (1 - x) + p.OuterGain*x
}

func (p *Panner) Process(n *Node, in, out []Bus, t int64) {
	g := n.g
	L := g.Listener.Node
	L.pull(g.pass, t) // (its params, this quantum)
	x := in[0]
	o := newBus(2)
	at := func(nd *Node, a, b, c string, i int) vec {
		return vec{float64(nd.Params[a].Vals[i]), float64(nd.Params[b].Vals[i]), float64(nd.Params[c].Vals[i])}
	}
	constant := true
	for _, q := range append(n.paramList(), L.paramList()...) {
		constant = constant && q.Const
	}
	var gl, gr, gain float64
	var azm float64
	for i := range Quantum {
		if i == 0 || !constant {
			src := at(n, "positionX", "positionY", "positionZ", i)
			orient := at(n, "orientationX", "orientationY", "orientationZ", i)
			lis := at(L, "positionX", "positionY", "positionZ", i)
			fwd := at(L, "forwardX", "forwardY", "forwardZ", i)
			up := at(L, "upX", "upY", "upZ", i)
			azm = p.azimuth(src, lis, fwd, up)
			if azm < -90 {
				azm = -180 - azm
			} else if azm > 90 {
				azm = 180 - azm
			}
			gain = p.distanceGain(src.sub(lis).len()) * p.coneGain(src, orient, lis)
			var xx float64
			if len(x) == 1 {
				xx = (azm + 90) / 180
			} else if azm <= 0 {
				xx = (azm + 90) / 90
			} else {
				xx = azm / 90
			}
			gl, gr = math.Cos(xx*math.Pi/2), math.Sin(xx*math.Pi/2)
		}
		if len(x) == 1 {
			o[0][i] = float32(float64(x[0][i]) * gl * gain)
			o[1][i] = float32(float64(x[0][i]) * gr * gain)
			continue
		}
		l, r := float64(x[0][i]), float64(x[1][i])
		if azm <= 0 {
			o[0][i] = float32((l + r*gl) * gain)
			o[1][i] = float32(r * gr * gain)
		} else {
			o[0][i] = float32(l * gl * gain)
			o[1][i] = float32((r + l*gr) * gain)
		}
	}
	out[0] = o
}
