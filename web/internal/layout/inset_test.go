package layout

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/render"
)

// text-decoration-inset cuts an underline at its text's start and end, on
// whichever lines those are, and in whichever fragments.
func TestDecorationInset(t *testing.T) {
	const css = `<!doctype html><style>body{margin:0;font:20px/40px monospace;width:170px}u{text-decoration:underline 4px #f00;text-decoration-skip-ink:none}</style>`
	lines := func(u string) (x0, x1 []float32) {
		pg, _ := lay(t, css+u, 600)
		for _, m := range shown(pg, 0, true) {
			if m.c != (render.Color{R: 1, A: 1}) {
				continue
			}
			if n := len(x0); n > 0 && x1[n-1] == m.r.X { // (it goes on)
				x1[n-1] += m.r.W
				continue
			}
			x0, x1 = append(x0, m.r.X), append(x1, m.r.X+m.r.W)
		}
		return x0, x1
	}
	was0, was1 := lines(`<u>aaaaaaaaaa <b>bbbbb</b>bb</u>`)
	got0, got1 := lines(`<u style="text-decoration-inset:15px 25px">aaaaaaaaaa <b>bbbbb</b>bb</u>`)
	if len(was0) != 2 || len(got0) != 2 {
		t.Fatalf("lines at %v-%v, cut %v-%v", was0, was1, got0, got1)
	}
	if got0[0] != was0[0]+15 || got1[0] != was1[0] || got0[1] != was0[1] || got1[1] != was1[1]-25 {
		t.Errorf("lines at %v-%v, cut %v-%v", was0, was1, got0, got1)
	}
}
