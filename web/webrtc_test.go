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
