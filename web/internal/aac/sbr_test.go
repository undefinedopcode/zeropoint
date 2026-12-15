package aac

import (
	"math"
	"math/cmplx"
	"os"
	"strconv"
	"strings"
	"testing"
)

// The QMF banks with no high band: the input at twice the rate, the same
// (but delayed).
func TestSBRQMF(t *testing.T) {
	s := newSBR(22050, false)
	const f = 1000.0
	var out []float64
	for fr := range 8 {
		in := make([]float64, 1024)
		for i := range in {
			in[i] = 10000 * math.Sin(2*math.Pi*f*float64(fr*1024+i)/22050)
		}
		o := make([]float64, 2048)
		s.process(0, in, o)
		out = append(out, o...)
	}
	// Past the start, against the best fitting sine at 44.1k.
	x := out[4096:]
	var c, sn, cc, ss, cs float64
	for i, v := range x {
		a := 2 * math.Pi * f * float64(i) / 44100
		c += v * math.Cos(a)
		sn += v * math.Sin(a)
		cc += math.Cos(a) * math.Cos(a)
		ss += math.Sin(a) * math.Sin(a)
		cs += math.Cos(a) * math.Sin(a)
	}
	a, b := c/cc, sn/ss
	amp := math.Hypot(a, b)
	errE, sigE := 0.0, 0.0
	for i, v := range x {
		ph := 2 * math.Pi * f * float64(i) / 44100
		fit := a*math.Cos(ph) + b*math.Sin(ph)
		errE += (v - fit) * (v - fit)
		sigE += fit * fit
	}
	snr := 10 * math.Log10(sigE/errE)
	t.Logf("amplitude %.1f, SNR %.1f dB", amp, snr)
	if math.Abs(amp-10000) > 200 || snr < 50 {
		t.Fatalf("amplitude %.1f, SNR %.1f dB", amp, snr)
	}
}

// k2 by the spec's formula is the stop frequency table's.
func TestSBRStop(t *testing.T) {
	want := map[int][]int{
		48000: {21, 23, 25, 27, 29, 32, 35, 38, 41, 45, 49, 54, 59},
		44100: {23, 25, 27, 29, 31, 34, 37, 40, 43, 47, 51, 55, 59},
		32000: {32, 34, 36, 38, 40, 42, 44, 46, 49, 52, 55, 58, 61},
		22050: {35, 36, 38, 40, 42, 44, 46, 48, 50, 52, 55, 58, 61},
		16000: {48, 49, 50, 51, 52, 53, 54, 55, 56, 57, 58, 60, 62},
	}
	for fs, ks := range want {
		for i, k := range ks {
			if got := sbrStop(fs, i); got != k {
				t.Errorf("fs %d stop %d: %d, want %d", fs, i, got, k)
			}
		}
	}
}

// blockBands are each 4096-sample block's energies in bands (from 0, 2,
// 5, 8, 11, 14 and 17kHz), by channel: a decode's shape, to compare.
func blockBands(x []float32, nch, rate int) [][]float64 {
	const n = 4096
	edges := []float64{0, 2000, 5000, 8000, 11000, 14000, 17000, 22050}
	var out [][]float64
	for s := 0; (s+n)*nch <= len(x); s += n {
		for c := range nch {
			buf := make([]complex128, n)
			for i := range n {
				w := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/n)
				buf[i] = complex(float64(x[(s+i)*nch+c])*w, 0)
			}
			f := fft(buf)
			e := make([]float64, len(edges)-1)
			for k := 1; k < n/2; k++ {
				hz := float64(k) * float64(rate) / n
				for b := range e {
					if hz >= edges[b] && hz < edges[b+1] {
						e[b] += real(f[k])*real(f[k]) + imag(f[k])*imag(f[k])
					}
				}
			}
			out = append(out, e)
		}
	}
	return out
}

func fft(x []complex128) []complex128 {
	n := len(x)
	if n == 1 {
		return x
	}
	ev, od := make([]complex128, n/2), make([]complex128, n/2)
	for i := range n / 2 {
		ev[i], od[i] = x[2*i], x[2*i+1]
	}
	e, o := fft(ev), fft(od)
	out := make([]complex128, n)
	for k := range n / 2 {
		t := cmplx.Exp(complex(0, -2*math.Pi*float64(k)/float64(n))) * o[k]
		out[k], out[k+n/2] = e[k]+t, e[k]-t
	}
	return out
}

// HE-AAC v1 and v2 (fdk-aac's, at 32kb/s) decode as ffmpeg decodes them:
// their band energies, block by block, are its (testdata/*.bands).
func TestHEAAC(t *testing.T) {
	for _, name := range []string{"he-v1", "he-v2"} {
		data, err := os.ReadFile("testdata/" + name + ".aac")
		if err != nil {
			t.Fatal(err)
		}
		d, _ := NewDecoder()
		pcm, err := d.DecodeFloat(data)
		if err != nil {
			t.Fatal(err)
		}
		if d.SampleRate() != 44100 || d.Channels() != 2 || d.FrameSamples() != 2048 {
			t.Fatalf("%s: rate %d, %d channels, %d a frame", name, d.SampleRate(), d.Channels(), d.FrameSamples())
		}
		want, err := os.ReadFile("testdata/" + name + ".bands")
		if err != nil {
			t.Fatal(err)
		}
		got := blockBands(pcm, 2, 44100)
		lines := strings.Split(strings.TrimSpace(string(want)), "\n")
		if len(lines) != len(got) {
			t.Fatalf("%s: %d blocks, want %d", name, len(got), len(lines))
		}
		worst := 0.0
		for i, l := range lines {
			for b, f := range strings.Fields(l) {
				w, _ := strconv.ParseFloat(f, 64)
				if w < 1e-3 {
					continue
				}
				worst = max(worst, math.Abs(10*math.Log10(got[i][b]/w)))
			}
		}
		if worst > 0.1 {
			t.Errorf("%s: a band's %.2fdB off", name, worst)
		}
	}
}
