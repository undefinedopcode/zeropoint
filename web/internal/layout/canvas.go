package layout

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// A <canvas> is painted as an image with a canvas: URL of its own; the
// engine serves its bitmap under it (PaintImages).

// CanvasURL is the image URL a canvas is painted from.
func CanvasURL(n *dom.Node) string { return fmt.Sprintf("canvas:%p", n) }

// IsCanvasURL says whether u is a canvas's.
func IsCanvasURL(u string) bool { return strings.HasPrefix(u, "canvas:") }

// CanvasSize is a canvas's bitmap size, from its width and height
// attributes (300×150 when they're missing or invalid).
func CanvasSize(n *dom.Node) (w, h int) {
	return canvasDim(n, "width", 300), canvasDim(n, "height", 150)
}

func canvasDim(n *dom.Node, attr string, def int) int {
	if !n.HasAttr(attr) {
		return def
	}
	v := n.Attr(attr)
	// The rules for non-negative integers: leading whitespace, digits.
	v = strings.TrimLeft(v, " \t\n\f\r")
	if neg := strings.HasPrefix(v, "-"); neg && strings.TrimLeft(v[1:], "0") == "" && len(v) > 1 {
		return 0 // (-0)
	}
	v = strings.TrimPrefix(v, "+")
	end := 0
	for end < len(v) && v[end] >= '0' && v[end] <= '9' {
		end++
	}
	x, err := strconv.ParseInt(v[:end], 10, 32)
	if err != nil {
		return def
	}
	return int(x)
}

// TextStyle is the text system's style for a CSS font, with the page's
// web fonts (web maps a CSS family to the text system's; nil: none).
func TextStyle(f style.Font, web func(style.Font, string) string) text.Style {
	return fontStyleWith(f, web)
}
