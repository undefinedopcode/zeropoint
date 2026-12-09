//go:build !darwin

package zeropoint

var wallpaperTint = false // (a var: tests set it)

// PlatformLook is the stock look nearest the system's: on macOS LookMac
// or LookTahoe; elsewhere zeropoint's own (desktop.Appearance.Look knows
// Linux desktops').
func PlatformLook() Look { return LookZeropoint }
