package style

import (
	"math"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
)

func parseTransform(t *testing.T, v string) []TransformFn {
	t.Helper()
	c := &computer{s: &Style{}}
	fs := c.transforms(css.Tokenize(v))
	if fs == nil {
		t.Fatalf("%s didn't parse", v)
	}
	return fs
}

// Decomposed and put back together, a matrix is itself; blended halfway
// as matrices, a turn is half the turn, the right way round.
func TestMatrixBlend(t *testing.T) {
	for _, v := range []string{"rotate(30deg) translate(10px, 20px) scale(2, 3)", "rotateX(40deg) rotateY(-70deg) skew(10deg)",
		"matrix3d(1,0,0,0.001, 0,1,0,0, 0,0,1,0, 5,6,7,1)"} {
		m := Matrix4(parseTransform(t, v), 0, 0)
		d, ok := decompose(m)
		if !ok {
			t.Fatalf("%s: not decomposed", v)
		}
		r := recompose(d)
		for i := range m {
			if math.Abs(m[i]-r[i]) > 1e-9 {
				t.Errorf("%s: %v back as %v", v, m, r)
				break
			}
		}
	}
	f, ok := blendMatrices(parseTransform(t, "matrix(1, 0, 0, 1, 0, 0)"), parseTransform(t, "rotate(90deg)"), 0.5)
	if !ok || math.Abs(f.N[1]-math.Sin(math.Pi/4)) > 1e-9 {
		t.Errorf("halfway to rotate(90deg): %+v", f.N[:6])
	}
	// What Chrome gives (a skew as well as a scale).
	f, _ = blendMatrices(parseTransform(t, "matrix(1, 0, 0, 7, 0, 0)"), parseTransform(t, "matrix(7, 0, 1, 1, 0, 0)"), -1)
	if want := [6]float64{-5, 0, -13, 13, 0, 0}; [6]float64(f.N[:6]) != want {
		t.Errorf("extrapolated: %v, want %v", f.N[:6], want)
	}
}
