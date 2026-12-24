package web

import (
	"encoding/binary"
	"testing"
)

// An offline context renders an oscillator through a gain: its samples,
// its source's ended event, its state after; a param's argument errors.
func TestWebAudioOffline(t *testing.T) {
	z := scripted(t, onePage(`<script>
var out = "pending";
var c = new OfflineAudioContext(1, 1024, 8000);
var o = new OscillatorNode(c, {frequency: 1000});
var gn = c.createGain(); gn.gain.setValueAtTime(0.5, 0);
o.connect(gn).connect(c.destination);
o.start(); o.stop(0.05);
var ended = false; o.onended = function () { ended = true; };
var errs = [];
try { gn.gain.setValueAtTime(1, -1); } catch (e) { errs.push(e.name); }
try { gn.gain.exponentialRampToValueAtTime(0, 1); } catch (e) { errs.push(e.name); }
try { gn.connect(c.destination, 1); } catch (e) { errs.push(e.name); }
try { new AudioBuffer({length: 0, sampleRate: 8000}); } catch (e) { errs.push(e.name); }
c.startRendering().then(function (b) {
  var d = b.getChannelData(0);
  out = [b.length, b.sampleRate, d[2].toFixed(4), d[500], c.state, ended, errs.join()].join(" ");
}, function (e) { out = "error " + e; });
</script>`), "https://e.com/")
	waitJS(t, z, `out !== "pending"`)
	if got := eval(t, z, `out`); got != "1024 8000 0.5000 0 closed true RangeError,RangeError,IndexSizeError,NotSupportedError" {
		t.Errorf("got %s", got)
	}
}

