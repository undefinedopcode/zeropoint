package web

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
)

// <audio> plays what the engine decodes: its events in order, its
// duration, play() only with the user's interaction (or muted), the
// time passing to the end, seeking, <source> fallbacks, and an error for
// what it can't play. (No audio output: the engine's silent clock.)
func TestAudioElement(t *testing.T) {
	mp3, err := os.ReadFile("internal/media/testdata/tone.mp3")
	if err != nil {
		t.Fatal(err)
	}
	ogg, _ := os.ReadFile("internal/media/testdata/tone.opus")
	s := &site{pages: map[string]string{
		"https://m.test/": `<!doctype html><body>
<audio id=a src="tone.mp3"></audio>
<audio id=b><source src="x.webm" type="video/webm"><source src="nope.mp3"><source src="tone.opus" type="audio/ogg; codecs=opus"></audio>
<audio id=c src="junk.mp3"></audio>
<script>
var log = {a: [], b: [], c: []};
["a", "b", "c"].forEach(function (id) {
  var el = document.getElementById(id);
  ["loadstart", "durationchange", "loadedmetadata", "loadeddata", "canplay", "canplaythrough", "play", "playing", "pause",
   "seeking", "seeked", "ended", "error", "emptied"].forEach(function (t) {
    el.addEventListener(t, function () { log[id].push(t); });
  });
});
var srcErrors = 0;
document.querySelectorAll("#b source").forEach(function (s) { s.addEventListener("error", function () { srcErrors++; }); });
</script>`,
		"https://m.test/tone.mp3":  string(mp3),
		"https://m.test/tone.opus": string(ogg),
		"https://m.test/junk.mp3":  "this is not audio",
	}}
	z := scripted(t, s, "https://m.test/")
	settle := func(d time.Duration) {
		for end := time.Now().Add(d); time.Now().Before(end); {
			z.Settle(testText, 800, 600, 20*time.Millisecond)
		}
	}
	waitJS(t, z, `document.getElementById("a").readyState === 4 && document.getElementById("b").readyState === 4 && log.c.indexOf("error") >= 0`)
	got := eval(t, z, `var a = document.getElementById("a"), b = document.getElementById("b"), c = document.getElementById("c");
var out = [log.a.join(","), a.duration.toFixed(1), a.networkState, a.paused, b.currentSrc.split("/").pop(), srcErrors, b.duration.toFixed(2),
  log.c.join(","), c.error && c.error.code, c.networkState,
  a.canPlayType("audio/mpeg"), a.canPlayType("audio/ogg; codecs=opus"), a.canPlayType("video/mp4"), a.seekable.length, a.seekable.end(0).toFixed(1)];
JSON.stringify(out)`)
	want := `["loadstart,durationchange,loadedmetadata,loadeddata,canplay,canplaythrough","0.5",1,true,"tone.opus",2,"0.50",` +
		`"loadstart,error",4,3,"probably","probably","maybe",1,"0.5"]`
	if got != want {
		t.Errorf("loaded:\n got %s\nwant %s", got, want)
	}
	// Without the user's interaction it doesn't play; muted it does.
	eval(t, z, `var r1 = "pending"; a.play().then(function () { r1 = "played"; }, function (e) { r1 = e.name; });
b.muted = true; var r2 = "pending"; b.play().then(function () { r2 = "played"; }, function (e) { r2 = e.name; });`)
	settle(100 * time.Millisecond)
	if got := eval(t, z, `[r1, r2, a.paused, b.paused, b.currentTime > 0].join(",")`); got != "NotAllowedError,played,true,false,true" {
		t.Errorf("autoplay: %s", got)
	}
	// Once the user has, it plays: to the end, then ended.
	z.userActivated()
	eval(t, z, `log.a = []; a.play();`)
	settle(250 * time.Millisecond)
	if got := eval(t, z, `[a.paused, a.currentTime > 0.1 && a.currentTime < 0.5, a.ended].join(",")`); got != "false,true,false" {
		t.Errorf("playing: %s (%s)", got, eval(t, z, `a.currentTime`))
	}
	waitJS(t, z, `a.ended`)
	if got := eval(t, z, `[log.a.join(","), a.paused, a.currentTime === a.duration].join(" ")`); got != "play,playing,pause,ended true true" {
		t.Errorf("ended: %s", got)
	}
	// A seek: seeking, then seeked at the time.
	eval(t, z, `log.a = []; a.currentTime = 0.2;`)
	waitJS(t, z, `log.a.indexOf("seeked") >= 0`)
	if got := eval(t, z, `[log.a.join(","), a.currentTime.toFixed(2), a.ended].join(" ")`); got != "seeking,seeked 0.20 false" {
		t.Errorf("seek: %s", got)
	}
	// load() again: emptied, and it loads afresh.
	eval(t, z, `log.a = []; a.load();`)
	waitJS(t, z, `log.a.indexOf("canplaythrough") >= 0`)
	if got := eval(t, z, `log.a.join(",")`); !strings.HasPrefix(got, "emptied,durationchange,loadstart,durationchange") {
		t.Errorf("reload: %s", got)
	}
}

