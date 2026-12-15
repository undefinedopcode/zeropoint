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
