package webaudio

import (
	"math"
	"testing"
)

func render(g *Graph, frames int) [][]float32 {
	chans := make([][]float32, g.Dest.ChannelCount)
	for i := range chans {
		chans[i] = make([]float32, frames)
	}
	g.RenderOffline(chans, int64(frames))
	return chans
}

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

// A constant source through a gain whose gain ramps linearly from 0 to 1
// over 1000 frames.
func TestGainRamp(t *testing.T) {
	g := NewGraph(1000, 1)
	src := g.NewConstantSource()
	gn := g.NewGain()
	src.Connect(0, gn, 0)
	gn.Connect(0, g.Dest, 0)
	src.Proc.(Scheduled).Start(0)
	p := gn.Params["gain"]
	p.SetValueAtTime(0, 0)
	p.LinearRampToValueAtTime(1, 1)
	out := render(g, 1024)[0]
	for _, i := range []int{0, 250, 500, 999} {
		if !near(float64(out[i]), float64(i)/1000, 1e-6) {
			t.Errorf("at %d: %v", i, out[i])
		}
	}
	if out[1010] != 1 {
		t.Errorf("after: %v", out[1010])
	}
}

// setTargetAtTime approaches its target exponentially; an exponential
// ramp's ends are its values.
func TestParamCurves(t *testing.T) {
	g := NewGraph(1000, 1)
	src := g.NewConstantSource()
	src.Connect(0, g.Dest, 0)
	src.Proc.(Scheduled).Start(0)
	p := src.Params["offset"]
	p.SetValueAtTime(1, 0)
	p.SetTargetAtTime(0, 0.1, 0.1)
	p.SetValueAtTime(1, 0.5)
	p.ExponentialRampToValueAtTime(100, 0.7)
	out := render(g, 1024)[0]
	if !near(float64(out[200]), math.Exp(-1), 1e-5) {
		t.Errorf("target: %v", out[200])
	}
	if !near(float64(out[600]), 10, 1e-3) || out[800] != 100 {
		t.Errorf("exponential: %v %v", out[600], out[800])
	}
}

// A delay of 300 frames; a source that ends says so.
func TestDelayAndEnded(t *testing.T) {
	g := NewGraph(1000, 1)
	src := g.NewConstantSource()
	d := g.NewDelay(1)
	src.Connect(0, d, 0)
	d.Connect(0, g.Dest, 0)
	d.Params["delayTime"].SetValue(0.3)
	src.Proc.(Scheduled).Start(0)
	src.Proc.(Scheduled).Stop(0.1)
	out := render(g, 1024)[0]
	if out[299] != 0 || out[300] != 1 || out[399] != 1 || out[400] != 0 {
		t.Errorf("delayed: %v %v %v %v", out[299], out[300], out[399], out[400])
	}
	if ev := g.TakeEvents(); len(ev) != 1 || ev[0].Kind != "ended" || ev[0].Node != src.ID {
		t.Errorf("events: %v", ev)
	}
}

// A feedback loop through a delay echoes, a quantum (at least) apart.
func TestDelayCycle(t *testing.T) {
	g := NewGraph(1000, 1)
	src := g.NewBufferSource()
	SetBuffer(src, &Buffer{Rate: 1000, Chans: [][]float32{{1}}})
	StartBuffer(src, 0, 0, math.Inf(1))
	d := g.NewDelay(1)
	fb := g.NewGain()
	fb.Params["gain"].SetValue(0.5)
	src.Connect(0, d, 0)
	d.Connect(0, fb, 0)
	fb.Connect(0, d, 0)
	d.Connect(0, g.Dest, 0)
	d.Params["delayTime"].SetValue(0.2)
	out := render(g, 1024)[0]
	if out[200] != 1 || out[400] != 0.5 || out[600] != 0.25 {
		t.Errorf("echoes: %v %v %v", out[200], out[400], out[600])
	}
}

// A buffer plays at half speed (interpolated), and loops.
func TestBufferSource(t *testing.T) {
	g := NewGraph(1000, 1)
	src := g.NewBufferSource()
	SetBuffer(src, &Buffer{Rate: 1000, Chans: [][]float32{{0, 1, 2, 3}}})
	src.Params["playbackRate"].SetValue(0.5)
	SetLoop(src, true, 0, 0)
	StartBuffer(src, 0, 0, math.Inf(1))
	src.Connect(0, g.Dest, 0)
	out := render(g, 16)[0]
	want := []float32{0, 0.5, 1, 1.5, 2, 2.5, 3, 1.5, 0, 0.5}
	for i, w := range want {
		if out[i] != w {
			t.Fatalf("%v", out[:10])
		}
	}
}