// <audio controls> is a 300×54 bar (without controls, nothing); its play
// button plays and pauses, its track seeks, its mute button mutes, as
// the element's own methods would.
func TestAudioControls(t *testing.T) {
	mp3, err := os.ReadFile("internal/media/testdata/tone.mp3")
	if err != nil {
		t.Fatal(err)
	}
	s := &site{pages: map[string]string{
		"https://m.test/": `<!doctype html><body style="margin:0"><audio id=a controls src="tone.mp3"></audio><audio id=b src="tone.mp3">fallback</audio>
<script>var log = []; ["play", "pause", "seeked", "volumechange"].forEach(function (t) { a.addEventListener(t, function () { log.push(t); }); });</script>`,
		"https://m.test/tone.mp3": string(mp3),
	}}
	z := scripted(t, s, "https://m.test/")
	waitJS(t, z, `a.readyState === 4`)
	z.Settle(testText, 800, 600, 50*time.Millisecond)
	if got := eval(t, z, `var r = a.getBoundingClientRect(), q = b.getBoundingClientRect(); [r.width, r.height, q.width, q.height].join()`); got != "300,54,0,0" {
		t.Fatalf("boxes: %s", got)
	}
	click := func(x, y float32) {
		now := time.Now()
		for _, a := range []zp.WebPointerAction{zp.WebMove, zp.WebPress, zp.WebRelease} {
			z.Pointer(zp.WebPointer{Action: a, Button: zp.ButtonLeft, X: x, Y: y, Time: now})
		}
		z.Settle(testText, 800, 600, 50*time.Millisecond)
	}
	click(24, 27) // the play button (a click: the user's interaction, so it may play)
	waitJS(t, z, `log.indexOf("play") >= 0`)
	if got := eval(t, z, `a.paused`); got != "false" {
		t.Errorf("after play: paused %s", got)
	}
	click(24, 27)
	waitJS(t, z, `log.indexOf("pause") >= 0`)
	click(286-20, 27) // mute
	waitJS(t, z, `log.indexOf("volumechange") >= 0`)
	if got := eval(t, z, `[a.paused, a.muted].join()`); got != "true,true" {
		t.Errorf("after pause and mute: %s", got)
	}
	// The track runs from after the time to before the mute button: its
	// middle is about half way through.
	b := mediaBarIn(300, 54, false)
	click(b.track[0]+b.track[2]/2, 27)
	waitJS(t, z, `log.indexOf("seeked") >= 0`)
	if got := eval(t, z, `Math.abs(a.currentTime - a.duration / 2) < 0.02`); got != "true" {
		t.Errorf("seek: at %s of %s", eval(t, z, `a.currentTime`), eval(t, z, `a.duration`))
	}
}