// decodeAudioData decodes a WAV file, resampled to the context's rate.
func TestWebAudioDecode(t *testing.T) {
	// A 4000 Hz mono 16-bit WAV of 400 frames, all half scale.
	frames := 400
	wav := make([]byte, 44+2*frames)
	copy(wav, "RIFF")
	binary.LittleEndian.PutUint32(wav[4:], uint32(36+2*frames))
	copy(wav[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(wav[16:], 16)
	binary.LittleEndian.PutUint16(wav[20:], 1)
	binary.LittleEndian.PutUint16(wav[22:], 1)
	binary.LittleEndian.PutUint32(wav[24:], 4000)
	binary.LittleEndian.PutUint32(wav[28:], 8000)
	binary.LittleEndian.PutUint16(wav[32:], 2)
	binary.LittleEndian.PutUint16(wav[34:], 16)
	copy(wav[36:], "data")
	binary.LittleEndian.PutUint32(wav[40:], uint32(2*frames))
	for i := range frames {
		binary.LittleEndian.PutUint16(wav[44+2*i:], 16384)
	}
	s := &site{pages: map[string]string{
		"https://e.com/": `<script>
var out = "pending";
var c = new OfflineAudioContext(1, 128, 8000);
fetch("a.wav").then(function (r) { return r.arrayBuffer(); }).then(function (b) {
  return c.decodeAudioData(b).then(function (buf) {
    out = [buf.sampleRate, buf.length, buf.numberOfChannels, buf.getChannelData(0)[400].toFixed(3), b.byteLength].join(" ");
  });
}).catch(function (e) { out = "error " + e; });
var bad = "pending";
c.decodeAudioData(new ArrayBuffer(10)).catch(function (e) { bad = e.name; });
</script>`,
		"https://e.com/a.wav": string(wav),
	}}
	z := scripted(t, s, "https://e.com/")
	waitJS(t, z, `out !== "pending" && bad !== "pending"`)
	if got := eval(t, z, `out + " " + bad`); got != "8000 800 1 0.500 0 EncodingError" {
		t.Errorf("got %s", got)
	}
}

// A ScriptProcessorNode's handler makes its sound: offline, the render
// waits for it; playing, it's called as the sound goes on.
func TestScriptProcessor(t *testing.T) {
	z := scripted(t, onePage(`<script>
var out = "pending", live = 0, a = new AudioContext(), errs = [];
var c = new OfflineAudioContext(1, 1280, 8000), s = c.createScriptProcessor(256, 1, 1), at = [];
s.onaudioprocess = function (e) {
  at.push(e.playbackTime * 8000);
  var i = e.inputBuffer.getChannelData(0), o = e.outputBuffer.getChannelData(0);
  for (var k = 0; k < o.length; k++) o[k] = i[k] + at.length;
  if (at.length == 2) throw new Error("what's made is played all the same");
};
var k = c.createConstantSource(); k.offset.value = 0.5; k.start(); k.connect(s).connect(c.destination);
[[100], [0, 0, 0], [256, 33]].forEach(function (x) { try { c.createScriptProcessor(...x); } catch (e) { errs.push(e.name); } });
c.startRendering().then(function (b) {
  var d = b.getChannelData(0);
  out = [d[0], d[511], d[512], d[767], d[768], d[1024], at.join(), errs.join()].join(" ");
});
a.createScriptProcessor(256).connect(a.destination);
var p = a.createScriptProcessor(512, 0, 2); p.connect(a.destination); p.addEventListener("audioprocess", function (e) { live++; }); p = null;
</script>`), "https://e.com/")
	waitJS(t, z, `out !== "pending"`)
	if got := eval(t, z, `out`); got != "0 0 1.5 1.5 2.5 3.5 384,640,896,1152,1408 IndexSizeError,IndexSizeError,IndexSizeError" {
		t.Errorf("got %s", got)
	}
	z.SetAutoplay(AutoplayAllowed)
	eval(t, z, `a.resume(); 0`)
	waitJS(t, z, `live > 5`)
	eval(t, z, `a.close(); 0`)
}

// An AudioWorklet's processors make sound in a scope of their own: their
// params, options and messages; what one throws; a module that isn't there.
func TestAudioWorklet(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<script>
var log = [], out = "pending", said = [], errs = [], live = 0, a = new AudioContext();
var c = new OfflineAudioContext(2, 1024, 8000);
(async function () {
  try { new AudioWorkletNode(c, "amp"); } catch (e) { errs.push(e.name); }
  await c.audioWorklet.addModule("none.js").catch(function (e) { errs.push(e.name); });
  await c.audioWorklet.addModule("p.js");
  try { new AudioWorkletNode(c, "nope"); } catch (e) { errs.push(e.name); }
  var n = new AudioWorkletNode(c, "amp", { processorOptions: { add: 1 }, parameterData: { gain: 3 }, outputChannelCount: [2] });
  n.port.onmessage = function (e) { said.push(e.data); };
  n.parameters.get("gain").setValueAtTime(5, 512 / 8000);
  var k = c.createConstantSource(); k.start(); k.connect(n).connect(c.destination);
  var bad = new AudioWorkletNode(c, "bad"); bad.connect(c.destination);
  var threw = new Promise(function (r) { bad.onprocessorerror = function (e) { r(e.message); }; });
  var b = await c.startRendering(), l = b.getChannelData(0), r = b.getChannelData(1);
  errs.push(await threw);
  out = [l[0], r[0], l[511], l[512], r[1023], errs.join(), Object.prototype.toString.call(n.parameters), n.parameters.size].join(" ");
  // (as Ebitengine's oto plays: samples asked for by message)
  await a.audioWorklet.addModule("p.js");
  var f = new AudioWorkletNode(a, "feed");
  f.port.onmessage = function () { live++; f.port.postMessage(new Float32Array(256)); };
  f.connect(a.destination);
})().catch(function (e) { out = "error " + e; });
</script>`,
		"https://e.com/p.js": `
registerProcessor("amp", class extends AudioWorkletProcessor {
  static get parameterDescriptors() { return [{ name: "gain", defaultValue: 1 }]; }
  constructor(o) { super(); this.add = o.processorOptions.add; this.port.postMessage([sampleRate, currentFrame, typeof setTimeout, typeof self, typeof document].join()); }
  process(inputs, outputs, params) {
    var g = params.gain;
    outputs[0].forEach((o, c) => { for (var i = 0; i < o.length; i++) o[i] = inputs[0][0][i] * (g.length > 1 ? g[i] : g[0]) + this.add * c; });
    return true;
  }
});
registerProcessor("bad", class extends AudioWorkletProcessor { process() { throw new Error("boom"); } });
registerProcessor("feed", class extends AudioWorkletProcessor {
  constructor() { super(); this.left = 0; this.port.onmessage = e => { this.left += e.data.length; this.asked = false; }; }
  process(i, o) { if (this.left < 128) { if (!this.asked) { this.asked = true; this.port.postMessage(null); } } else this.left -= 128; return true; }
});`,
	}}
	z := scripted(t, s, "https://e.com/")
	waitJS(t, z, `out !== "pending" && said.length > 0`)
	if got, want := eval(t, z, `out + " | " + said`), "3 4 3 5 6 InvalidStateError,AbortError,InvalidStateError,Uncaught Error: boom [object AudioParamMap] 1 | 8000,0,undefined,undefined,undefined"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	z.SetAutoplay(AutoplayAllowed)
	eval(t, z, `a.resume(); 0`)
	waitJS(t, z, `live > 5`)
	eval(t, z, `a.close(); 0`)
}
