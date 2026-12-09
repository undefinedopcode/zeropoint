package desktop

import (
	"image"
	"testing"
	"time"
)

// The wallpaper's read, small; and watched (its first, at once).
func TestMacWallpaper(t *testing.T) {
	img, err := Wallpaper()
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() == 0 || b.Dx() > WallpaperSize || b.Dy() > WallpaperSize {
		t.Fatalf("size %v", b)
	}
	got := make(chan bool, 1)
	stop, err := WatchWallpaper(func(i *image.RGBA) { got <- i.Bounds().Dx() > 0 })
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	select {
	case ok := <-got:
		if !ok {
			t.Fatal("an empty wallpaper")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("not watched")
	}
}

// A dynamic wallpaper's light and dark images are read as the Mac's
// light or dark: the dark one's the darker.
func TestMacDynamicWallpaper(t *testing.T) {
	var tried bool
	for _, p := range []string{"/System/Library/Desktop Pictures/Sonoma.heic", "/System/Library/Desktop Pictures/Mac Blue.heic",
		"/System/Library/Desktop Pictures/Mac Purple.heic"} {
		light, err1 := decodeImage(p, WallpaperSize, false)
		dark, err2 := decodeImage(p, WallpaperSize, true)
		if err1 != nil || err2 != nil {
			continue
		}
		tried = true
		l, d := lightness(light), lightness(dark)
		t.Logf("%s: light %.0f, dark %.0f", p, l, d)
		if l != d && d >= l {
			t.Errorf("%s: the dark image (%.0f) isn't darker than the light (%.0f)", p, d, l)
		}
	}
	if !tried {
		t.Skip("no dynamic wallpaper here")
	}
}

func lightness(img *image.RGBA) float64 {
	var sum float64
	for i := 0; i < len(img.Pix); i += 4 {
		sum += 0.2126*float64(img.Pix[i]) + 0.7152*float64(img.Pix[i+1]) + 0.0722*float64(img.Pix[i+2])
	}
	return sum / float64(len(img.Pix)/4)
}