// A <video> plays WebM (VP8 with Opus; VP9 and AV1 without sound): its
// metadata and size (which lays it out), and its pictures, red for half
// a second, then blue, as it plays.
func TestVideoElement(t *testing.T) {
	for _, file := range []string{"clip-vp8.webm", "clip-vp9.webm", "clip-av1.webm"} {
		t.Run(file, func(t *testing.T) {
			clip, err := os.ReadFile("internal/media/testdata/" + file)
			if err != nil {
				t.Fatal(err)
			}
			s := &site{pages: map[string]string{
				"https://m.test/": `<!doctype html><body style="margin:0"><video id=v src="clip.webm" muted></video>
<script>var log = []; ["loadedmetadata", "resize", "play", "ended"].forEach(function (t) { v.addEventListener(t, function () { log.push(t); }); });</script>`,
				"https://m.test/clip.webm": string(clip),
			}}
			z := scripted(t, s, "https://m.test/")
			waitJS(t, z, `v.readyState === 4`)
			z.Settle(testText, 800, 600, 50*time.Millisecond)
			if got := eval(t, z, `var r = v.getBoundingClientRect(); [log.join(), v.videoWidth, v.videoHeight, r.width, r.height, v.canPlayType('video/webm; codecs="vp8, opus"')].join(" ")`); got != "resize,loadedmetadata 64 48 64 48 probably" {
				t.Errorf("loaded: %s", got)
			}
			n := z.cur.dom.ByID("v")
			color := func() string {
				img := zeroPaint{z}.Pixels(layout.VideoURL(n), 64, 48)
				if img == nil {
					return "none"
				}
				_, _, px := img.Pixels()
				c := px[(24*64+32)*4:]
				switch {
				case c[0] > 200 && c[2] < 60:
					return "red"
				case c[2] > 200 && c[0] < 60:
					return "blue"
				}
				return fmt.Sprint(c[:3])
			}
			waitUntil(t, func() bool { return color() == "red" })
			eval(t, z, `v.play()`)
			waitJS(t, z, `v.currentTime > 0.7`)
			if c := color(); c != "blue" {
				t.Errorf("at %s: %s", eval(t, z, `v.currentTime`), c)
			}
			waitJS(t, z, `v.ended`)
			// A seek back shows the picture there.
			eval(t, z, `v.currentTime = 0.2`)
			waitJS(t, z, `!v.seeking`)
			waitUntil(t, func() bool { return color() == "red" })
		})
	}
}

// waitUntil waits (up to a few seconds) for f.
func waitUntil(t *testing.T, f func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatal("never")
}

