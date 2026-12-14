package web

import (
	"os"
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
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
		`"loadstart,error",4,3,"probably","probably","",1,"0.5"]`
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
