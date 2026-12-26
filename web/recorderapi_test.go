package web

import "testing"

// MediaRecorder's types, bit rates, errors and order of events are
// Chrome's (recorded from Chrome 159).
func TestMediaRecorderAPI(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><canvas id=c></canvas><script>var log = [];
c.getContext("2d").fillRect(0, 0, 9, 9);
function t(f) { try { log.push(String(f())); } catch (e) { log.push(e.name + ": " + e.message); } }
var s = c.captureStream(), R = MediaRecorder;
["", "video/webm", "VIDEO/WEBM;codecs=VP8.0", "video/webm;codecs=vp09.00.10.08", "audio/webm;codecs=vp8", "video/webm;codecs=\"vp9,opus\"", "audio/ogg", "video/webm;foo=bar"].forEach(m => t(() => R.isTypeSupported(m)));
t(() => R(s)); t(() => new R({})); t(() => new R(s, {mimeType: "foo/bar"})); t(() => new R(new MediaStream).start());
t(() => new R(s, {mimeType: "audio/webm"}).start());
t(() => new R(s, {videoKeyFrameIntervalDuration: 1, videoKeyFrameIntervalCount: 1}));
t(() => new R(s).pause());
t(() => { var r = new R(s, {bitsPerSecond: 1000000}); return [r.videoBitsPerSecond, r.audioBitsPerSecond, r.audioBitrateMode, r.state, r.mimeType]; });
t(() => new BlobEvent("x"));
t(() => isNaN(new BlobEvent("x", {data: new Blob}).timecode));
var r = new R(s, {mimeType: "video/webm;codecs=vp9"}), ev = [];
["start", "dataavailable", "pause", "resume", "error", "stop"].forEach(k => r["on" + k] = e => ev.push(k + (e.data ? e.data.size > 0 : "") + " " + r.state));
r.onstop = () => { ev.push("stop " + r.mimeType + " " + r.audioBitsPerSecond); if (ev.over) return done(); ev.over = true;
  r.start(); s.addTrack(c.captureStream().getTracks()[0]); };
r.onerror = e => ev.push(e.error.name + ": " + e.error.message);
function done() { log.push(ev.join()); window.finished = true; }
r.start(); r.pause(); r.pause(); r.resume(); r.stop(); r.stop();
</script>`), "https://e.com/")
	waitJS(t, z, `!!window.finished`)
	want := `true
true
true
false
false
true
false
true
TypeError: Failed to construct 'MediaRecorder': Please use the 'new' operator, this DOM object constructor cannot be called as a function.
TypeError: Failed to construct 'MediaRecorder': parameter 1 is not of type 'MediaStream'.
NotSupportedError: Failed to construct 'MediaRecorder': Failed to initialize native MediaRecorder the type provided (foo/bar) is not supported.
NotSupportedError: Failed to execute 'start' on 'MediaRecorder': The MediaRecorder cannot start becausethere are no audio or video tracks available.
NotSupportedError: Failed to execute 'start' on 'MediaRecorder': There was an error starting the MediaRecorder.
NotSupportedError: Failed to construct 'MediaRecorder': Both videoKeyFrameIntervalDuration and videoKeyFrameIntervalCount can't be specified.
InvalidStateError: Failed to execute 'pause' on 'MediaRecorder': The MediaRecorder's state is 'inactive'.
900000,100000,variable,inactive,
TypeError: Failed to construct 'BlobEvent': 2 arguments required, but only 1 present.
true
start inactive,pause inactive,resume inactive,dataavailabletrue inactive,stop video/webm;codecs=vp9 0,start recording,InvalidModificationError: Tracks in MediaStream were added.,dataavailabletrue inactive,stop video/webm;codecs=vp9 0`
	if got := eval(t, z, `log.join("\n")`); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
