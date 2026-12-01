package zeropoint

import "github.com/undefinedopcode/zeropoint/internal/text"

// newRasterizer: on macOS, the built-in pure-Go rasterizer. macOS draws
// text unhinted and grayscale, as it does, and it needs no C libraries,
// so an app bundle carries nothing but the binary.
func newRasterizer() text.Rasterizer { return nil }
