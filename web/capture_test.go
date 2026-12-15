package web

import (
	"os"
	"strings"
	"sync"
	"testing"
)

// testPerms are permissions as a test sets them: each name's state,
// and what a prompt answers.
type testPerms struct {
	mu     sync.Mutex
	states map[string]string
	answer bool
	asked  []string
}

func (p *testPerms) State(origin, name string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s, ok := p.states[name]; ok {
		return s
	}
	return "prompt"
}

func (p *testPerms) Request(origin string, names []string, answer func(bool)) {
	p.mu.Lock()
	p.asked = append(p.asked, origin+" "+strings.Join(names, ","))
	ok := p.answer
	if ok {
		for _, n := range names {
			p.states[n] = "granted"
		}
	}
	p.mu.Unlock()
	answer(ok)
}

func capturePage(t *testing.T, perms Permissions, devs CaptureDevices, page string) *Zero {
	t.Helper()
	return scripted(t, onePage(`<!doctype html><body style="margin:0"><video id=v muted></video><script>var log = [], out = {};</script>`+page), "https://e.com/",
		func(o *ZeroOptions) { o.Capture, o.Permissions, o.Autoplay = devs, perms, true })
}

// getUserMedia asks (once), opens the fake camera and microphone at
// the size asked for, and the stream plays in a <video>: its pictures
// the camera's, black while the track's disabled; the devices' labels
// show once it's allowed; a track stopped has ended.
func TestGetUserMedia(t *testing.T) {
	perms := &testPerms{states: map[string]string{}, answer: true}
	z := capturePage(t, perms, FakeCaptureDevices(), "")
	eval(t, z, `navigator.permissions.query({name: "camera"}).then(function (s) { out.before = s.state; });
navigator.mediaDevices.enumerateDevices().then(function (ds) { out.hidden = ds.map(function (d) { return d.kind + ":" + d.label + ":" + d.deviceId; }).join(); });
navigator.mediaDevices.getUserMedia({video: {width: 320, height: 240}, audio: true}).then(function (s) {
  out.stream = s;
  var vt = s.getVideoTracks()[0], at = s.getAudioTracks()[0], vs = vt.getSettings(), as = at.getSettings();
  out.got = [s.getTracks().length, vt.kind, vt.label, vt.readyState, vs.width, vs.height, vs.frameRate, vs.resizeMode, as.sampleRate, as.channelCount, at.label].join();
  return navigator.mediaDevices.enumerateDevices();
}).then(function (ds) {
  out.shown = ds.map(function (d) { return d.kind + ":" + d.label + ":" + (d.deviceId.length); }).join();
  v.srcObject = out.stream;
  return v.play();
}).then(function () { out.playing = true; }, function (e) { log.push("" + e); });`)
	waitJS(t, z, `!!out.playing && v.readyState === 4 && v.videoWidth > 0`)
	if got := eval(t, z, `[out.before, out.hidden].join(" ")`); got != "prompt audioinput::,videoinput::" {
		t.Errorf("before: %s", got)
	}
	if got := eval(t, z, `out.got`); got != "2,video,Fake Camera,live,320,240,30,crop-and-scale,48000,1,Fake Microphone" {
		t.Errorf("tracks: %s", got)
	}
	if got := eval(t, z, `out.shown`); got != "audioinput:Fake Microphone:64,videoinput:Fake Camera:64,audiooutput:Fake Speakers:64" {
		t.Errorf("devices: %s", got)
	}
	if len(perms.asked) != 1 || perms.asked[0] != "https://e.com camera,microphone" && perms.asked[0] != "https://e.com microphone,camera" {
		t.Errorf("asked %q", perms.asked)
	}
	if got := eval(t, z, `[v.videoWidth, v.videoHeight, v.duration, v.seekable.length, v.buffered.length].join()`); got != "320,240,Infinity,0,0" {
		t.Errorf("element: %s", got)
	}
	pixel := `(function () { var c = document.createElement("canvas"); c.width = 320; c.height = 240; var x = c.getContext("2d"); x.drawImage(v, 0, 0); return Array.from(x.getImageData(160, 120, 1, 1).data.slice(0, 3)).join(); })()`
	if got := eval(t, z, pixel); got != "220,20,20" {
		t.Errorf("middle of the picture: %s", got)
	}
	eval(t, z, `out.stream.getVideoTracks()[0].enabled = false`)
	waitJS(t, z, pixel+` === "0,0,0"`)
	eval(t, z, `out.stream.getVideoTracks()[0].enabled = true`)
	waitJS(t, z, pixel+` === "220,20,20"`)
	// a second track on the camera, smaller, is another size of the
	// same pictures; the camera stays open while one's left
	eval(t, z, `var c2 = out.stream.getVideoTracks()[0].clone(); c2.applyConstraints({width: 160, height: 120}).then(function () { out.applied = c2.getSettings().width + "x" + c2.getSettings().height; });`)
	waitJS(t, z, `out.applied === "160x120"`)
	if got := eval(t, z, `out.stream.getVideoTracks()[0].getSettings().width`); got != "320" {
		t.Errorf("the first track's width: %s", got)
	}
	eval(t, z, `out.stream.getTracks().forEach(function (t) { t.stop(); }); out.states = out.stream.getTracks().map(function (t) { return t.readyState; }).join() + " " + out.stream.active + " " + c2.readyState;`)
	if got := eval(t, z, `out.states`); got != "ended,ended false live" {
		t.Errorf("stopped: %s", got)
	}
	eval(t, z, `c2.stop()`)
	captureSources.Lock()
	open := len(captureSources.m)
	captureSources.Unlock()
	if open != 0 {
		t.Errorf("%d sources still open", open)
	}
}

