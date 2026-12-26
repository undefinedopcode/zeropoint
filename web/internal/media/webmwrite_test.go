package media

import (
	"bytes"
	"testing"
)

// A file written in one piece says its length and where its key frames
// are; taken in pieces, they're the file. Blocks of the two tracks come
// out in the order of their times, whichever came first.
func TestWebMWriter(t *testing.T) {
	write := func(take bool) []byte {
		w := NewWebMWriter("webm", []WebMTrack{{Codec: "V_VP8", Width: 64, Height: 48},
			{Codec: "A_PCM/FLOAT/IEEE", Rate: 48000, Channels: 1}})
		var out []byte
		if got := w.Take(false); got != nil {
			t.Fatalf("%d bytes of nothing", len(got))
		}
		for i := range 40 {
			w.Block(0, int64(i*50), 50, i%20 == 0, bytes.Repeat([]byte{byte(i)}, 200))
			if i%2 == 1 { // (the sound's late)
				w.Block(1, int64(i*50-50), 100, true, []byte{1, 2, 3, byte(i)})
			}
			if take && i%7 == 0 {
				out = append(out, w.Take(false)...)
			}
		}
		w.Finish(2000)
		return append(out, w.Take(false)...)
	}
	for _, take := range []bool{false, true} {
		f, err := openWebMFile(BufferOf(write(take)))
		if err != nil {
			t.Fatal(err)
		}
		if want := map[bool]float64{false: 2}[take]; !take && f.dur != want {
			t.Errorf("it's %v long, not %v", f.dur, want)
		}
		v := f.track(true)
		if v == nil || v.codec != "V_VP8" || f.track(false) == nil {
			t.Fatalf("its tracks: %+v", v)
		}
		src := &fileTrack{f: f, c: f.cursor(f.clusters), track: v.num}
		n := 0
		for ; ; n++ {
			p, err := src.next()
			if err != nil {
				break
			}
			if d := p.t - float64(n)*0.05; d > 0.0005 || d < -0.0005 || len(p.data) != 200 || p.data[0] != byte(n) {
				t.Fatalf("take %v: frame %d is %d bytes of %d at %v", take, n, len(p.data), p.data[0], p.t)
			}
		}
		if n != 40 {
			t.Errorf("take %v: %d frames, not 40", take, n)
		}
		if !take {
			src.seekTime(1.3)
			if p, err := src.next(); err != nil || p.data[0] != 20 {
				t.Errorf("a seek to 1.3 s goes to frame %v (%v), not the key frame, 20", p.data, err)
			}
		}
	}
}
