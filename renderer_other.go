//go:build !darwin

package zeropoint

import "github.com/undefinedopcode/zeropoint/internal/gpu/gles"

// newRenderer is GL's renderer, in the context the platform made current.
func newRenderer(any) (gpuRenderer, error) { return gles.New() }