// What can't be had: permission denied (NotAllowedError, without a
// prompt), no such device (NotFoundError), constraints nothing meets
// (OverconstrainedError naming one), nothing asked for (TypeError); no
// embedder's say: denied; an http page has no mediaDevices.
func TestGetUserMediaErrors(t *testing.T) {
	try := `function tryGUM(c, k) { navigator.mediaDevices.getUserMedia(c).then(function () { out[k] = "ok"; }, function (e) { out[k] = e.name + (e.constraint !== undefined ? ":" + e.constraint : ""); }); }`
	perms := &testPerms{states: map[string]string{"camera": "denied", "microphone": "granted"}}
	z := capturePage(t, perms, FakeCaptureDevices(), "<script>"+try+"</script>")
	eval(t, z, `tryGUM({video: true}, "denied"); tryGUM({audio: true}, "audio"); tryGUM({audio: {sampleRate: {exact: 8000}}}, "over"); tryGUM({}, "none");
navigator.mediaDevices.getUserMedia({audio: {echoCancellation: {exact: true}}}).catch(function (e) { out.ec = e.constraint; });`)
	waitJS(t, z, `!!(out.denied && out.audio && out.over && out.none && out.ec)`)
	if got := eval(t, z, `[out.denied, out.audio, out.over, out.none, out.ec].join()`); got != "NotAllowedError,ok,OverconstrainedError:sampleRate,TypeError,echoCancellation" {
		t.Errorf("got %s", got)
	}
	if len(perms.asked) != 0 {
		t.Errorf("asked %q", perms.asked)
	}

	z = capturePage(t, nil, FakeCaptureDevices(), "<script>"+try+"</script>")
	eval(t, z, `tryGUM({audio: true}, "a"); navigator.permissions.query({name: "microphone"}).then(function (s) { out.q = s.state; });`)
	waitJS(t, z, `!!(out.a && out.q)`)
	if got := eval(t, z, `out.a + " " + out.q`); got != "NotAllowedError denied" {
		t.Errorf("no permissions: %s", got)
	}

	z = scripted(t, &site{pages: map[string]string{"http://e.com/": `<script>var log = [];</script>`}}, "http://e.com/",
		func(o *ZeroOptions) { o.Capture, o.Permissions = FakeCaptureDevices(), perms })
	if got := eval(t, z, `typeof navigator.mediaDevices + " " + typeof MediaDevices + " " + typeof MediaStream`); got != "undefined undefined function" {
		t.Errorf("http: %s", got)
	}
}

// Web Audio takes a microphone's sound (MediaStreamAudioSourceNode:
// the fake one's 440 Hz tone, which an analyser hears), and makes a
// stream of a graph's (MediaStreamAudioDestinationNode), which another
// source node hears in turn.
func TestCaptureWebAudio(t *testing.T) {
	perms := &testPerms{states: map[string]string{"microphone": "granted"}}
	z := capturePage(t, perms, FakeCaptureDevices(), "")
	eval(t, z, `var ac = new AudioContext(), an = ac.createAnalyser();
an.fftSize = 2048;
navigator.mediaDevices.getUserMedia({audio: true}).then(function (s) {
  var src = ac.createMediaStreamSource(s);
  out.kind = src.mediaStream === s;
  var dest = ac.createMediaStreamDestination();
  src.connect(dest);
  out.dest = [dest.stream.getAudioTracks().length, dest.stream.getAudioTracks()[0].kind, dest.numberOfInputs, dest.numberOfOutputs, dest.channelCountMode].join();
  ac.createMediaStreamSource(dest.stream).connect(an);
  return ac.resume();
}).then(function () { out.running = true; }, function (e) { log.push("" + e); });
function peak() {
  var f = new Float32Array(an.frequencyBinCount);
  an.getFloatFrequencyData(f);
  var best = 0;
  for (var i = 1; i < f.length; i++) if (f[i] > f[best]) best = i;
  return Math.round(best * ac.sampleRate / an.fftSize) + ":" + (f[best] > -40);
}`)
	waitJS(t, z, `out.kind !== undefined`)
	waitJS(t, z, `!!out.running`)
	if got := eval(t, z, `out.kind + " " + out.dest`); got != "true 1,audio,1,0,explicit" {
		t.Errorf("nodes: %s", got)
	}
	// (the analyser's bin nearest 440 Hz: 23.4 Hz apart at 48 kHz)
	waitJS(t, z, `/^(422|445|446|421):true$/.test(peak())`)
}

