//go:build !darwin

package web

// platformVersion is Sec-CH-UA-Platform-Version: "" on Linux, as
// Chromium sends there.
func platformVersion() string { return "" }
