//go:build !linux

package zeropoint

import (
	"errors"
	"runtime"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// openDisplay connects to the windowing system: none yet here (Cocoa and
// Win32 backends are to come).
func openDisplay() (platform.Display, error) {
	return nil, errors.New("zeropoint: no windowing backend for " + runtime.GOOS + " yet")
}
