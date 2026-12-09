package desktop

// #cgo LDFLAGS: -framework ImageIO
// #include <stdlib.h>
// #include "wallpaper_darwin.h"
// #include "appearance_darwin.h"
import "C"

import (
	"errors"
	"image"
	"unsafe"
)

// wallpaperPath is the wallpaper's file ("" none).
func wallpaperPath() string {
	var buf [4096]C.char
	if C.zp_mac_wallpaper_path(&buf[0], C.int(len(buf))) == 0 {
		return ""
	}
	return C.GoString(&buf[0])
}

// wallpaperDark reports whether the Mac's dark now: a dynamic
// wallpaper's one image or another, so the watcher's look again when it
// changes.
func wallpaperDark() bool { return C.zp_mac_dark() != 0 }

// decodeWallpaper is the image at path, at most max pixels a side (a
// dynamic wallpaper's light or dark one, as the Mac is now).
func decodeWallpaper(path string, max int) (*image.RGBA, error) {
	return decodeImage(path, max, wallpaperDark())
}

// decodeImage is decodeWallpaper's, light or dark.
func decodeImage(path string, max int, dark bool) (*image.RGBA, error) {
	cp := C.CString(path)
	defer C.free(unsafe.Pointer(cp))
	var w, h C.int
	d := C.int(0)
	if dark {
		d = 1
	}
	px := C.zp_mac_image_rgba(cp, C.int(max), d, &w, &h)
	if px == nil {
		return nil, errors.New("desktop: can't read the wallpaper " + path)
	}
	defer C.free(unsafe.Pointer(px))
	img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	copy(img.Pix, unsafe.Slice((*byte)(unsafe.Pointer(px)), int(w)*int(h)*4))
	return img, nil
}

//export zpMacWallpaperPoke
func zpMacWallpaperPoke() { pokeWallpaper() }

func watchWallpaperNative() { C.zp_mac_wallpaper_watch() }