// A convolver with a unit impulse at frame 130 (normalization off) is
// a delay of 130.
func TestConvolver(t *testing.T) {
	g := NewGraph(1000, 1)
	ir := make([]float32, 300)
	ir[130] = 1
	c := g.NewConvolver()
	SetResponse(c, &Buffer{Rate: 1000, Chans: [][]float32{ir}}, false)
	src := g.NewBufferSource()
	SetBuffer(src, &Buffer{Rate: 1000, Chans: [][]float32{{1, 2, 3}}})
	StartBuffer(src, 0, 0, math.Inf(1))
	src.Connect(0, c, 0)
	c.Connect(0, g.Dest, 0)
	out := render(g, 512)[0]
	if !near(float64(out[130]), 1, 1e-5) || !near(float64(out[132]), 3, 1e-5) || !near(float64(out[129]), 0, 1e-5) {
		t.Errorf("%v", out[128:134])
	}
}

// A sine oscillator at 100 Hz; a lowpass biquad lets through what's well
// under its cutoff.
func TestOscillatorAndBiquad(t *testing.T) {
	g := NewGraph(48000, 1)
	o := g.NewOscillator()
	o.Params["frequency"].SetValue(100)
	o.Proc.(Scheduled).Start(0)
	o.Connect(0, g.Dest, 0)
	out := render(g, 1024)[0]
	if !near(float64(out[120]), math.Sin(2*math.Pi*100*120/48000), 1e-5) {
		t.Errorf("sine: %v", out[120])
	}
	g = NewGraph(48000, 1)
	o = g.NewOscillator()
	SetWave(o, BuiltinWave("square"))
	o.Params["frequency"].SetValue(100)
	o.Proc.(Scheduled).Start(0)
	o.Connect(0, g.Dest, 0)
	out = render(g, 1024)[0]
	// (normalized, Gibbs overshoot and all, to a peak of 1)
	if !near(float64(out[120]), 0.85, 0.05) || !near(float64(out[360]), -0.85, 0.05) {
		t.Errorf("square: %v %v", out[120], out[360])
	}
	mag, _ := BiquadResponse(g.NewBiquad(), []float64{10, 20000})
	if !near(mag[0], 1, 0.01) || mag[1] > 0.01 {
		t.Errorf("lowpass response: %v", mag)
	}
}

// The analyser's spectrum of a sine peaks at its frequency.
func TestAnalyser(t *testing.T) {
	g := NewGraph(48000, 1)
	o := g.NewOscillator()
	o.Params["frequency"].SetValue(1500)
	o.Proc.(Scheduled).Start(0)
	a := g.NewAnalyser()
	o.Connect(0, a, 0)
	render(g, 4096)
	an := AnalyserOf(a)
	an.Smoothing = 0
	db := an.Spectrum(g.Frame)
	peak := 0
	for k := range db {
		if db[k] > db[peak] {
			peak = k
		}
	}
	if want := 1500 * 2048 / 48000; peak != want {
		t.Errorf("peak at bin %d, not %d", peak, want)
	}
}

// A compressor looks ahead: its output is its input 6ms later (288
// frames at 48kHz), with the gain the input had then.
func TestCompressorLookahead(t *testing.T) {
	g := NewGraph(48000, 1)
	o := g.NewOscillator()
	o.Params["frequency"].SetValue(1000)
	o.Proc.(Scheduled).Start(0)
	c := g.NewCompressor()
	o.Connect(0, c, 0)
	c.Connect(0, g.Dest, 0)
	out := render(g, 1024)[0]
	first := 0
	for first < len(out) && out[first] == 0 {
		first++
	}
	// (the sine's first sample is 0: its second is the first heard)
	if first != 289 {
		t.Errorf("first sound at frame %d, want 289", first)
	}
	if r := Reduction(c); r >= 0 {
		t.Errorf("reduction %v: the gain didn't come down", r)
	}
}
