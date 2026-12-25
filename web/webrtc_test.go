package web

import (
	"testing"
)

func rtcPage(t *testing.T, page string) *Zero {
	t.Helper()
	return scripted(t, onePage(`<!doctype html><script>var log = [], out = {};</script>`+page), "https://e.com/",
		func(o *ZeroOptions) { o.RTCLoopbackOnly = true })
}

// Two connections in a page connect (over loopback), and a data channel
// carries text and bytes both ways, its states and events as they
// should be; closing it closes the other end.
func TestRTCDataChannel(t *testing.T) {
	z := rtcPage(t, "")
	eval(t, z, `var a = new RTCPeerConnection(), b = new RTCPeerConnection();
a.onicecandidate = function (e) { if (e.candidate) b.addIceCandidate(e.candidate); };
b.onicecandidate = function (e) { if (e.candidate) a.addIceCandidate(e.candidate); };
var states = [];
a.onsignalingstatechange = function () { states.push("a:" + a.signalingState); };
b.onsignalingstatechange = function () { states.push("b:" + b.signalingState); };
a.onconnectionstatechange = function () { if (a.connectionState === "connected") log.push("a connected"); };
var ca = a.createDataChannel("chat", {protocol: "p"}), cb;
out.first = [ca.label, ca.protocol, ca.readyState, ca.id, ca.ordered, ca.binaryType, ca.negotiated].join();
a.onnegotiationneeded = async function () {
  log.push("negotiationneeded");
  await a.setLocalDescription();
  await b.setRemoteDescription(a.localDescription);
  await b.setLocalDescription();
  await a.setRemoteDescription(b.localDescription);
  out.negotiated = [a.signalingState, b.signalingState, !!a.sctp, a.sctp && a.sctp.maxMessageSize > 0, a.canTrickleIceCandidates].join();
};
b.ondatachannel = function (e) {
  cb = e.channel;
  out.remote = [cb.label, cb.protocol, cb.readyState, typeof cb.id].join();
  cb.onmessage = function (m) {
    if (typeof m.data === "string") cb.send("echo " + m.data);
    else { var u = new Uint8Array(m.data); cb.send(new Uint8Array([u[0] + 1, u[1] + 1])); }
  };
};
ca.onopen = function () {
  out.opened = [ca.readyState, typeof ca.id].join();
  ca.send("hi"); ca.send(new Uint8Array([1, 2]));
  out.buffered = ca.bufferedAmount;
};
var got = [];
ca.onmessage = function (m) {
  got.push(typeof m.data === "string" ? m.data : Array.from(new Uint8Array(m.data)).join("+"));
  if (got.length === 2) {
    var n = 0, both = function () { if (++n === 2) out.closed = [ca.readyState, cb.readyState].join(); };
    cb.onclose = ca.onclose = both;
    ca.close(); out.closing = ca.readyState;
  }
};`)
	waitJS(t, z, `!!out.closed`)
	for _, c := range []struct{ expr, want string }{
		{`out.first`, "chat,p,connecting,,true,arraybuffer,false"},
		{`log.join()`, "negotiationneeded,a connected"},
		{`out.negotiated`, "stable,stable,true,true,true"},
		{`states.join()`, "a:have-local-offer,b:have-remote-offer,b:stable,a:stable"},
		{`out.remote`, "chat,p,open,number"},
		{`out.opened`, "open,number"},
		{`out.buffered`, "4"},
		{`got.join()`, "echo hi,2+3"},
		{`out.closing`, "closing"},
		{`out.closed`, "closed,closed"},
		{`ca.bufferedAmount`, "0"},
	} {
		if got := eval(t, z, c.expr); got != c.want {
			t.Errorf("%s = %q, want %q", c.expr, got, c.want)
		}
	}
	eval(t, z, `a.close(); b.close(); out.after = [a.signalingState, a.connectionState, a.iceConnectionState].join()`)
	if got := eval(t, z, `out.after`); got != "closed,closed,closed" {
		t.Errorf("closed: %s", got)
	}
}

