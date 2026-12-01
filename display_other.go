//go:build !linux && !darwin

package zeropoint

import (
	"errors"
	"runtime"

	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// openDisplay connects to the windowing system: none yet here (a Win32
// backend is to come).
func openDisplay() (platform.Display, error) {
	return nil, errors.New("zeropoint: no windowing backend for " + runtime.GOOS + " yet")
}
