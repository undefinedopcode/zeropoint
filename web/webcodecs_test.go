package web

import "testing"

// TestVideoFrame: a VideoFrame made from RGBA pixels draws on a canvas
// and copies out; one made from I420 converts to RGBA; AudioData
// converts its samples; and the decoders say what they support.
func TestVideoFrame(t *testing.T) {
	z := scripted(t, onePage(`<canvas id=c width=4 height=2></canvas><script>
var out = {}, log = {join: function () { return JSON.stringify(out); }};
try {
var data = new Uint8Array(4*2*4); for (var i = 0; i < data.length; i++) data[i] = i * 7;
var f = new VideoFrame(data, {format: "RGBA", codedWidth: 4, codedHeight: 2, timestamp: 1234});
out.meta = [f.format, f.codedWidth, f.displayWidth, f.timestamp, f.allocationSize()].join(" ");
var cx = document.getElementById("c").getContext("2d");
cx.drawImage(f, 0, 0);
out.drawn = Array.from(cx.getImageData(1, 0, 1, 1).data).join("/");
var dst = new Uint8Array(f.allocationSize());
f.copyTo(dst).then(function (l) { out.copied = JSON.stringify(l) + " " + dst[5]; });
var y = new Uint8Array(4*2 + 2*2*1); y.fill(128); for (var i = 0; i < 8; i++) y[i] = 235;
var f2 = new VideoFrame(y, {format: "I420", codedWidth: 4, codedHeight: 2, timestamp: 0});
var rgba = new Uint8Array(f2.allocationSize({format: "RGBA"}));
f2.copyTo(rgba, {format: "RGBA"}).then(function () { out.rgba = rgba.slice(0, 4).join("/"); });
var c2 = f2.clone(); f2.close(); out.closed = f2.format + " " + c2.format;
var a = new AudioData({format: "s16", sampleRate: 8000, numberOfFrames: 2, numberOfChannels: 2, timestamp: 5, data: new Int16Array([16384, -16384, 0, 32767])});
var p = new Float32Array(2); a.copyTo(p, {planeIndex: 1, format: "f32-planar"}); out.audio = p.join("/") + " " + a.duration;
VideoDecoder.isConfigSupported({codec: "vp8"}).then(function (r) { out.vp8 = r.supported; });
VideoDecoder.isConfigSupported({codec: "hev1.1.6.L93.B0"}).then(function (r) { out.hevc = r.supported; });
} catch (e) { out.error = e + " " + e.stack; }
</script>`), "https://e.com/")
	waitJS(t, z, `!!(out.error || out.copied && out.rgba && out.vp8 !== undefined && out.hevc !== undefined)`)
	for k, want := range map[string]string{
		"meta":   "RGBA 4 4 1234 32",
		"drawn":  "26/36/42/49", // (through premultiplied alpha)
		"copied": `[{"offset":0,"stride":16}] 35`,
		"rgba":   "255/255/255/255",
		"closed": "null I420",
		"audio":  "-0.5/1 250",
		"vp8":    "true",
		"hevc":   "false",
		"error":  "undefined",
	} {
		if got := eval(t, z, `String(out.`+k+`)`); got != want {
			t.Errorf("%s: %q, want %q", k, got, want)
		}
	}
}

// TestCodecRoundTrip: frames drawn on an OffscreenCanvas, encoded to VP9
// in two temporal layers and decoded back; and a tone encoded to Opus
// (from 44.1 kHz) and decoded back.
func TestCodecRoundTrip(t *testing.T) {
	z := scripted(t, onePage(`<script>
var out = {}, log = {join: function () { return JSON.stringify(out); }};
try {
var chunks = [], frames = [], layers = [];
var d = new VideoDecoder({output: function (f) { frames.push(f.codedWidth + "x" + f.codedHeight + "@" + f.timestamp + ":" + f.colorSpace.matrix); f.close(); },
  error: function (e) { out.error = "decode: " + e; }});
var e = new VideoEncoder({output: function (c, m) {
    chunks.push(c.type);
    layers.push(m.svc.temporalLayerId);
    if (m.decoderConfig) { out.config = m.decoderConfig.codec + " " + m.decoderConfig.codedWidth + "x" + m.decoderConfig.codedHeight + " " + m.decoderConfig.colorSpace.matrix; d.configure(m.decoderConfig); }
    d.decode(c);
  }, error: function (x) { out.error = "encode: " + x; }});
e.configure({codec: "vp09.00.10.08", width: 64, height: 48, bitrate: 200000, scalabilityMode: "L1T2"});
var cnv = new OffscreenCanvas(64, 48), cx = cnv.getContext("2d");
out.canvas = cx.canvas === cnv;
for (var k = 0; k < 4; k++) {
  cx.fillStyle = k % 2 ? "#f00" : "#00f"; cx.fillRect(0, 0, 64, 48);
  var f = new VideoFrame(cnv, {timestamp: k * 1000, duration: 1000});
  e.encode(f, {keyFrame: k == 0});
  f.close();
}
e.flush().then(function () { return d.flush(); }).then(function () {
  out.video = chunks.join(",") + " layers " + layers.join(",") + " decoded " + frames.join(",");
});
var packets = [], decoded = 0, format;
var ad = new AudioDecoder({output: function (a) { decoded += a.numberOfFrames; format = a.format + " " + a.sampleRate; a.close(); }, error: function (x) { out.error = "adecode: " + x; }});
var ae = new AudioEncoder({output: function (c, m) {
    packets.push(c.timestamp + "+" + c.duration);
    if (m.decoderConfig) { out.head = String.fromCharCode.apply(null, new Uint8Array(m.decoderConfig.description).slice(0, 8)); ad.configure(m.decoderConfig); }
    ad.decode(c);
  }, error: function (x) { out.error = "aencode: " + x; }});
ae.configure({codec: "opus", sampleRate: 44100, numberOfChannels: 2});
var s = new Float32Array(4410 * 2); for (var i = 0; i < s.length; i++) s[i] = Math.sin(i / 10) * 0.5;
var a = new AudioData({format: "f32-planar", sampleRate: 44100, numberOfFrames: 4410, numberOfChannels: 2, timestamp: 500, data: s});
ae.encode(a);
a.close();
ae.flush().then(function () { return ad.flush(); }).then(function () { out.audio = packets.join(",") + " decoded " + decoded + " " + format; });
} catch (x) { out.error = x + " " + x.stack; }
</script>`), "https://e.com/")
	waitJS(t, z, `!!(out.error || out.video && out.audio)`)
	for k, want := range map[string]string{
		"error":  "undefined",
		"canvas": "true",
		"config": "vp09.00.10.08 64x48 bt709",
		"video":  "key,delta,delta,delta layers 0,1,0,1 decoded 64x48@0:bt709,64x48@1000:bt709,64x48@2000:bt709,64x48@3000:bt709",
		"head":   "OpusHead",
		"audio":  "500+20000,20500+20000,40500+20000,60500+20000,80500+20000 decoded 4800 f32 48000",
	} {
		if got := eval(t, z, `String(out.`+k+`)`); got != want {
			t.Errorf("%s: %q, want %q", k, got, want)
		}
	}
}
