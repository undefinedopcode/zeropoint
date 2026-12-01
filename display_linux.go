package zeropoint

import (
	"github.com/undefinedopcode/zeropoint/internal/platform"
	"github.com/undefinedopcode/zeropoint/internal/platform/wayland"
)

// openDisplay connects to the windowing system: Wayland, on Linux.
func openDisplay() (platform.Display, error) {
	d, err := wayland.Open()
	if err != nil {
		return nil, err
	}
	return d, nil
}
