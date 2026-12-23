package style

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

// TestWorkRandom checks random()'s arithmetic at its ends and by steps.
func TestWorkRandom(t *testing.T) {
	for _, c := range []struct {
		x    []float64
		want float64
	}{
		{[]float64{0, 10, 20}, 10},
		{[]float64{.5, 10, 20}, 15},
		{[]float64{.5, 20, 10}, 20},
		{[]float64{.5, 0, 100, 3}, 51},
		{[]float64{.999, 0, 10, 5}, 10},
		{[]float64{.5, 40, 50, -5}, 45},
	} {
		if got := workRandom(c.x); got != c.want {
			t.Errorf("workRandom(%v) = %v, want %v", c.x, got, c.want)
		}
	}
	if got := workRandom([]float64{1, 0, 10}); got >= 10 {
		t.Errorf("a fraction of 1 gave %v, want less than 10", got)
	}
}

// TestRandomText checks how a specified random() reads back.
func TestRandomText(t *testing.T) {
	for in, want := range map[string]string{
		"random(0px, 100px)":                                     "random(element-scoped ua-width-1, 0px, 100px)",
		"random(--foo property-scoped, 0px, 100px)":              "random(--foo ua-width, 0px, 100px)",
		"random(element-scoped property-index-scoped, 1em, 2em)": "random(element-scoped ua-width-1, 1em, 2em)",
		"random(fixed 0.5, 0px, 100px, 3px)":                     "calc(51px)",
	} {
		if got := Normalize("width", css.Tokenize(in)); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}
