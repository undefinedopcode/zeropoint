package zeropoint

import "golang.org/x/sys/unix"

// wallpaperTint: the system tints windows by the wallpaper behind them
// (GlassWindowBackground), as macOS does.
const wallpaperTint = true

// PlatformLook is the stock look nearest the system's: on macOS 26 and
// later LookTahoe, before it LookMac.
func PlatformLook() Look {
	v, err := unix.Sysctl("kern.osproductversion") // "26.1", "15.6.1"
	if err != nil {
		return LookMac
	}
	return macLookFor(v)
}
