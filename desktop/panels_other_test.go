//go:build !darwin

package desktop

import (
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

// Where the system has no color or font panel, there are none: the app
// keeps its ColorWell's own picker.
func TestNoPanels(t *testing.T) {
	if _, ok := ColorPanel(zp.Hex("#ff0000"), false, func(zp.Color) {}); ok {
		t.Error("a color panel")
	}
	if _, ok := FontPanel(Font{Family: "Inter"}, func(Font) {}); ok {
		t.Error("a font panel")
	}
}