// TestMediaSource plays a WebM appended to a MediaSource in pieces: the
// MediaSource's and SourceBuffer's events and states, the element's
// buffered ranges, its pictures, its end.
func TestMediaSource(t *testing.T) {
	clip, err := os.ReadFile("internal/media/testdata/clip-vp8.webm")
	if err != nil {
		t.Fatal(err)
	}
	s := &site{pages: map[string]string{
		"https://m.test/": `<!doctype html><body style="margin:0"><video id=v muted></video>
<script>
var log = [], ms = new MediaSource(), sb;
function on(o, name, types) { types.forEach(function (t) { o.addEventListener(t, function () { log.push(name + ":" + t); }); }); }
on(v, "v", ["loadedmetadata", "loadeddata", "canplay", "durationchange", "ended", "error"]);
on(ms, "ms", ["sourceopen", "sourceended", "sourceclose"]);
log.push(MediaSource.isTypeSupported('video/webm; codecs="vp8, opus"'), MediaSource.isTypeSupported('video/mp4; codecs="avc1.42E01E"'), ms.readyState);
v.src = URL.createObjectURL(ms);
var done = false;
ms.addEventListener("sourceopen", function () {
  sb = ms.addSourceBuffer('video/webm; codecs="vp8, opus"');
  on(sb, "sb", ["updatestart", "update", "updateend", "error"]);
  on(ms.sourceBuffers, "list", ["addsourcebuffer"]);
  fetch("clip.webm").then(function (r) { return r.arrayBuffer(); }).then(function (b) {
    sb.appendBuffer(new Uint8Array(b, 0, 300));
    log.push("updating:" + sb.updating);
    sb.addEventListener("updateend", function next() {
      sb.removeEventListener("updateend", next);
      sb.appendBuffer(new Uint8Array(b, 300));
      sb.addEventListener("updateend", function () {
        log.push("buffered:" + sb.buffered.length + ":" + sb.buffered.start(0) + "-" + sb.buffered.end(0).toFixed(1));
        ms.endOfStream();
        log.push(ms.readyState, ms.duration.toFixed(1));
        done = true;
      }, { once: true });
    });
  });
});
</script>`,
		"https://m.test/clip.webm": string(clip),
	}}
	z := scripted(t, s, "https://m.test/")
	waitJS(t, z, `done && v.readyState === 4`)
	if got := eval(t, z, `log.join(" ")`); !strings.HasPrefix(got, "true true closed ms:sourceopen list:addsourcebuffer updating:true sb:updatestart sb:update sb:updateend sb:updatestart") ||
		!strings.Contains(got, "buffered:1:0-1.0 ended 1.0") || !strings.Contains(got, "v:loadedmetadata") {
		t.Errorf("log: %s", got)
	}
	if got := eval(t, z, `[v.duration.toFixed(1), v.buffered.length, v.buffered.end(0).toFixed(1), v.videoWidth, ms.activeSourceBuffers.length, v.seekable.end(0).toFixed(1)].join(" ")`); got != "1.0 1 1.0 64 1 1.0" {
		t.Errorf("element: %s", got)
	}
	// A canvas draws the picture showing (the first: red).
	if got := eval(t, z, `var c = document.createElement("canvas"); c.width = 64; c.height = 48; var x = c.getContext("2d"); x.drawImage(v, 0, 0); var d = x.getImageData(32, 24, 1, 1).data; d[0] > 200 && d[2] < 60`); got != "true" {
		t.Errorf("drawImage(video): %s", got)
	}
	eval(t, z, `v.play()`)
	waitJS(t, z, `v.ended`)
	// Loading something else closes it.
	eval(t, z, `v.removeAttribute("src"); v.load()`)
	waitJS(t, z, `ms.readyState === "closed" && log.indexOf("ms:sourceclose") >= 0`)
	if got := eval(t, z, `[ms.sourceBuffers.length, isNaN(ms.duration)].join(" ")`); got != "0 true" {
		t.Errorf("closed: %s", got)
	}
}