// A canvas's stream (captureStream) plays its drawing, and what's drawn
// later; a frame rate of 0 takes pictures only when asked
// (requestFrame).
func TestCanvasCapture(t *testing.T) {
	z := capturePage(t, nil, nil, `<canvas id=c width=40 height=30></canvas>`)
	eval(t, z, `var x = c.getContext("2d"); x.fillStyle = "red"; x.fillRect(0, 0, 40, 30);
var s = c.captureStream(), tr = s.getVideoTracks()[0];
out.t = [tr instanceof CanvasCaptureMediaStreamTrack, tr.canvas === c, tr.kind, tr.readyState, tr.getSettings().width].join();
v.srcObject = s; v.play().then(function () { out.playing = true; });
function px() { var k = document.createElement("canvas"); k.width = 40; k.height = 30; var y = k.getContext("2d"); y.drawImage(v, 0, 0); return Array.from(y.getImageData(20, 15, 1, 1).data.slice(0, 3)).join(); }`)
	waitJS(t, z, `!!out.playing && v.videoWidth === 40`)
	if got := eval(t, z, `out.t`); got != "true,true,video,live,40" {
		t.Errorf("track: %s", got)
	}
	waitJS(t, z, `px() === "255,0,0"`)
	eval(t, z, `x.fillStyle = "blue"; x.fillRect(0, 0, 40, 30)`)
	waitJS(t, z, `px() === "0,0,255"`)
	// (rate 0: the picture it had till one's asked for)
	eval(t, z, `tr.stop(); var s2 = c.captureStream(0); v.srcObject = s2; v.play(); x.fillStyle = "lime"; x.fillRect(0, 0, 40, 30)`)
	waitJS(t, z, `v.readyState === 4 && px() === "0,0,255"`)
	eval(t, z, `s2.getVideoTracks()[0].requestFrame()`)
	waitJS(t, z, `px() === "0,255,0"`)
	if got := eval(t, z, `try { c.captureStream(-1); "no" } catch (e) { e.name }`); got != "NotSupportedError" {
		t.Errorf("rate -1: %s", got)
	}
}

// The machine's own devices (SystemCaptureDevices), through
// getUserMedia: only with ZP_REAL_CAPTURE=1, as it turns on a camera
// and a microphone (nothing's kept).
func TestRealCapture(t *testing.T) {
	if os.Getenv("ZP_REAL_CAPTURE") != "1" {
		t.Skip("ZP_REAL_CAPTURE=1 uses the machine's camera and microphone")
	}
	perms := &testPerms{states: map[string]string{"camera": "granted", "microphone": "granted"}}
	z := capturePage(t, perms, SystemCaptureDevices("zeropoint test"), "")
	eval(t, z, `var ac = new AudioContext(), an = ac.createAnalyser();
navigator.mediaDevices.getUserMedia({video: true, audio: true}).then(function (s) {
  out.s = s;
  out.got = s.getTracks().map(function (t) { var g = t.getSettings(); return t.kind + ":" + t.label + ":" + (g.width ? g.width + "x" + g.height + "@" + g.frameRate : g.sampleRate + "/" + g.channelCount); }).join(" | ");
  ac.createMediaStreamSource(s).connect(an);
  v.srcObject = s;
  return Promise.all([v.play(), ac.resume()]);
}).then(function () { return navigator.mediaDevices.enumerateDevices(); }).then(function (ds) {
  out.devs = ds.map(function (d) { return d.kind + ":" + d.label; }).join(" | ");
  out.playing = true;
}, function (e) { out.err = "" + e; });
function level() { var f = new Float32Array(an.fftSize); an.getFloatTimeDomainData(f); var m = 0; for (var i = 0; i < f.length; i++) m = Math.max(m, Math.abs(f[i])); return m; }
function mean() { var c = document.createElement("canvas"); c.width = 64; c.height = 36; var x = c.getContext("2d"); x.drawImage(v, 0, 0, 64, 36); var d = x.getImageData(0, 0, 64, 36).data, s = 0; for (var i = 0; i < d.length; i += 4) s += d[i] + d[i+1] + d[i+2]; return s / (d.length / 4 * 3); }`)
	waitJS(t, z, `!!(out.playing || out.err)`)
	if e := eval(t, z, `out.err || ""`); e != "" {
		t.Fatal(e)
	}
	t.Logf("tracks: %s", eval(t, z, `out.got`))
	t.Logf("devices: %s", eval(t, z, `out.devs`))
	waitJS(t, z, `v.videoWidth > 0 && mean() > 5`)
	waitJS(t, z, `level() > 0`)
	t.Logf("picture %sx%s, mean %s; sound peak %s", eval(t, z, `v.videoWidth`), eval(t, z, `v.videoHeight`), eval(t, z, `mean().toFixed(1)`), eval(t, z, `level().toFixed(4)`))
	eval(t, z, `out.s.getTracks().forEach(function (t) { t.stop(); })`)
	captureSources.Lock()
	open := len(captureSources.m)
	captureSources.Unlock()
	if open != 0 {
		t.Errorf("%d sources still open", open)
	}
}
