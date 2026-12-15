package webaudio

import (
	"math"
	"math/cmplx"
)

// ------------------------------------------------------------ biquad --

// NewBiquad makes a BiquadFilterNode.
func (g *Graph) NewBiquad() *Node {
	b := &biquad{Type: "lowpass"}
	n := g.newNode(1, 1, b, 2, ModeMax, Speakers)
	nyq := float32(g.Rate / 2)
	n.NewParam("frequency", 350, 0, nyq, true)
	lim := float32(1200 * math.Log2(math.MaxFloat32))
	n.NewParam("detune", 0, -lim, lim, true)
	n.NewParam("Q", 1, -math.MaxFloat32, math.MaxFloat32, true)
	n.NewParam("gain", 0, -math.MaxFloat32, float32(40*math.Log10(math.MaxFloat32)), true)
	return n
}

type biquad struct {
	Type  string
	state [][4]float64 // per channel: x1, x2, y1, y2
	quiet int
}

// SetBiquadType sets a biquad's type.
func SetBiquadType(n *Node, t string) { n.Proc.(*biquad).Type = t }

// coef is the biquad's coefficients (b0, b1, b2, a1, a2: a0's 1) for a
// frequency f (Hz), detune, Q and gain at rate.
func biquadCoef(typ string, f, detune, q, gain, rate float64) [5]float64 {
	nyq := rate / 2
	freq := f * math.Pow(2, detune/1200) / nyq
	freq = math.Max(0, math.Min(1, freq))
	A := math.Pow(10, gain/40)
	norm := func(b0, b1, b2, a0, a1, a2 float64) [5]float64 {
		return [5]float64{b0 / a0, b1 / a0, b2 / a0, a1 / a0, a2 / a0}
	}
	w0 := math.Pi * freq
	k := math.Cos(w0)
	switch typ {
	case "lowpass":
		if freq == 1 {
			return [5]float64{1, 0, 0, 0, 0}
		}
		alpha := math.Sin(w0) / (2 * math.Pow(10, q/20))
		beta := (1 - k) / 2
		return norm(beta, 2*beta, beta, 1+alpha, -2*k, 1-alpha)
	case "highpass":
		if freq == 1 {
			return [5]float64{0, 0, 0, 0, 0}
		}
		if freq == 0 {
			return [5]float64{1, 0, 0, 0, 0}
		}
		alpha := math.Sin(w0) / (2 * math.Pow(10, q/20))
		beta := (1 + k) / 2
		return norm(beta, -2*beta, beta, 1+alpha, -2*k, 1-alpha)
	case "bandpass":
		if freq <= 0 || freq >= 1 {
			return [5]float64{}
		}
		if q <= 0 {
			return [5]float64{1, 0, 0, 0, 0}
		}
		alpha := math.Sin(w0) / (2 * q)
		return norm(alpha, 0, -alpha, 1+alpha, -2*k, 1-alpha)
	case "lowshelf", "highshelf":
		hi := typ == "highshelf"
		if freq == 1 {
			if hi {
				return [5]float64{1, 0, 0, 0, 0}
			}
			return [5]float64{A * A, 0, 0, 0, 0}
		}
		if freq == 0 {
			if hi {
				return [5]float64{A * A, 0, 0, 0, 0}
			}
			return [5]float64{1, 0, 0, 0, 0}
		}
		alpha := 0.5 * math.Sin(w0) * math.Sqrt((A+1/A)*(1/1.0-1)+2)
		k2 := 2 * math.Sqrt(A) * alpha
		ap, am := A+1, A-1
		if hi {
			return norm(A*(ap+am*k+k2), -2*A*(am+ap*k), A*(ap+am*k-k2), ap-am*k+k2, 2*(am-ap*k), ap-am*k-k2)
		}
		return norm(A*(ap-am*k+k2), 2*A*(am-ap*k), A*(ap-am*k-k2), ap+am*k+k2, -2*(am+ap*k), ap+am*k-k2)
	case "peaking":
		if freq <= 0 || freq >= 1 {
			return [5]float64{1, 0, 0, 0, 0}
		}
		if q <= 0 {
			return [5]float64{A * A, 0, 0, 0, 0}
		}
		alpha := math.Sin(w0) / (2 * q)
		return norm(1+alpha*A, -2*k, 1-alpha*A, 1+alpha/A, -2*k, 1-alpha/A)
	case "notch":
		if freq <= 0 || freq >= 1 {
			return [5]float64{1, 0, 0, 0, 0}
		}
		if q <= 0 {
			return [5]float64{}
		}
		alpha := math.Sin(w0) / (2 * q)
		return norm(1, -2*k, 1, 1+alpha, -2*k, 1-alpha)
	case "allpass":
		if freq <= 0 || freq >= 1 {
			return [5]float64{1, 0, 0, 0, 0}
		}
		if q <= 0 {
			return [5]float64{-1, 0, 0, 0, 0}
		}
		alpha := math.Sin(w0) / (2 * q)
		return norm(1-alpha, -2*k, 1+alpha, 1+alpha, -2*k, 1-alpha)
	}
	return [5]float64{1, 0, 0, 0, 0}
}

