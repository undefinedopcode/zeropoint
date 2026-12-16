package media

import (
	"math/rand"
	"os"
	"testing"
)

// A damaged H.265 stream (bytes changed, samples cut short, a broken
// hvcC) is errors, or pictures, never a crash or a hang.
func TestHEVCBroken(t *testing.T) {
	data, err := os.ReadFile("testdata/clip-hevc.mp4")
	if err != nil {
		t.Fatal(err)
	}
	s, err := openMP4Pictures(BufferOf(data).NewReader())
	if err != nil {
		t.Fatal(err)
	}
	p := &mp4Pictures{s: s}
	var samples [][]byte
	for {
		pkt, err := p.next()
		if err != nil {
			break
		}
		samples = append(samples, append([]byte(nil), pkt.data...))
	}
	if len(samples) != 10 {
		t.Fatalf("%d samples", len(samples))
	}
	rng := rand.New(rand.NewSource(1))
	for round := range 300 {
		h := newHEVCDecoder()
		n, err := h.DecodeConfig(s.vtrack.priv)
		if err != nil {
			t.Fatal(err)
		}
		for _, smp := range samples {
			b := append([]byte(nil), smp...)
			switch round % 3 {
			case 0:
				for range 1 + rng.Intn(4) {
					b[4+rng.Intn(len(b)-4)] ^= byte(1 + rng.Intn(255))
				}
			case 1:
				b = b[:rng.Intn(len(b)+1)]
			case 2:
				rng.Read(b[4:])
			}
			h.DecodeSample(b, n)
			for {
				f, ok := h.Frame()
				if !ok {
					break
				}
				if f.Width != 64 || f.Height != 48 || len(f.Y) < f.YStride*47+64 {
					t.Fatalf("a %dx%d picture", f.Width, f.Height)
				}
			}
		}
		h.Flush()
		// (a config cut short, or changed: refused, or taken, not a crash)
		cfg := append([]byte(nil), s.vtrack.priv...)
		cfg[rng.Intn(len(cfg))] ^= 0xff
		newHEVCDecoder().DecodeConfig(cfg[:rng.Intn(len(cfg)+1)])
	}
}
