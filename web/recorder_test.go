package web

import (
	"encoding/base64"
	"io"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/media"
)

// MediaRecorder records a camera and a microphone to a file that
// decodes: its pictures and its sound are theirs, it says how long it
// is, and pauses leave no gap; in pieces, it's the same file. (With
// ZP_REC_OUT, a directory, the files are left there.)
func TestMediaRecorder(t *testing.T) {
	perms := &testPerms{states: map[string]string{"camera": "granted", "microphone": "granted"}}
	z := capturePage(t, perms, FakeCaptureDevices(), "")
	eval(t, z, `
var wait = ms => new Promise(r => setTimeout(r, ms));
async function text(bs) { var u = new Uint8Array(await new Blob(bs).arrayBuffer()), s = ""; for (var i = 0; i < u.length; i += 5000) s += String.fromCharCode.apply(null, u.subarray(i, i + 5000)); return btoa(s); }
async function rec(name, s, opts, slice, during) {
  var r = new MediaRecorder(s, opts), bs = [], ev = [];
  for (let k of ["start", "pause", "resume", "error", "stop"]) r.addEventListener(k, e => ev.push(k));
  r.ondataavailable = e => { bs.push(e.data); if (ev[ev.length - 1] !== "data") ev.push("data"); };
  var done = new Promise(q => r.addEventListener("stop", q));
  r.start(slice); await during(r); r.stop(); await done;
  out[name] = await text(bs); out[name + "Info"] = [r.mimeType, ev, bs.length > 1].join();
}
navigator.mediaDevices.getUserMedia({video: {width: 320, height: 240}, audio: true}).then(async s => {
  await wait(200);
  var v = new MediaStream(s.getVideoTracks()), a = new MediaStream(s.getAudioTracks());
  await Promise.all([
    rec("whole", s, {}, undefined, () => wait(1500)),
    rec("pieces", s, {mimeType: "video/webm;codecs=vp9"}, 200, () => wait(1200)),
    rec("sound", a, {mimeType: "audio/webm"}, undefined, async r => { await wait(500); r.pause(); await wait(900); r.resume(); await wait(500); }),
    rec("pcm", a, {mimeType: "audio/webm;codecs=pcm"}, undefined, () => wait(400)),
  ]);
  out.done = true;
}).catch(e => log.push("" + e.stack));`)
	for end := time.Now().Add(20 * time.Second); eval(t, z, `String(!!out.done || log.length > 0)`) != "true" && time.Now().Before(end); {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		time.Sleep(5 * time.Millisecond)
	}
	waitJS(t, z, `!!out.done`)
	for _, c := range []struct {
		name, info string
		video      bool
		least, dur float64
	}{
		{"whole", "video/webm;codecs=vp8,opus,start,data,stop,false", true, 1.4, 1.5},
		{"pieces", "video/webm;codecs=vp9,opus,start,data,stop,true", true, 1.1, 0},
		{"sound", "audio/webm;codecs=opus,start,pause,resume,data,stop,false", false, 0.9, 1},
		{"pcm", "audio/webm;codecs=pcm,start,data,stop,false", false, 0, 0},
	} {
		if got := eval(t, z, `out.`+c.name+`Info`); got != c.info {
			t.Errorf("%s: %s, want %s", c.name, got, c.info)
		}
		b, err := base64.StdEncoding.DecodeString(eval(t, z, `out.`+c.name))
		if err != nil || len(b) < 500 {
			t.Fatalf("%s: %d bytes, %v", c.name, len(b), err)
		}
		if d := os.Getenv("ZP_REC_OUT"); d != "" {
			os.WriteFile(filepath.Join(d, c.name+".webm"), b, 0o644)
		}
		if c.name == "pcm" {
			continue // (what plays it is others')
		}
		s, err := media.Open(media.BufferOf(b))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if d := s.Duration(); c.dur > 0 && (d < c.dur-0.1 || d > c.dur+0.5) {
			t.Errorf("%s says it's %.2fs long", c.name, d)
		}
		n, zero, last, sum := 0, 0, 0, 0.0
		for buf := make([]float32, 960); ; {
			m, err := s.Read(buf)
			for i := 0; i < m; i++ {
				// (a wave: from well below nothing to well above. The last
				// packet's padding is silence, faintly noisy)
				if x := buf[i]; x > 0.05 && last < 0 {
					zero, last = zero+1, 1
				} else if x < -0.05 {
					last = -1
				}
				sum += float64(buf[i]) * float64(buf[i])
			}
			n += m
			if err == io.EOF || err == nil && m == 0 {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		secs := float64(n) / 48000
		if hz, rms := float64(zero)/secs, math.Sqrt(sum/float64(n)); secs < c.least || secs > c.least+1 || hz < 420 || hz > 460 || rms < 0.14 || rms > 0.2 {
			t.Errorf("%s: %.2fs of sound at %.0f Hz, rms %.3f", c.name, secs, hz, rms)
		}
		if !c.video {
			continue
		}
		v, err := media.OpenVideo(media.BufferOf(b))
		if err != nil {
			t.Fatalf("%s's pictures: %v", c.name, err)
		}
		frames, at := 0, -1.0
		for {
			tm, w, h, px, err := v.Next()
			if err != nil {
				break
			}
			if frames++; w != 320 || h != 240 || tm < at {
				t.Fatalf("%s: a %d×%d picture at %v after %v", c.name, w, h, tm, at)
			}
			at = tm
			if o := (20*320 + 5) * 4; frames == 5 && (px[o] > 70 || px[o+1] < 110 || px[o+2] > 90) {
				t.Errorf("%s: its corner's %v", c.name, px[o:o+3])
			}
		}
		if frames < 12 || at < c.least-0.3 {
			t.Errorf("%s: %d pictures, the last at %.2f", c.name, frames, at)
		}
	}
}