// A resource's sound tracks (two: 440Hz, English; 880Hz, French, its
// label "Commentary") are the element's audioTracks, the first enabled;
// the one enabled is the one heard (Web Audio's analyser hears it), and
// with none enabled, nothing is. load() forgets them.
func TestMediaTracks(t *testing.T) {
	webm, err := os.ReadFile("internal/media/testdata/two-audio.webm")
	if err != nil {
		t.Fatal(err)
	}
	s := &site{pages: map[string]string{
		"https://m.test/": `<!doctype html><body><audio id=a src="two.webm"></audio>
<script>
var log = [];
["addtrack", "removetrack", "change"].forEach(function (t) { a.audioTracks.addEventListener(t, function (e) { log.push(t + (e.track ? ":" + e.track.language : "")); }); });
a.addEventListener("loadedmetadata", function () { log.push("meta:" + a.audioTracks.length); });
var ac, an;
function start() {
  ac = new AudioContext(); an = ac.createAnalyser(); an.fftSize = 2048;
  ac.createMediaElementSource(a).connect(an);
  return Promise.all([ac.resume(), a.play()]);
}
function peak() {
  var f = new Float32Array(an.frequencyBinCount);
  an.getFloatFrequencyData(f);
  var best = 0;
  for (var i = 1; i < f.length; i++) if (f[i] > f[best]) best = i;
  return f[best] > -50 ? Math.round(best * ac.sampleRate / an.fftSize) : 0;
}
</script>`,
		"https://m.test/two.webm": string(webm),
	}}
	z := scripted(t, s, "https://m.test/")
	waitJS(t, z, `a.readyState === 4 && log.length >= 3`)
	got := eval(t, z, `var ts = a.audioTracks, t0 = ts[0], t1 = ts[1];
JSON.stringify([log, ts.length, a.videoTracks.length, a.videoTracks.selectedIndex, [t0.id, t0.kind, t0.label, t0.language, t0.enabled],
  [t1.id, t1.kind, t1.label, t1.language, t1.enabled], ts.getTrackById(t1.id) === t1, ts.getTrackById("nope"),
  Object.prototype.toString.call(ts), t0 instanceof AudioTrack, t0.sourceBuffer])`)
	want := `[["meta:2","addtrack:eng","addtrack:fra"],2,0,-1,["1","main","","eng",true],["2","alternative","Commentary","fra",false],true,null,"[object AudioTrackList]",true,null]`
	if got != want {
		t.Errorf("tracks:\n got %s\nwant %s", got, want)
	}
	z.userActivated()
	eval(t, z, `log = []; start()`)
	near := func(hz int) string {
		return fmt.Sprintf(`(function () { var p = peak(); return p > %d && p < %d; })()`, hz-30, hz+30)
	}
	waitJS(t, z, near(440))
	// The other track: it's heard from where it's got to.
	eval(t, z, `var before = a.currentTime; t1.enabled = true; t0.enabled = false;`)
	waitJS(t, z, near(880))
	if got := eval(t, z, `a.currentTime >= before && a.currentTime < 2.5`); got != "true" {
		t.Errorf("after the switch, at %s (from %s)", eval(t, z, `a.currentTime`), eval(t, z, `before`))
	}
	// None: silence, as the time goes on.
	eval(t, z, `t1.enabled = false;`)
	waitJS(t, z, `peak() === 0`)
	waitJS(t, z, `log.length >= 3`)
	if got := eval(t, z, `[log.join(), a.paused].join(" ")`); got != "change,change,change false" {
		t.Errorf("changes: %s", got)
	}
	eval(t, z, `log = []; a.load();`)
	if got := eval(t, z, `a.audioTracks.length + " " + t0.enabled`); got != "0 false" {
		t.Errorf("after load(): %s", got)
	}
	waitJS(t, z, `log.length >= 2`)
	if got := eval(t, z, `log.slice(0, 2).join()`); got != "removetrack:eng,removetrack:fra" {
		t.Errorf("load(): %s", got)
	}
}

