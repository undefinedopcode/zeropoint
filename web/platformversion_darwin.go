package web

import "golang.org/x/sys/unix"

// platformVersion is Sec-CH-UA-Platform-Version: macOS's version.
func platformVersion() string {
	v, err := unix.Sysctl("kern.osproductversion")
	if err != nil {
		return ""
	}
	return v
}