func (b *biquad) Process(n *Node, in, out []Bus, t int64) {
	x := in[0]
	for len(b.state) < len(x) {
		b.state = append(b.state, [4]float64{})
	}
	b.state = b.state[:len(x)]
	f, d, q, gn := n.Params["frequency"], n.Params["detune"], n.Params["Q"], n.Params["gain"]
	rate := n.g.Rate
	constant := f.Const && d.Const && q.Const && gn.Const
	var c [5]float64
	if constant {
		c = biquadCoef(b.Type, float64(f.Vals[0]), float64(d.Vals[0]), float64(q.Vals[0]), float64(gn.Vals[0]), rate)
	}
	o := newBus(len(x))
	for i := range Quantum {
		if !constant {
			c = biquadCoef(b.Type, float64(f.Vals[i]), float64(d.Vals[i]), float64(q.Vals[i]), float64(gn.Vals[i]), rate)
		}
		for ch := range x {
			s := &b.state[ch]
			xi := float64(x[ch][i])
			y := c[0]*xi + c[1]*s[0] + c[2]*s[1] - c[3]*s[2] - c[4]*s[3]
			if math.IsNaN(y) || math.IsInf(y, 0) {
				y = 0
			}
			s[1], s[0] = s[0], xi
			s[3], s[2] = s[2], y
			o[ch][i] = float32(y)
		}
	}
	out[0] = o
	if silent(x) {
		b.quiet += Quantum
	} else {
		b.quiet = 0
	}
}

func (b *biquad) Done() bool { return b.quiet > int(10*Quantum) }

// BiquadResponse is a biquad's magnitude and phase response at
// frequencies (Hz), as its params are now.
func BiquadResponse(n *Node, freqs []float64) (mag, phase []float64) {
	b := n.Proc.(*biquad)
	p := func(k string) float64 { return float64(n.Params[k].Current()) }
	rate := n.g.Rate
	c := biquadCoef(b.Type, p("frequency"), p("detune"), p("Q"), p("gain"), rate)
	return response([]float64{c[0], c[1], c[2]}, []float64{1, c[3], c[4]}, freqs, rate)
}

func response(ff, fb []float64, freqs []float64, rate float64) (mag, phase []float64) {
	mag, phase = make([]float64, len(freqs)), make([]float64, len(freqs))
	nyq := rate / 2
	for i, f := range freqs {
		if f < 0 || f > nyq || math.IsNaN(f) {
			mag[i], phase[i] = math.NaN(), math.NaN()
			continue
		}
		z := cmplx.Exp(complex(0, -math.Pi*f/nyq)) // z^-1
		var num, den complex128
		zk := complex(1, 0)
		for _, b := range ff {
			num += complex(b, 0) * zk
			zk *= z
		}
		zk = 1
		for _, a := range fb {
			den += complex(a, 0) * zk
			zk *= z
		}
		h := num / den
		mag[i], phase[i] = cmplx.Abs(h), cmplx.Phase(h)
	}
	return
}

// -------------------------------------------------------------- IIR --

