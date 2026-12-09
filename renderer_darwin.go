package zeropoint

import (
	"github.com/undefinedopcode/zeropoint/internal/gpu/gles"
	"github.com/undefinedopcode/zeropoint/internal/gpu/metal"
	"github.com/undefinedopcode/zeropoint/internal/platform"
)

// newRenderer is Metal's renderer where the platform draws its windows
// with Metal (unless ZP_RENDERER=gl, or there's no Metal device), else
// GL's.
func newRenderer(native any) (gpuRenderer, error) {
	if g, ok := native.(platform.GPUSurface); ok && g.Surface() != nil {
		return metal.New()
	}
	return gles.New()
}
