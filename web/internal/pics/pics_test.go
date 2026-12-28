package pics

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/webpenc"
)

var (
	red  = color.NRGBA{255, 0, 0, 255}
	blue = color.NRGBA{0, 0, 255, 255}
	none = color.NRGBA{}
)

func fill(w, h int, c color.NRGBA) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range w * h {
		m.SetNRGBA(i%w, i/w, c)
	}
	return m
}

// want checks a frame's pixels at (0, 0) and (3, 3).
func want(t *testing.T, f *File, i int, a, b color.NRGBA) *Picture {
	t.Helper()
	p, err := f.Decode(f.Prefer, i, false, false)
	if err != nil {
		t.Fatalf("frame %d: %v", i, err)
	}
	near := func(x, y color.NRGBA) bool {
		d := func(a, b uint8) bool { return max(a, b)-min(a, b) < 12 }
		return d(x.R, y.R) && d(x.G, y.G) && d(x.B, y.B) && x.A == y.A
	}
	if x, y := p.Img.NRGBAAt(0, 0), p.Img.NRGBAAt(3, 3); !near(x, a) || !near(y, b) || !p.Complete {
		t.Errorf("frame %d: %v and %v (complete %v), want %v and %v", i, x, y, p.Complete, a, b)
	}
	return p
}

