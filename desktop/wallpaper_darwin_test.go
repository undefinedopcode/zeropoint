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
