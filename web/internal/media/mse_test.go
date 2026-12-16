package media

import (
	"io"
	"math"
	"os"
	"strings"
	"testing"
)

// TestSource appends a WebM (or a fragmented MP4) in pieces to a MediaSource's SourceBuffer and
// plays it: the same sound and pictures as the file, by the buffered
// ranges.
func TestSource(t *testing.T) {
	for _, name := range []string{"clip-vp8.webm", "clip-vp9.webm", "clip-av1.webm", "clip-h264-frag.mp4", "clip-av1-frag.mp4", "clip-hevc-frag.mp4"} {
		data, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		src := NewSource()
		mime := `video/webm; codecs="vp8, opus"`
		if strings.HasSuffix(name, ".mp4") {
			mime = `video/mp4; codecs="avc1.640014, mp4a.40.2"`
		}
		if strings.Contains(name, "hevc") {
			mime = strings.Replace(mime, "avc1.640014", "hvc1.1.6.L93.B0", 1)
		}
		if strings.Contains(name, "av1") {
			mime = strings.Replace(strings.Replace(mime, "avc1.640014", "av01.0.00M.08", 1), "vp8", "av01.0.00M.08", 1)
		}
		sb, err := src.AddBuffer(mime)
		if err != nil {
			t.Fatal(err)
		}
		if src.Ready() {
			t.Fatal("ready before an initialization segment")
		}
		got := false
		for i, step := 0, 1; i < len(data); i, step = i+step, step*3%997+1 {
			res, err := sb.Append(data[i:min(len(data), i+step)])
			if err != nil {
				t.Fatalf("%s: append at %d: %v", name, i, err)
			}
			got = got || res.First
		}
		if !got || !src.Ready() {
			t.Fatalf("%s: no initialization segment", name)
		}
		r := sb.Buffered()
		if len(r) != 1 || r[0][0] > 0.001 || math.Abs(r[0][1]-1) > 0.15 {
			t.Fatalf("%s: buffered %v", name, r)
		}
		src.SetEnded(true)
		st, v, err := OpenSource(src, true)
		if err != nil || v == nil {
			t.Fatalf("%s: open: %v", name, err)
		}
		if w, h := v.Size(); w != 64 || h != 48 {
			t.Fatalf("%s: size %dx%d", name, w, h)
		}
		frames := 0
		var firstRGBA, lastRGBA []byte
		for {
			_, _, _, px, err := v.Next()
			if err != nil {
				if err != io.EOF {
					t.Fatal(err)
				}
				break
			}
			if frames == 0 {
				firstRGBA = px
			}
			lastRGBA = px
			frames++
		}
		if frames != 10 || firstRGBA[0] < 200 || firstRGBA[2] > 60 || lastRGBA[2] < 200 {
			t.Fatalf("%s: %d frames, first %v, last %v", name, frames, firstRGBA[:4], lastRGBA[:4])
		}
		n := 0
		buf := make([]float32, 4096)
		for {
			k, err := st.Read(buf)
			n += k
			if err != nil {
				break
			}
		}
		if secs := float64(n) / float64(st.Rate()*st.Channels()); math.Abs(secs-1) > 0.1 {
			t.Fatalf("%s: %.3fs of sound", name, secs)
		}
		// Seek back: the first picture again.
		v.Seek(0.1)
		tt, _, _, px, err := v.Next()
		if err != nil || tt > 0.11 || px[0] < 200 {
			t.Fatalf("%s: after seek: %v %v %v", name, tt, err, px[:4])
		}
		// Remove the second half: buffered to half way, and the reader
		// stalls there until the stream's ended.
		sb.Remove(0.5, math.Inf(1))
		if r := sb.Buffered(); len(r) != 1 || math.Abs(r[0][1]-0.5) > 0.06 {
			t.Fatalf("%s: buffered after remove %v", name, r)
		}
		src.SetEnded(false)
		v.Seek(0)
		k := 0
		for {
			_, _, _, _, err := v.Next()
			if err == ErrStalled {
				break
			}
			if err != nil {
				t.Fatalf("%s: %v after %d", name, err, k)
			}
			k++
		}
		// (H.264 holds back as many as it may reorder: two here, to come
		// out once more comes or the stream ends. The H.265 clip's GOPs
		// are open: the CRA at 0.5 has the frames at 0.3 and 0.4 lead
		// it, and they go with it, leaving three pictures, all held back)
		want := 5
		switch {
		case strings.Contains(name, "h264"):
			want = 3
		case strings.Contains(name, "hevc"):
			want = 0
		}
		if k != want {
			t.Fatalf("%s: %d frames before the stall", name, k)
		}
	}
}

// TestSourceErrors: what's not WebM, or a cluster before the tracks, is
// an error; a type this doesn't play isn't supported.
func TestSourceErrors(t *testing.T) {
	src := NewSource()
	if _, err := src.AddBuffer(`video/mp4; codecs="hev1.4.10.L93.B0"`); err == nil {
		t.Fatal("HEVC's range extensions supported")
	}
	if !SourceSupports(`video/mp4; codecs="avc1.42E01E, mp4a.40.2"`) || SourceSupports(`video/mp4; codecs="avc1.6E0028"`) {
		t.Fatal("isTypeSupported: mp4")
	}
	if !SourceSupports(`video/webm; codecs="vp9"`) || !SourceSupports("audio/webm") || SourceSupports("audio/mpeg") {
		t.Fatal("isTypeSupported")
	}
	sb, _ := src.AddBuffer("video/webm")
	if _, err := sb.Append([]byte("not webm at all")); err == nil {
		t.Fatal("garbage accepted")
	}
}

// TestSourceAudio: fragmented MP4 sound (Opus, FLAC, HE-AAC; AAC-LC's in TestSource)
// appended to a SourceBuffer plays as the file does.
func TestSourceAudio(t *testing.T) {
	for _, c := range []struct {
		file, codec string
		secs        float64
	}{
		{"tone-opus-frag.mp4", "opus", 0.5}, {"tone-flac-frag.mp4", "flac", 0.5},
		{"tone-he-frag.mp4", "mp4a.40.5", 0.65}, // (fdk-aac's delay, and no edit list)
	} {
		data, err := os.ReadFile("testdata/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		mime := `audio/mp4; codecs="` + c.codec + `"`
		if !SourceSupports(mime) {
			t.Fatalf("%s: not supported", mime)
		}
		src := NewSource()
		sb, err := src.AddBuffer(mime)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < len(data); i += 500 {
			if _, err := sb.Append(data[i:min(len(data), i+500)]); err != nil {
				t.Fatalf("%s: append at %d: %v", c.file, i, err)
			}
		}
		if r := sb.Buffered(); len(r) != 1 || math.Abs(r[0][1]-r[0][0]-c.secs) > 0.06 {
			t.Fatalf("%s: buffered %v", c.file, r)
		}
		src.SetEnded(true)
		st, _, err := OpenSource(src, false)
		if err != nil {
			t.Fatalf("%s: open: %v", c.file, err)
		}
		pcm := decodeAll(t, st)
		ch, rate := st.Channels(), st.Rate()
		if secs := float64(len(pcm)/ch) / float64(rate); math.Abs(secs-c.secs) > 0.06 {
			t.Errorf("%s: %.3fs", c.file, secs)
		}
		mid := pcm[len(pcm)/4/ch*ch : len(pcm)*3/4/ch*ch]
		if hz, rms := tone(mid, ch, rate); math.Abs(hz-440) > 10 || rms < 0.05 {
			t.Errorf("%s: tone %.1fHz rms %.3f", c.file, hz, rms)
		}
	}
}
