package zeropoint

import (
	"github.com/undefinedopcode/zeropoint/internal/platform"
	"github.com/undefinedopcode/zeropoint/internal/platform/cocoa"
)

// openDisplay connects to the windowing system: AppKit, on macOS.
func openDisplay() (platform.Display, error) {
	d, err := cocoa.Open()
	if err != nil {
		return nil, err
	}
	return d, nil
}