// The fake camera and microphone, sent from one connection to another
// (over loopback): the other has a track event for each, with the
// sender's stream; its tracks unmute as media comes, and its video
// plays the camera's picture (VP8 there and back: near enough).
func TestRTCMedia(t *testing.T) {
	perms := &testPerms{states: map[string]string{}, answer: true}
	z := scripted(t, onePage(`<!doctype html><body style="margin:0"><video id=v muted></video><script>var log = [], out = {};</script>`), "https://e.com/",
		func(o *ZeroOptions) {
			o.Capture, o.Permissions, o.Autoplay, o.RTCLoopbackOnly = FakeCaptureDevices(), perms, true, true
		})
	eval(t, z, `var a = new RTCPeerConnection(), b = new RTCPeerConnection();
a.onicecandidate = function (e) { if (e.candidate) b.addIceCandidate(e.candidate); };
b.onicecandidate = function (e) { if (e.candidate) a.addIceCandidate(e.candidate); };
var tracks = [];
b.ontrack = function (e) {
  tracks.push(e.track);
  log.push("track " + [e.track.kind, e.track.muted, e.streams.length, e.streams[0] && e.streams[0].id === out.stream.id, e.transceiver.receiver === e.receiver, e.transceiver.direction].join(":"));
  e.track.onunmute = function () { log.push("unmute " + e.track.kind); };
  if (e.track.kind === "video") { v.srcObject = e.streams[0]; v.play(); }
};
navigator.mediaDevices.getUserMedia({video: {width: 320, height: 240}, audio: true}).then(async function (s) {
  out.stream = s;
  s.getTracks().forEach(function (t) { a.addTrack(t, s); });
  out.before = a.getTransceivers().map(function (t) { return [t.mid, t.direction, t.currentDirection, t.sender.track.kind, t.receiver.track.muted].join(":"); }).join();
  await a.setLocalDescription();
  await b.setRemoteDescription(a.localDescription);
  await b.setLocalDescription();
  await a.setRemoteDescription(b.localDescription);
  out.after = a.getTransceivers().map(function (t) { return [typeof t.mid, t.direction, t.currentDirection].join(":"); }).join() + " " +
    b.getTransceivers().map(function (t) { return [t.direction, t.currentDirection].join(":"); }).join();
}).catch(function (e) { log.push("" + e); });`)
	waitJS(t, z, `log.filter(function (l) { return l.indexOf("unmute") === 0; }).length === 2 && v.videoWidth > 0`)
	for _, c := range []struct{ expr, want string }{
		{`out.before`, ":sendrecv::audio:true,:sendrecv::video:true"},
		{`out.after`, "string:sendrecv:sendonly,string:sendrecv:sendonly recvonly:recvonly,recvonly:recvonly"},
		{`log.slice(0, 2).join()`, "track audio:true:1:true:true:recvonly,track video:true:1:true:true:recvonly"},
		{`[v.videoWidth, v.videoHeight].join()`, "320,240"},
	} {
		if got := eval(t, z, c.expr); got != c.want {
			t.Errorf("%s = %s, want %s", c.expr, got, c.want)
		}
	}
	// (the middle's the camera's red square)
	waitJS(t, z, `(function () { var c = document.createElement("canvas"); c.width = 320; c.height = 240; var x = c.getContext("2d"); x.drawImage(v, 0, 0); var d = x.getImageData(160, 120, 1, 1).data; out.px = Array.from(d.slice(0, 3)).join(); return d[0] > 180 && d[1] < 60 && d[2] < 60; })()`)
	// the sender's track stopped: the receiver's mutes; closing ends it
	eval(t, z, `out.stream.getVideoTracks()[0].stop(); a.close(); b.close(); out.ended = tracks.map(function (t) { return t.readyState; }).join();`)
	if got := eval(t, z, `out.ended`); got != "ended,ended" {
		t.Errorf("closed: %s", got)
	}
}

// Rollback (which pion hasn't: see pionRollback): a local offer rolled
// back is stable again, and glare (an offer while one's out) rolls the
// local one back and answers; the connection still connects.
func TestRTCRollback(t *testing.T) {
	z := rtcPage(t, "")
	eval(t, z, `var a = new RTCPeerConnection(), b = new RTCPeerConnection();
a.onicecandidate = function (e) { if (e.candidate) b.addIceCandidate(e.candidate); };
b.onicecandidate = function (e) { if (e.candidate) a.addIceCandidate(e.candidate); };
(async function () {
  a.addTransceiver("audio");
  await a.setLocalDescription();
  await a.setLocalDescription({type: "rollback"});
  out.rolled = [a.signalingState, a.pendingLocalDescription, a.getTransceivers().length, a.getTransceivers()[0].mid].join();
  // (glare: both offer; b takes a's, rolling its own back)
  var ca = a.createDataChannel("x");
  b.addTransceiver("video");
  await a.setLocalDescription();
  await b.setLocalDescription();
  await b.setRemoteDescription(a.localDescription);
  out.glare = [b.signalingState, b.getTransceivers().length].join();
  await b.setLocalDescription();
  await a.setRemoteDescription(b.localDescription);
  ca.onopen = function () { out.open = [a.signalingState, b.signalingState, a.connectionState].join(); };
})().catch(function (e) { log.push("" + e); });`)
	waitJS(t, z, `!!out.open || log.length > 0`)
	for _, c := range []struct{ expr, want string }{
		{`log.join()`, ""},
		{`out.rolled`, "stable,,1,"},
		{`out.glare`, "have-remote-offer,2"},
		{`out.open`, "stable,stable,connected"},
	} {
		if got := eval(t, z, c.expr); got != c.want {
			t.Errorf("%s = %s, want %s", c.expr, got, c.want)
		}
	}
}

// NoWebRTC leaves it out, of frames too.
func TestNoWebRTC(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><iframe id=f srcdoc="x"></iframe>`), "https://e.com/", func(o *ZeroOptions) { o.NoWebRTC = true })
	for _, g := range []string{"window", "f.contentWindow"} {
		if v := eval(t, z, `[typeof `+g+`.RTCPeerConnection, typeof `+g+`.RTCDataChannel, typeof `+g+`.fetch].join()`); v != "undefined,undefined,function" {
			t.Errorf("%s: %s", g, v)
		}
	}
}
