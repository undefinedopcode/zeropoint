//go:build !darwin

package desktop

import (
	"errors"
	"image"
)

// (Elsewhere, the wallpaper isn't read: yet.)
func wallpaperPath() string { return "" }

func decodeWallpaper(string, int) (*image.RGBA, error) {
	return nil, errors.ErrUnsupported
}

func watchWallpaperNative() {}

func wallpaperDark() bool { return false }
