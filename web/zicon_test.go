//go:build !sobek

package web

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// waitIcon waits for z's icon to be loaded (or not), and the effect
// saying so.
func waitIcon(t *testing.T, z *Zero) image.Image {
	t.Helper()
	end := time.Now().Add(3 * time.Second)
	var s zp.WebState
	for time.Now().Before(end) {
		z.Update(&s)
		for _, e := range s.Effects {
			if ic, ok := e.(zp.WebIconChanged); ok {
				return ic.Icon
			}
		}
		s.Effects = nil
		z.Settle(testText, 800, 600, 10*time.Millisecond) // (its timers run)
		time.Sleep(5 * time.Millisecond)
	}
	return nil
}

func pngOf(w, h int, c color.NRGBA) string {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.String()
}

// A page's icon is its best <link rel=icon> (an SVG, or nearest 32
// pixels), or else the site's /favicon.ico, at 64 pixels at most.
func TestPageIcon(t *testing.T) {
	ico := func(p string) string { // an .ico of one PNG picture
		var b bytes.Buffer
		binary.Write(&b, binary.LittleEndian, [3]uint16{0, 1, 1})
		b.Write([]byte{48, 48, 0, 0, 1, 0, 32, 0})
		binary.Write(&b, binary.LittleEndian, [2]uint32{uint32(len(p)), 22})
		b.WriteString(p)
		return b.String()
	}
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><link rel=icon sizes=16x16 href=small.png><link rel="shortcut icon" sizes=128x128 href=/big.png>
			<link rel=icon href="/i.svg"><p>hi`,
		"https://e.com/small.png":   pngOf(16, 16, color.NRGBA{255, 0, 0, 255}),
		"https://e.com/big.png":     pngOf(128, 128, color.NRGBA{0, 0, 255, 255}),
		"https://e.com/i.svg":       `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10" fill="#0f0"/></svg>`,
		"https://f.com/":            `<!doctype html><p>no links`,
		"https://f.com/favicon.ico": ico(pngOf(48, 48, color.NRGBA{255, 255, 0, 255})),
		"https://g.com/":            `<!doctype html><link rel=icon href=missing.png><p>none`,
		"https://h.com/": `<!doctype html><link rel=icon href=a.png><p>swapped
			<script>onload = () => setTimeout(() => document.querySelector('link').href = 'b.png', 100)</script>`,
		"https://h.com/a.png": pngOf(16, 16, color.NRGBA{255, 0, 0, 255}),
		"https://h.com/b.png": pngOf(16, 16, color.NRGBA{0, 0, 255, 255}),
	}}
	z := NewZero(ZeroOptions{Fetcher: s, Icons: true, Scripts: true})
	t.Cleanup(z.Close)
	at := func(img image.Image) color.NRGBA {
		return color.NRGBAModel.Convert(img.At(img.Bounds().Min.X+2, img.Bounds().Min.Y+2)).(color.NRGBA)
	}

	z.Load("https://e.com/")
	img := waitIcon(t, z)
	if img == nil {
		t.Fatal("no icon")
	}
	if c := at(img); c.G != 255 || c.R != 0 || img.Bounds().Dx() != iconSize {
		t.Errorf("e.com: %v %v, not the SVG", img.Bounds(), c)
	}
	if z.Icon() != img {
		t.Error("Icon isn't the one reported")
	}

	z.Load("https://f.com/")
	img = waitIcon(t, z)
	if img == nil || at(img) != (color.NRGBA{255, 255, 0, 255}) || img.Bounds().Dx() != 48 {
		t.Errorf("f.com's favicon.ico: %v", img)
	}

	z.Load("https://g.com/")
	if img = waitIcon(t, z); img != nil || z.Icon() != nil {
		t.Errorf("g.com has no icon, but %v", img)
	}

	// a script's changing it (as GitHub's does, for a dark scheme)
	z.Load("https://h.com/")
	if img = waitIcon(t, z); img == nil || at(img).R != 255 {
		t.Fatalf("h.com's first icon: %v", img)
	}
	if img = waitIcon(t, z); img == nil || at(img).B != 255 {
		t.Errorf("h.com's icon after the script changed it: %v", img)
	}

	// without an SVG, the one nearest 32 pixels: the big one, made 64
	delete(s.pages, "https://e.com/i.svg")
	z.Load("https://e.com/")
	if img = waitIcon(t, z); img == nil || at(img).B != 255 || img.Bounds().Dx() != iconSize {
		t.Errorf("e.com without its SVG: %v", img)
	}
}
