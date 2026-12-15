package h264

import (
	"os"
	"path/filepath"
	"testing"
)

// TestVectors decodes small streams (made with x264: High profile with
// CABAC, B frames, weighted prediction and cropping; High with CAVLC
// and temporal direct; Baseline with 3 references) and checks each
// frame against what the reference decoder made of it.
func TestVectors(t *testing.T) {
	m, _ := filepath.Glob("testdata/*.264")
	if len(m) == 0 {
		t.Fatal("no test vectors")
	}
	for _, f := range m {
		want, err := readLines(f + ".md5")
		if err != nil {
			t.Fatal(err)
		}
		got, err := decodeFile(f)
		if err != nil {
			t.Errorf("%s: %v", f, err)
			continue
		}
		if len(got) != len(want) {
			t.Errorf("%s: %d frames, want %d", f, len(got), len(want))
			continue
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s: frame %d differs", f, i)
				break
			}
		}
	}
}

// FuzzDecode decodes damaged streams: nothing may panic.
func FuzzDecode(f *testing.F) {
	m, _ := filepath.Glob("testdata/*.264")
	for _, p := range m {
		b, _ := os.ReadFile(p)
		f.Add(b, uint32(1), uint8(0))
	}
	f.Fuzz(func(t *testing.T, b []byte, seed uint32, flips uint8) {
		b = append([]byte(nil), b...)
		x := seed
		for i := 0; i < int(flips) && len(b) > 0; i++ {
			x = x*1664525 + 1013904223
			b[int(x>>8)%len(b)] ^= byte(x >> 24)
		}
		d := NewDecoder()
		for _, nal := range SplitAnnexB(b) {
			d.Decode(nal)
			for {
				if _, ok := d.Frame(); !ok {
					break
				}
			}
		}
		d.Flush()
	})
}
