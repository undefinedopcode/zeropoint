package media

import (
	"io"
	"math"
	"os"
	"testing"
	"time"
)

// decodeAll reads s to its end.
func decodeAll(t *testing.T, s Stream) []float32 {
	t.Helper()
	var out []float32
	buf := make([]float32, 4096)
	for {
		n, err := s.Read(buf)
		out = append(out, buf[:n]...)
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if n == 0 {
			t.Fatal("read nothing, and no error")
		}
	}
}

// tone measures channel 0's frequency (by its zero crossings) and level.
func tone(pcm []float32, ch, rate int) (hz, rms float64) {
	cross, sum, n := 0, 0.0, 0
	prev := float32(0)
	for i := 0; i < len(pcm); i += ch {
		v := pcm[i]
		if prev < 0 && v >= 0 {
			cross++
		}
		prev = v
		sum += float64(v * v)
		n++
	}
	if n == 0 {
		return 0, 0
	}
	return float64(cross) / (float64(n) / float64(rate)), math.Sqrt(sum / float64(n))
}

// Each format decodes to the half second of 440Hz it was made from
// (ffmpeg: sine=440 for 0.5s, stereo), seeks to the middle, and decodes
// from a resource still downloading.
func TestDecode(t *testing.T) {
	for _, c := range []struct {
		file string
		rate int
	}{
		{"tone.wav", 11025}, {"tone.mp3", 44100}, {"tone.aac", 44100}, {"tone.m4a", 44100}, {"tone-frag.m4a", 44100},
		{"tone.opus", 48000}, {"tone.ogg", 44100}, {"tone.flac", 44100}, {"tone.webm", 48000}, {"tone-vorbis.webm", 44100},
		{"tone-opus.mp4", 48000}, {"tone-opus-frag.mp4", 48000}, {"tone-flac.mp4", 44100}, {"tone-flac-frag.mp4", 44100}, {"tone-flac.mka", 44100}, {"tone-flac.oga", 44100},
	} {
		t.Run(c.file, func(t *testing.T) {
			data, err := os.ReadFile("testdata/" + c.file)
			if err != nil {
				t.Fatal(err)
			}
			s, err := Open(BufferOf(data))
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			if s.Rate() != c.rate || s.Channels() != 2 {
				t.Fatalf("rate %d channels %d", s.Rate(), s.Channels())
			}
			if d := s.Duration(); math.Abs(d-0.5) > 0.06 {
				t.Errorf("duration %v", d)
			}
			pcm := decodeAll(t, s)
			secs := float64(len(pcm)/2) / float64(c.rate)
			if math.Abs(secs-0.5) > 0.06 {
				t.Errorf("decoded %.3fs", secs)
			}
			// (the middle: codecs' edges ramp)
			mid := pcm[len(pcm)/4/2*2 : len(pcm)*3/4/2*2]
			if hz, rms := tone(mid, 2, c.rate); math.Abs(hz-440) > 10 || rms < 0.05 {
				t.Errorf("tone %.1fHz rms %.3f", hz, rms)
			}
			if err := s.Seek(0.25); err != nil {
				t.Fatalf("seek: %v", err)
			}
			rest := decodeAll(t, s)
			if secs := float64(len(rest)/2) / float64(c.rate); math.Abs(secs-0.25) > 0.06 {
				t.Errorf("after the seek, %.3fs", secs)
			}
			if hz, _ := tone(rest[:len(rest)/2/2*2], 2, c.rate); math.Abs(hz-440) > 15 {
				t.Errorf("after the seek, %.1fHz", hz)
			}
			// As it downloads: a chunk at a time.
			b := NewBuffer()
			go func() {
				for i := 0; i < len(data); i += 700 {
					b.Write(data[i:min(i+700, len(data))])
					time.Sleep(time.Millisecond)
				}
				b.Finish(nil)
			}()
			s2, err := Open(b)
			if err != nil {
				t.Fatalf("open, downloading: %v", err)
			}
			if got := decodeAll(t, s2); math.Abs(float64(len(got)-len(pcm))) > float64(c.rate)/50 {
				t.Errorf("downloading, %d samples (%d whole)", len(got), len(pcm))
			}
		})
	}
}

