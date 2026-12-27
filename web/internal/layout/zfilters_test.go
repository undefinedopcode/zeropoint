package layout

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

func TestFilterPasses(t *testing.T) {
	fn := func(name string, a float64) style.FilterFn { return style.FilterFn{Name: name, Amount: a} }
	sh := style.FilterFn{Name: "drop-shadow", Shadow: style.Shadow{X: 4, Y: 5, Blur: 6, Color: style.Color{A: 1}}}
	for _, c := range []struct {
		what   string
		fs     []style.FilterFn
		n      int
		simple bool
	}{
		{"none", nil, 0, true},
		{"one colour", []style.FilterFn{fn("invert", 1)}, 1, true},
		{"colours that stay in range", []style.FilterFn{fn("invert", 1), fn("sepia", 0.5), fn("opacity", 0.5)}, 1, true},
		{"a colour cut to 1 first", []style.FilterFn{fn("brightness", 2), fn("contrast", 0.5)}, 2, false},
		{"blur, then colour", []style.FilterFn{fn("blur", 2), fn("invert", 1)}, 1, false},
		{"colour, then blur", []style.FilterFn{fn("invert", 1), fn("blur", 2)}, 2, false},
		{"colour, then its shadow", []style.FilterFn{fn("invert", 1), sh}, 1, false},
		{"a shadow, then colour", []style.FilterFn{sh, fn("invert", 1)}, 2, false},
		{"two shadows", []style.FilterFn{sh, sh}, 2, false},
		{"nothing to do", []style.FilterFn{fn("blur", 0), fn("opacity", 1)}, 0, true},
	} {
		ps := filterPasses(c.fs)
		if len(ps) != c.n {
			t.Errorf("%s: %d passes, want %d", c.what, len(ps), c.n)
		}
		if c.simple != simple(ps) {
			t.Errorf("%s: simple is %v", c.what, simple(ps))
		}
	}
	// invert twice is nothing.
	m := filterPasses([]style.FilterFn{fn("invert", 1), fn("invert", 1)})[0].colors
	for i, v := range m {
		want := float32(0)
		if i%6 == 0 {
			want = 1
		}
		if d := v - want; d > 1e-5 || d < -1e-5 {
			t.Fatalf("inverted twice: %v", m)
		}
	}
	if s := (&render.LayerShadow{Color: render.Color{R: 0.5, A: 0.25}}).Colors(); s[4] != 0.5 || s[18] != 0.25 || s[0] != 0 {
		t.Errorf("shadow colours %v", s)
	}
}
