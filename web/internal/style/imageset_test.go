package style

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

func TestImageSetChoice(t *testing.T) {
	for _, c := range []struct {
		scale   float64
		v, url  string
		density float32
	}{
		{1, `"a" 2x, "b" 1x`, "b", 0}, {2, `"a" 1x, "b" 2x`, "b", 2}, {1.5, `"a" 1x, "b" 3x, "c" 2x`, "c", 2},
		{4, `"a" 1x, "b" 3x, "c" 2x`, "b", 3}, {1, `url(a) 0.5x`, "a", .5}, {1, `"a", "b"`, "a", 0},
		{1, `"a" type("image/x-none"), "b" type("image/png")`, "b", 0}, {1, `"a" type("image/x-none")`, "", 0},
		{1, `"a" 0x`, "", 0}, {1, `"a" calc(-1 * 1x)`, "", 0}, {1, `"a" 192dpi`, "a", 2},
	} {
		doc, _ := styled(t, `<p style='background-image: url(z); background-image: image-set(`+c.v+`)'>`, css.Env{Width: 800, Height: 600, Scale: c.scale})
		ls := sel(t, doc, "p").Background.Layers
		if len(ls) != 1 || ls[0].Image.URL != c.url || ls[0].Image.Density != c.density {
			t.Errorf("%vx, image-set(%s): %+v, want %s at %v", c.scale, c.v, ls, c.url, c.density)
		}
	}
}
