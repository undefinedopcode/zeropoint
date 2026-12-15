package style

import (
	_ "embed"
	"sync"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

//go:embed ua.css
var uaCSS string

//go:embed quirks.css
var quirksCSS string

//go:embed svg.css
var svgCSS string

//go:embed mathml.css
var mathCSS string

var (
	uaOnce     = sync.OnceValue(func() *css.Sheet { return css.Parse(uaCSS, css.Options{}) })
	quirksOnce = sync.OnceValue(func() *css.Sheet { return css.Parse(quirksCSS, css.Options{}) })
	svgOnce    = sync.OnceValue(func() *css.Sheet { return css.Parse(svgCSS, css.Options{}) })
	mathOnce   = sync.OnceValue(func() *css.Sheet { return css.Parse(mathCSS, css.Options{}) })
)

// uaSheet is the parsed UA style sheet.
func uaSheet() *css.Sheet { return uaOnce() }