// NewIIR makes an IIRFilterNode of feedforward and feedback
// coefficients (feedback[0] not 0).
func (g *Graph) NewIIR(ff, fb []float64) *Node {
	a0 := fb[0]
	f := &iir{ff: make([]float64, len(ff)), fb: make([]float64, len(fb))}
	for i := range ff {
		f.ff[i] = ff[i] / a0
	}
	for i := range fb {
		f.fb[i] = fb[i] / a0
	}
	f.raw = [2][]float64{ff, fb}
	return g.newNode(1, 1, f, 2, ModeMax, Speakers)
}

type iir struct {
	ff, fb []float64
	raw    [2][]float64
	hist   [][2][]float64 // per channel: past inputs, past outputs (newest first)
	quiet  int
}

func (f *iir) Process(n *Node, in, out []Bus, t int64) {
	x := in[0]
	for len(f.hist) < len(x) {
		f.hist = append(f.hist, [2][]float64{make([]float64, len(f.ff)), make([]float64, len(f.fb))})
	}
	o := newBus(len(x))
	for ch := range x {
		h := &f.hist[ch]
		for i := range Quantum {
			xs, ys := h[0], h[1]
			copy(xs[1:], xs[:len(xs)-1])
			xs[0] = float64(x[ch][i])
			y := 0.0
			for k, b := range f.ff {
				y += b * xs[k]
			}
			for k := 1; k < len(f.fb); k++ {
				y -= f.fb[k] * ys[k-1]
			}
			if len(ys) > 1 {
				copy(ys[1:], ys[:len(ys)-1])
			}
			if len(ys) > 0 {
				ys[0] = y
			}
			o[ch][i] = float32(y)
		}
	}
	out[0] = o
	if silent(x) {
		f.quiet += Quantum
	} else {
		f.quiet = 0
	}
}

func (f *iir) Done() bool { return f.quiet > int(10*Quantum) }

// IIRResponse is an IIR filter's magnitude and phase response.
func IIRResponse(n *Node, freqs []float64) (mag, phase []float64) {
	f := n.Proc.(*iir)
	return response(f.raw[0], f.raw[1], freqs, n.g.Rate)
}

// -------------------------------------------------------- waveshaper --

// NewWaveShaper makes a WaveShaperNode.
func (g *Graph) NewWaveShaper() *Node {
	return g.newNode(1, 1, &shaper{Oversample: "none"}, 2, ModeMax, Speakers)
}

type shaper struct {
	Curve      []float32
	Oversample string
	up, down   [][]float64 // (oversampling's filter state, per channel)
}

// SetCurve sets a wave shaper's curve (nil: none) and oversampling.
func SetCurve(n *Node, curve []float32, oversample string) {
	s := n.Proc.(*shaper)
	s.Curve, s.Oversample = curve, oversample
}

func (s *shaper) shape(v float32) float32 {
	c := s.Curve
	n := len(c)
	if n == 0 {
		return v
	}
	if n == 1 {
		return c[0]
	}
	x := float64(n-1) / 2 * (float64(v) + 1)
	if x <= 0 {
		return c[0]
	}
	if x >= float64(n-1) {
		return c[n-1]
	}
	k := int(x)
	f := float32(x - float64(k))
	return (1-f)*c[k] + f*c[k+1]
}

func (s *shaper) Process(n *Node, in, out []Bus, t int64) {
	x := in[0]
	o := newBus(len(x))
	factor := map[string]int{"2x": 2, "4x": 4}[s.Oversample]
	for ch := range x {
		if factor == 0 || len(s.Curve) == 0 {
			for i, v := range x[ch] {
				o[ch][i] = s.shape(v)
			}
			continue
		}
		// Oversampled: up by linear interpolation, shaped, averaged back
		// down (keeps the aliasing a curve makes lower).
		for len(s.up) <= ch {
			s.up = append(s.up, []float64{0})
		}
		prev := s.up[ch][0]
		for i, v := range x[ch] {
			var sum float32
			for k := 1; k <= factor; k++ {
				f := float64(k) / float64(factor)
				sum += s.shape(float32(prev + (float64(v)-prev)*f))
			}
			o[ch][i] = sum / float32(factor)
			prev = float64(v)
		}
		s.up[ch][0] = prev
	}
	out[0] = o
}