// A GIF: a red screen, a blue corner that's then cleared, and a corner
// put back.
func testGIF(t *testing.T) []byte {
	pal := color.Palette{red, blue, color.RGBA{}}
	part := func(r image.Rectangle, c uint8) *image.Paletted {
		m := image.NewPaletted(r, pal)
		for i := range m.Pix {
			m.Pix[i] = c
		}
		return m
	}
	corner := image.Rect(2, 2, 4, 4)
	g := &gif.GIF{Config: image.Config{Width: 4, Height: 4, ColorModel: pal}, LoopCount: 3,
		Image: []*image.Paletted{part(image.Rect(0, 0, 4, 4), 0), part(corner, 1), part(corner, 2), part(corner, 1), part(corner, 2)},
		Delay: []int{0, 3, 4, 5, 6}, Disposal: []byte{gif.DisposalNone, gif.DisposalPrevious, gif.DisposalNone, gif.DisposalBackground, gif.DisposalNone}}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestGIF(t *testing.T) {
	data := testGIF(t)
	f, err := Parse(Sniff(data), data, true)
	if err != nil {
		t.Fatal(err)
	}
	if tr := f.Tracks[0]; !tr.Animated || tr.Repeat != 3 || len(tr.Frames) != 5 || tr.Frames[1] != 30*time.Millisecond {
		t.Errorf("track %+v", tr)
	}
	for _, order := range [][]int{{0, 1, 2, 3, 4}, {4, 2, 2, 1}} { // (and back)
		for _, i := range order {
			want(t, f, i, red, []color.NRGBA{red, blue, red, blue, none}[i])
		}
	}
	// As it comes: its frames are counted once they've begun, and drawn
	// once they're whole.
	f = nil
	seen := 0
	for n := range len(data) + 1 {
		if f == nil {
			var g *File
			if g, err = Parse("gif", data[:n], false); err == nil {
				f = g
			}
		} else {
			err = f.More(data[:n], false)
		}
		if err != nil {
			if err != ErrMore {
				t.Fatalf("%d bytes: %v", n, err)
			}
			continue
		}
		k := len(f.Tracks[0].Frames)
		if k < seen {
			t.Fatalf("%d bytes: %d frames, after %d", n, k, seen)
		}
		seen = k
		if _, err := f.Decode(0, k-1, false, false); err != nil && err != ErrMore {
			t.Fatalf("%d bytes: %v", n, err)
		}
	}
	if seen != 5 {
		t.Errorf("%d frames in the end", seen)
	}
}

// apng makes an animated PNG of a 4x4 picture, then a 2x2 one at (2, 2).
func apng(t *testing.T, plays uint32) []byte {
	idat := func(m image.Image) (head, data []byte) {
		var b bytes.Buffer
		if err := png.Encode(&b, m); err != nil {
			t.Fatal(err)
		}
		for p := b.Bytes()[8:]; len(p) >= 12; {
			n := binary.BigEndian.Uint32(p)
			switch string(p[4:8]) {
			case "IHDR":
				head = p[8 : 8+n]
			case "IDAT":
				data = append(data, p[8:8+n]...)
			}
			p = p[12+n:]
		}
		return
	}
	be := binary.BigEndian
	ctl := func(seq, w, h, x, y uint32, ms uint16, dispose, blend byte) []byte {
		var b []byte
		for _, v := range []uint32{seq, w, h, x, y} {
			b = be.AppendUint32(b, v)
		}
		return append(be.AppendUint16(be.AppendUint16(b, ms), 1000), dispose, blend)
	}
	half := color.NRGBA{0, 0, 255, 254} // (so that both have alpha)
	first := fill(4, 4, red)
	first.SetNRGBA(1, 1, half)
	head, d1 := idat(first)
	_, d2 := idat(fill(2, 2, half))
	b := chunk([]byte(pngSig), "IHDR", head)
	b = chunk(b, "acTL", be.AppendUint32(be.AppendUint32(nil, 2), plays))
	b = chunk(b, "fcTL", ctl(0, 4, 4, 0, 0, 50, 0, 0))
	b = chunk(b, "IDAT", d1)
	b = chunk(b, "fcTL", ctl(1, 2, 2, 2, 2, 70, 0, 0))
	b = chunk(b, "fdAT", append(be.AppendUint32(nil, 2), d2...))
	return chunk(b, "IEND", nil)
}

func TestAPNG(t *testing.T) {
	data := apng(t, 2)
	f, err := Parse(Sniff(data), data, true)
	if err != nil {
		t.Fatal(err)
	}
	if tr := f.Tracks[0]; !tr.Animated || tr.Repeat != 1 || len(tr.Frames) != 2 || tr.Frames[1] != 70*time.Millisecond {
		t.Errorf("track %+v", tr)
	}
	want(t, f, 0, red, red)
	want(t, f, 1, red, color.NRGBA{0, 0, 255, 254})
}

// A PNG that's not all here gives the rows there are.
func TestPNGInPart(t *testing.T) {
	m := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for i := range m.Pix {
		m.Pix[i] = byte(i*i>>3) | 1
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	data := b.Bytes()
	f, err := Parse("png", data[:len(data)/2], false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Decode(0, 0, false, false); err != ErrMore {
		t.Errorf("a whole frame of half a file: %v", err)
	}
	p, err := f.Decode(0, 0, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if p.Complete || p.Rows == 0 || p.Rows >= 64 || p.Img.NRGBAAt(5, 0) != m.NRGBAAt(5, 0) || p.Img.NRGBAAt(5, 63) != none {
		t.Errorf("complete %v, %d rows", p.Complete, p.Rows)
	}
	if err := f.More(data, true); err != nil {
		t.Fatal(err)
	}
	if p, err = f.Decode(0, 0, false, false); err != nil || !p.Complete || !bytes.Equal(p.Img.Pix, m.Pix) {
		t.Errorf("whole: %v", err)
	}
}

func TestAnimatedWebP(t *testing.T) {
	le := binary.LittleEndian
	add := func(b []byte, typ string, d []byte) []byte {
		b = append(le.AppendUint32(append(b, typ...), uint32(len(d))), d...)
		return append(b, make([]byte, len(d)&1)...)
	}
	frame := func(x, y byte, m *image.NRGBA, ms, flags byte) []byte {
		b, err := webpenc.Encode(m, 1)
		if err != nil {
			t.Fatal(err)
		}
		return append([]byte{x / 2, 0, 0, y / 2, 0, 0, byte(m.Rect.Dx() - 1), 0, 0, byte(m.Rect.Dy() - 1), 0, 0, ms, 0, 0, flags}, b[12:]...)
	}
	b := add([]byte("WEBP"), "VP8X", []byte{0x12, 0, 0, 0, 3, 0, 0, 3, 0, 0})
	b = add(b, "ANIM", []byte{0, 0, 0, 0, 0, 0})
	b = add(b, "ANMF", frame(0, 0, fill(4, 4, red), 50, 0))
	b = add(b, "ANMF", frame(2, 2, fill(2, 2, blue), 60, 1)) // (then cleared)
	b = add(b, "ANMF", frame(0, 0, fill(2, 2, blue), 70, 0))
	data := add(nil, "RIFF", b)
	f, err := Parse(Sniff(data), data, true)
	if err != nil {
		t.Fatal(err)
	}
	if tr := f.Tracks[0]; !tr.Animated || tr.Repeat != -1 || len(tr.Frames) != 3 || tr.Frames[2] != 70*time.Millisecond {
		t.Errorf("track %+v", tr)
	}
	want(t, f, 0, red, red)
	want(t, f, 1, red, blue)
	want(t, f, 2, blue, none)
}

func TestAVIFSequence(t *testing.T) {
	data, err := os.ReadFile("testdata/flip.avif") // (WPT's webcodecs/four-colors-flip.avif)
	if err != nil {
		t.Fatal(err)
	}
	f, err := Parse(Sniff(data), data, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Tracks) != 2 || f.Prefer != 1 || f.Tracks[0].Animated {
		t.Fatalf("tracks %+v, prefer %d", f.Tracks, f.Prefer)
	}
	if tr := f.Tracks[1]; !tr.Animated || tr.Repeat != -1 || len(tr.Frames) != 7 || tr.Frames[3] != 10*time.Millisecond {
		t.Errorf("track %+v", tr)
	}
	yellow, green := color.NRGBA{255, 255, 0, 255}, color.NRGBA{0, 255, 0, 255}
	want(t, f, 0, yellow, yellow)
	want(t, f, 6, green, green)
	want(t, f, 0, yellow, yellow)
}

// withEXIF is a JPEG with an orientation.
func withEXIF(jpg []byte, orient byte) []byte {
	app := append([]byte("\xff\xe1\x00\x22Exif\x00\x00"), "MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00"...)
	app = append(app, orient, 0, 0, 0, 0, 0, 0)
	return append(append(append([]byte(nil), jpg[:2]...), app...), jpg[2:]...)
}

func TestOrientation(t *testing.T) {
	// 16x8, red but for its last quarter
	m := fill(16, 8, red)
	for i := range 32 {
		m.SetNRGBA(8+i%8, 4+i/8, blue)
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	// where the blue corner goes
	corners := map[byte]image.Point{1: {15, 7}, 2: {0, 7}, 3: {0, 0}, 4: {15, 0}, 5: {7, 15}, 6: {0, 15}, 7: {0, 0}, 8: {7, 0}}
	for o := byte(1); o <= 8; o++ {
		data := withEXIF(b.Bytes(), o)
		if got := Orientation(data); got != int(o) {
			t.Errorf("orientation %d, want %d", got, o)
		}
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		out := NRGBA(Turn(img, int(o)))
		if w := out.Rect.Dx(); (w == 8) != (o > 4) {
			t.Errorf("orientation %d: %d wide", o, w)
		}
		for _, p := range corners {
			if p.In(out.Rect) && (p.X == 0 || p.X == out.Rect.Dx()-1) && (p.Y == 0 || p.Y == out.Rect.Dy()-1) {
				if c := out.NRGBAAt(p.X, p.Y); (c.B > 128) != (p == corners[o]) {
					t.Errorf("orientation %d at %v: %v", o, p, c)
				}
			}
		}
	}
	if f, err := Parse("jpeg", b.Bytes(), true); err != nil {
		t.Error(err)
	} else if p, err := f.Decode(0, 0, false, true); err != nil || p.YUV == nil || p.YUV.SubX != 1 || p.YUV.SubY != 1 || len(p.YUV.Planes[1]) != 32 {
		t.Errorf("planes: %+v, %v", p, err)
	}
}

// What's not an image, or is cut short, is an error, not a crash.
func TestBroken(t *testing.T) {
	avif, _ := os.ReadFile("testdata/flip.avif")
	for _, data := range [][]byte{testGIF(t), apng(t, 0), avif} {
		kind := Sniff(data)
		if _, err := Parse(kind, make([]byte, 300), true); err == nil || err == ErrMore {
			t.Errorf("%s: zeroes: %v", kind, err)
		}
		step := max(1, len(data)/60)
		if kind == "avif" {
			step = len(data) / 12
		}
		for n := 0; n < len(data); n += step {
			for _, x := range []byte{0, 0xff} {
				bad := append([]byte(nil), data...)
				bad[n] ^= 0x55 ^ x
				for _, d := range [][]byte{bad, data[:n]} {
					f, err := Parse(kind, d, true)
					if err != nil {
						continue
					}
					for i, tr := range f.Tracks {
						for k := range min(len(tr.Frames), 8) {
							f.Decode(i, k, true, true)
						}
					}
				}
			}
		}
	}
}

// A PNG's eXIf chunk counts before its pixels, a WebP's wherever it is.
func TestOrientationChunks(t *testing.T) {
	tiff := []byte("II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")
	png := func(kind string, data []byte) []byte {
		out := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
		return append(append(append(out, kind...), data...), 0, 0, 0, 0)
	}
	webp := func(kind string, data []byte) []byte {
		out := append(binary.LittleEndian.AppendUint32([]byte(kind), uint32(len(data))), data...)
		if len(data)%2 == 1 {
			out = append(out, 0)
		}
		return out
	}
	join := func(ps ...[]byte) []byte { return bytes.Join(ps, nil) }
	sig, riff := []byte("\x89PNG\r\n\x1a\n"), []byte("RIFF\x00\x00\x00\x00WEBP")
	for name, c := range map[string]struct {
		data []byte
		want int
	}{
		"png":       {join(sig, png("IHDR", make([]byte, 13)), png("eXIf", tiff), png("IDAT", nil)), 6},
		"png, late": {join(sig, png("IHDR", make([]byte, 13)), png("IDAT", nil), png("eXIf", tiff)), 1},
		"png, cut":  {join(sig, png("eXIf", tiff)[:20]), 1},
		"webp":      {join(riff, webp("VP8X", make([]byte, 9)), webp("VP8 ", nil), webp("EXIF", tiff)), 6},
		"webp, cut": {join(riff, webp("EXIF", tiff)[:12]), 1},
	} {
		if got := Orientation(c.data); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}
