//go:build !linux

package angle

// Without a build of ANGLE for this system (Linux only so far), there's
// no WebGL.

type Options struct {
	Version                          int
	Alpha, Depth, Stencil, Antialias bool
}

type Context struct{}

func Available() bool                                   { return false }
func Backend() string                                   { return "" }
func New(Options, int, int) (*Context, error)           { return nil, errNone }
func (c *Context) Do(func())                            {}
func (c *Context) Sync(func())                          {}
func (c *Context) Flush()                               {}
func (c *Context) Size() (int, int)                     { return 0, 0 }
func (c *Context) Lost() bool                           { return true }
func (c *Context) Resize(int, int)                      {}
func (c *Context) Frame([]byte, bool)                   {}
func (c *Context) FrameAsync([]byte, bool, func()) bool { return false }
func (c *Context) Close()                               {}

type noneError struct{}

func (noneError) Error() string { return "angle: not on this system" }

var errNone noneError
