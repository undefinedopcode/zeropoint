//go:build !linux

package gamepad

// (no controllers read here yet)
func sysSource() system { return nil }
