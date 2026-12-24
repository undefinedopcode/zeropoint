package web

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"testing"
)

// decoderPage has, as gif, a two-frame GIF (red, then blue; 30ms and
// 40ms), and, as jpg, a 16x8 red JPEG with a blue last quarter that's to
// be turned a quarter clockwise.
func decoderPage(t *testing.T) string {
	pal := color.Palette{color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}}
	g := &gif.GIF{Delay: []int{3, 4}}
	for i := range 2 {
		m := image.NewPaletted(image.Rect(0, 0, 4, 3), pal)
		for k := range m.Pix {
			m.Pix[k] = byte(i)
		}
		g.Image = append(g.Image, m)
	}
	var gb, jb bytes.Buffer
	if err := gif.EncodeAll(&gb, g); err != nil {
		t.Fatal(err)
	}
	m := image.NewRGBA(image.Rect(0, 0, 16, 8))
	for i := range 128 {
		m.SetRGBA(i%16, i/16, color.RGBA{255, 0, 0, 255})
		if i%16 >= 8 && i/16 >= 4 {
			m.SetRGBA(i%16, i/16, color.RGBA{0, 0, 255, 255})
		}
	}
	if err := jpeg.Encode(&jb, m, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	exif := "\xff\xe1\x00\x22Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00\x00\x00\x00\x00"
	jpg := append(append([]byte("\xff\xd8"), exif...), jb.Bytes()[2:]...)
	b64 := base64.StdEncoding.EncodeToString
	return `<!doctype html><style>#none { image-orientation: none }</style>
<img id=turned src="data:image/jpeg;base64,` + b64(jpg) + `"><img id=none src="data:image/jpeg;base64,` + b64(jpg) + `"><script>
var log = [], out = "";
function bytes(s) { return Uint8Array.from(atob(s), function (c) { return c.charCodeAt(0); }); }
var gif = bytes("` + b64(gb.Bytes()) + `"), jpg = bytes("` + b64(jpg) + `");
function at(img, x, y) {
  var c = new OffscreenCanvas(64, 64), g = c.getContext("2d");
  g.drawImage(img, 0, 0);
  var p = g.getImageData(x, y, 1, 1).data;
  return p[3] < 128 ? "-" : p[0] > 200 ? "red" : p[2] > 200 ? "blue" : Array.from(p).join();
}
function run(f) { out = ""; f().then(function (v) { out = String(v); }, function (e) { out = "" + e; }); }
</script>`
}

func runDecoder(t *testing.T, z *Zero, js, want string) {
	t.Helper()
	eval(t, z, "run(async function () { "+js+" })")
	waitFor(t, z, "out !== ''")
	if got := eval(t, z, "out"); got != want {
		t.Errorf("%s:\n got %s\nwant %s", js, got, want)
	}
}

