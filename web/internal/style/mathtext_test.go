package style

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// Specified values read back as Chrome 159 writes them.
func TestSaidMathAndGradients(t *testing.T) {
	for _, c := range [][3]string{
		{"width", "calc(1vw + 2px + 1em + 3% + 1rem)", "calc(3% + 1em + 2px + 1rem + 1vw)"},
		{"width", "calc(100% - (10px - 1em))", "calc(100% + 1em - 10px)"},
		{"width", "calc((100% - 10px) / 3)", "calc(33.3333% - 3.33333px)"},
		{"width", "calc(1px - min(1px, 5%))", "calc(1px - min(1px, 5%))"},
		{"width", "calc(min(1px, 5%) / 2)", "calc(0.5 * min(1px, 5%))"},
		{"width", "calc(10em / 1px * 1px)", "calc((10em / 1px) * 1px)"},
		{"width", "round(nearest, 13%, 2px)", "round(13%, 2px)"},
		{"width", "calc(1px / 0)", "calc(infinity * 1px)"},
		{"width", "min(1px, 2px)", "calc(1px)"},
		{"width", "calc(var(--x) + 1px + 2px)", "calc(var(--x) + 1px + 2px)"},
		{"opacity", "50%", "0.5"},
		{"color", "rgb(from red calc((r + g) / 2) g b)", "rgb(from red calc(0.5 * (r + g)) g b)"},
		{"color", "color-mix(in oklab, red, blue 20%)", "color-mix(red 80%, blue 20%)"},
		{"color", "lab(calc(20 + 30) 10 10)", "lab(calc(50) 10 10)"},
		{"background-image", "radial-gradient(circle at center, red, blue)", "radial-gradient(circle, red, blue)"},
		{"background-image", "linear-gradient(in oklch to top left, red 0, blue 1px 2px)", "linear-gradient(to left top in oklch, red 0px, blue 1px, blue 2px)"},
		{"background-image", `image-set("a.png" 1x)`, `image-set(url("a.png") 1x)`},
	} {
		if g := Normalize(c[0], css.Tokenize(c[1])); g != c[2] {
			t.Errorf("%s: %s reads %s, want %s", c[0], c[1], g, c[2])
		}
	}
}