func TestCanPlay(t *testing.T) {
	for mime, want := range map[string]string{
		"audio/mpeg": "probably", "audio/mp4": "maybe", `audio/mp4; codecs="mp4a.40.2"`: "probably",
		`audio/mp4; codecs="mp4a.40.5"`: "probably", `audio/mp4; codecs="mp4a.40.29"`: "probably", `audio/mp4; codecs="mp4a.40.1"`: "", `audio/ogg; codecs=opus`: "probably", `audio/ogg; codecs="vorbis"`: "probably", `audio/ogg; codecs="flac"`: "probably",
		"audio/ogg": "maybe", "audio/ogg;codecs=": "maybe", "audio/flac": "probably", "audio/wav": "maybe", `audio/wav; codecs="1"`: "probably",
		"video/mp4": "maybe", `video/mp4; codecs="avc1.42E01E, mp4a.40.2"`: "probably", `video/mp4; codecs="avc1.6E0028"`: "",
		`video/mp4; codecs="hvc1.1.6.L93.B0"`: "probably", `video/mp4; codecs="hev1.2.4.L120.B0"`: "probably", `video/mp4; codecs="hvc1.4.10.L93.B0"`: "", "audio/webm": "maybe", `audio/webm; codecs="opus"`: "probably", `video/webm; codecs="vp8, vorbis"`: "probably",
		`video/webm; codecs="vp09.00.10.08"`: "probably", `video/webm; codecs="vp09.02.10.10"`: "", `video/webm; codecs="av01.0.04M.08"`: "probably", `video/mp4; codecs="av01.0.08M.10"`: "probably", `video/webm; codecs="av01.3.04M.08"`: "", `video/webm; codecs="av01.0.04X.08"`: "",
		"audio/x-unknown": "", `audio/ogg; codecs="theora"`: "",
	} {
		if got := CanPlay(mime); got != want {
			t.Errorf("%s: %q, want %q", mime, got, want)
		}
	}
}

// HE-AAC (v1: SBR; v2: and Parametric Stereo), in ADTS and in MP4: at
// twice its core's rate (22.05kHz), stereo. (fdk-aac's files: with its
// delay at the start, and no edit list.)
func TestDecodeHEAAC(t *testing.T) {
	for _, file := range []string{"tone-he.aac", "tone-hev2.aac", "tone-he.m4a"} {
		data, err := os.ReadFile("testdata/" + file)
		if err != nil {
			t.Fatal(err)
		}
		s, err := Open(BufferOf(data))
		if err != nil {
			t.Fatalf("%s: open: %v", file, err)
		}
		if s.Rate() != 44100 || s.Channels() != 2 {
			t.Fatalf("%s: rate %d channels %d", file, s.Rate(), s.Channels())
		}
		pcm := decodeAll(t, s)
		secs := float64(len(pcm)/2) / 44100
		if secs < 0.5 || secs > 0.8 {
			t.Errorf("%s: decoded %.3fs", file, secs)
		}
		mid := pcm[len(pcm)/3/2*2 : len(pcm)*2/3/2*2]
		if hz, rms := tone(mid, 2, 44100); math.Abs(hz-440) > 10 || rms < 0.05 {
			t.Errorf("%s: tone %.1fHz rms %.3f", file, hz, rms)
		}
		if err := s.Seek(0.3); err != nil {
			t.Fatal(err)
		}
		rest := decodeAll(t, s)
		if got := float64(len(rest)/2) / 44100; math.Abs(got-(secs-0.3)) > 0.03 {
			t.Errorf("%s: after the seek, %.3fs (of %.3fs)", file, got, secs)
		}
	}
}

// A resource's tracks, and playing the one chosen: two sound tracks
// (440Hz, English; 880Hz, French), in MP4 and WebM.
func TestTracks(t *testing.T) {
	for _, file := range []string{"two-audio.mp4", "two-audio.webm"} {
		data, err := os.ReadFile("testdata/" + file)
		if err != nil {
			t.Fatal(err)
		}
		b := BufferOf(data)
		ts := Tracks(b)
		if len(ts) != 2 || ts[0].Video || ts[1].Video || ts[0].ID == ts[1].ID || ts[0].Language != "eng" || ts[1].Language != "fra" {
			t.Fatalf("%s: tracks %+v", file, ts)
		}
		if file == "two-audio.webm" && (ts[0].Label != "" || ts[1].Label != "Commentary") {
			t.Errorf("%s: labels %q %q", file, ts[0].Label, ts[1].Label)
		}
		for i, want := range []float64{440, 880} {
			s, err := OpenTrack(b, ts[i].ID)
			if err != nil {
				t.Fatalf("%s: track %s: %v", file, ts[i].ID, err)
			}
			pcm := decodeAll(t, s)
			ch := s.Channels()
			mid := pcm[len(pcm)/3/ch*ch : len(pcm)*2/3/ch*ch]
			if hz, _ := tone(mid, ch, s.Rate()); math.Abs(hz-want) > 10 {
				t.Errorf("%s: track %s plays %.1fHz, want %v", file, ts[i].ID, hz, want)
			}
		}
	}
	// (a resource without a container of tracks has one)
	data, _ := os.ReadFile("testdata/tone-he.aac")
	if ts := Tracks(BufferOf(data)); len(ts) != 1 || ts[0].Video {
		t.Errorf("ADTS: tracks %+v", ts)
	}
}