func TestImageDecoder(t *testing.T) {
	z := scripted(t, onePage(decoderPage(t)), "https://e.com/")
	runDecoder(t, z, `
	var d = new ImageDecoder({ type: "image/gif", data: gif });
	await d.tracks.ready;
	var k = d.tracks.selectedTrack, a = await d.decode(), b = await d.decode({ frameIndex: 1 });
	var e = await d.decode({ frameIndex: 2 }).catch(function (e) { return e.name; });
	return [d.tracks.length, k.animated, k.frameCount, k.repetitionCount, a.complete, a.image.format, a.image.codedWidth, a.image.duration,
	  at(a.image, 0, 0), b.image.timestamp, b.image.duration, at(b.image, 3, 2), e, await ImageDecoder.isTypeSupported("image/webp")].join();`,
		"1,true,2,Infinity,true,BGRX,4,30000,red,30000,40000,blue,RangeError,true")
	// As it comes, one byte at a time: a decode waits for its frame.
	runDecoder(t, z, `
	var c, d = new ImageDecoder({ type: "image/gif", data: new ReadableStream({ start: function (x) { c = x; } }) });
	var p = d.decode({ frameIndex: 1 }), done = false;
	p.then(function () { done = true; });
	for (var i = 0; i < 58; i++) c.enqueue(gif.slice(i, i + 1));
	await d.tracks.ready;
	await new Promise(function (r) { setTimeout(r, 30); });
	var before = done;
	c.enqueue(gif.slice(i));
	var r = await p;
	var open = d.complete;
	c.close();
	await d.completed;
	return [before, at(r.image, 0, 0), open, d.complete].join();`, "false,blue,false,true")
	// Turned by its EXIF: the frame says how.
	runDecoder(t, z, `
	var f = (await new ImageDecoder({ type: "image/jpeg", data: jpg }).decode()).image;
	var g = (await new ImageDecoder({ type: "image/jpeg", data: jpg, desiredWidth: 8, desiredHeight: 4 }).decode()).image;
	return [f.format, f.rotation, f.flip, f.codedWidth, f.displayWidth, at(f, 1, 14), at(f, 6, 1), g.format, g.codedWidth, g.displayHeight].join();`,
		"I420,90,false,16,8,blue,red,BGRX,8,8")
	// Decodes let go of.
	runDecoder(t, z, `
	var fails = [], name = function (e) { fails.push(e.name); };
	var d = new ImageDecoder({ type: "image/gif", data: gif });
	var p = d.decode(); d.reset(); await p.catch(name);
	p = d.decode(); d.close(); await p.catch(name); await d.decode().catch(name);
	d = new ImageDecoder({ type: "image/gif", data: gif.slice(0, 40) }); await d.decode().catch(name);
	d = new ImageDecoder({ type: "image/nope", data: gif }); await d.tracks.ready.catch(name);
	d = new ImageDecoder({ type: "image/gif", data: gif }); await d.tracks.ready;
	p = d.decode(); var k = d.tracks[0]; k.selected = false; await p.catch(name); await d.decode().catch(name);
	k.selected = true;
	return fails.join() + " " + (await d.decode()).complete;`,
		"AbortError,AbortError,InvalidStateError,EncodingError,NotSupportedError,AbortError,InvalidStateError true")
}

// A photo's shown as its EXIF says it was taken, unless it's said not to
// be.
func TestImageOrientation(t *testing.T) {
	z := scripted(t, onePage(decoderPage(t)), "https://e.com/")
	waitJS(t, z, "none.complete && turned.complete && none.offsetWidth === 16")
	runDecoder(t, z, `
	var keep = { imageOrientation: "none" }, blob = new Blob([jpg]);
	return [turned.naturalWidth, turned.offsetWidth, turned.offsetHeight, none.offsetHeight, at(turned, 1, 14),
	  at(await createImageBitmap(turned), 1, 14), at(await createImageBitmap(turned, keep), 14, 6),
	  at(await createImageBitmap(blob), 1, 14), at(await createImageBitmap(blob, keep), 14, 6),
	  getComputedStyle(none).imageOrientation, getComputedStyle(turned).imageOrientation].join();`,
		"8,8,16,8,blue,blue,blue,blue,blue,none,from-image")
}

// An animation that's played so many times stops at its last frame.
func TestAnimationEnds(t *testing.T) {
	pal := color.Palette{color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}}
	m := func(c byte) *image.Paletted {
		return &image.Paletted{Pix: []byte{c}, Stride: 1, Rect: image.Rect(0, 0, 1, 1), Palette: pal}
	}
	for loops, plays := range map[int]int{0: 0, -1: 1, 2: 3} {
		var b bytes.Buffer
		if err := gif.EncodeAll(&b, &gif.GIF{Image: []*image.Paletted{m(0), m(1)}, Delay: []int{3, 0}, LoopCount: loops}); err != nil {
			t.Fatal(err)
		}
		if f, d, n := animation(b.Bytes()); len(f) != 2 || d[0].Milliseconds() != 30 || d[1].Milliseconds() != 100 || n != plays {
			t.Errorf("loops %d: %d frames, %v, played %d times, not %d", loops, len(f), d, n, plays)
		}
	}
}
