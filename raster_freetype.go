//go:build !darwin

package zeropoint

import (
	"log"
	"os"

	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/internal/text/freetype"
)

// newRasterizer picks how glyphs are drawn: FreeType configured like the
// rest of the desktop (fontconfig's antialiasing, hinting and subpixel
// order), unless $ZEROPOINT_TEXT asks for "gray" or "lcd" FreeType rendering,
// or "vector" for the built-in pure-Go rasterizer.
func newRasterizer() text.Rasterizer {
	mode := freetype.ModeSystem
	switch os.Getenv("ZEROPOINT_TEXT") {
	case "vector":
		return nil
	case "gray":
		mode = freetype.ModeGray
	case "lcd":
		mode = freetype.ModeLCD
	}
	r, err := freetype.New(freetype.SystemSettings(), mode)
	if err != nil {
		log.Printf("zeropoint: %v; using the built-in rasterizer", err)
		return nil
	}
	return r
}
