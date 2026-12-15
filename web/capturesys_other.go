//go:build !linux

package web

// SystemCaptureDevices are the machine's cameras and microphones: none
// here yet (there's capture on Linux only).
func SystemCaptureDevices(app string) CaptureDevices { return nil }