// A resource's video tracks (two: red, blue): the one selected is the
// one shown; selecting another unselects it; with none, no picture.
func TestMediaVideoTracks(t *testing.T) {
	webm, err := os.ReadFile("internal/media/testdata/two-video.webm")
	if err != nil {
		t.Fatal(err)
	}
	s := &site{pages: map[string]string{
		"https://m.test/": `<!doctype html><body style="margin:0"><video id=v src="two.webm" muted></video>
<script>var log = []; v.videoTracks.onchange = function () { log.push("change"); };</script>`,
		"https://m.test/two.webm": string(webm),
	}}
	z := scripted(t, s, "https://m.test/")
	waitJS(t, z, `v.readyState === 4`)
	if got := eval(t, z, `var vt = v.videoTracks; [vt.length, vt.selectedIndex, vt[0].selected, vt[1].selected, vt[0].kind, vt[1].kind, v.audioTracks.length].join()`); got != "2,0,true,false,main,alternative,0" {
		t.Errorf("tracks: %s", got)
	}
	n := z.cur.dom.ByID("v")
	color := func() string {
		img := zeroPaint{z}.Pixels(layout.VideoURL(n), 64, 48)
		if img == nil {
			return "none"
		}
		_, _, px := img.Pixels()
		c := px[(24*64+32)*4:]
		switch {
		case c[3] == 0:
			return "none"
		case c[0] > 200 && c[2] < 60:
			return "red"
		case c[2] > 200 && c[0] < 60:
			return "blue"
		}
		return fmt.Sprint(c[:4])
	}
	waitUntil(t, func() bool { return color() == "red" })
	eval(t, z, `vt[1].selected = true;`)
	if got := eval(t, z, `[vt.selectedIndex, vt[0].selected].join()`); got != "1,false" {
		t.Errorf("selected: %s", got)
	}
	waitUntil(t, func() bool { return color() == "blue" })
	eval(t, z, `vt[1].selected = false;`)
	waitUntil(t, func() bool { return color() == "none" })
	waitJS(t, z, `log.length >= 2`)
	if got := eval(t, z, `vt.selectedIndex + " " + log.join()`); got != "-1 change,change" {
		t.Errorf("none: %s", got)
	}
}

// A MediaSource's tracks: a SourceBuffer's two sound tracks are its
// audioTracks and the element's (the same objects); the one enabled is
// the one heard.
func TestMediaSourceTracks(t *testing.T) {
	webm, err := os.ReadFile("internal/media/testdata/two-audio.webm")
	if err != nil {
		t.Fatal(err)
	}
	s := &site{pages: map[string]string{
		"https://m.test/": `<!doctype html><body><audio id=a></audio>
<script>
var ms = new MediaSource(), sb, done = false, ac, an;
a.src = URL.createObjectURL(ms);
ms.addEventListener("sourceopen", function () {
  sb = ms.addSourceBuffer('audio/webm; codecs="opus"');
  fetch("two.webm").then(function (r) { return r.arrayBuffer(); }).then(function (b) {
    sb.appendBuffer(b);
    sb.addEventListener("updateend", function () { ms.endOfStream(); done = true; }, { once: true });
  });
});
function start() {
  ac = new AudioContext(); an = ac.createAnalyser(); an.fftSize = 2048;
  ac.createMediaElementSource(a).connect(an);
  return Promise.all([ac.resume(), a.play()]);
}
function peak() {
  var f = new Float32Array(an.frequencyBinCount);
  an.getFloatFrequencyData(f);
  var best = 0;
  for (var i = 1; i < f.length; i++) if (f[i] > f[best]) best = i;
  return f[best] > -50 ? Math.round(best * ac.sampleRate / an.fftSize) : 0;
}
</script>`,
		"https://m.test/two.webm": string(webm),
	}}
	z := scripted(t, s, "https://m.test/")
	waitJS(t, z, `done && a.readyState === 4`)
	if got := eval(t, z, `var ts = sb.audioTracks; [ts.length, a.audioTracks.length, a.audioTracks[1] === ts[1], ts[0].enabled, ts[1].enabled, ts[1].sourceBuffer === sb, ts[1].language, ms.activeSourceBuffers.length].join()`); got != "2,2,true,true,false,true,fra,1" {
		t.Errorf("tracks: %s", got)
	}
	z.userActivated()
	eval(t, z, `start()`)
	near := func(hz int) string {
		return fmt.Sprintf(`(function () { var p = peak(); return p > %d && p < %d; })()`, hz-30, hz+30)
	}
	waitJS(t, z, near(440))
	eval(t, z, `ts[1].enabled = true; ts[0].enabled = false;`)
	waitJS(t, z, near(880))
	eval(t, z, `ts[1].enabled = false;`)
	waitJS(t, z, `peak() === 0 && ms.activeSourceBuffers.length === 0`)
}
