package svg

import (
	"math"
	"testing"

	"github.com/undefinedopcode/zeropoint/internal/icon"
)

// A transform attribute with something wrong in it does nothing; style
// sheets' transforms have units.
func TestTransformSyntax(t *testing.T) {
	id := icon.Identity
	for _, c := range []struct {
		s    string
		want icon.Affine
	}{
		{"translate(3)", icon.Affine{1, 0, 0, 1, 3, 0}},
		{" translate ( 3 4 ) , scale(2)", icon.Affine{2, 0, 0, 2, 3, 4}},
		{"translate(1-2)scale(2,3)", icon.Affine{2, 0, 0, 3, 1, -2}},
		{"rotate(90)", icon.Affine{0, 1, -1, 0, 0, 0}},
		{"rotate(90 10 20)", icon.Affine{0, 1, -1, 0, 30, 10}},
		{"translate(1e1)", icon.Affine{1, 0, 0, 1, 10, 0}},
		{"rotate(90 20)", id}, {"rotate(90,)", id}, {"translate(3px)", id}, {"skewX(45deg)", id},
		{"matrix(1 0 0 1 5)", id}, {"translate(3) spin(4)", id}, {"translate(3),", id}, {"translate(3", id}, {"", id},
	} {
		if got := parseTransform(c.s); !nearly(got, c.want) {
			t.Errorf("%q: %v, want %v", c.s, got, c.want)
		}
	}
	for _, c := range []struct {
		s    string
		want icon.Affine
		ok   bool
	}{
		{"translate(3px, 4px)", icon.Affine{1, 0, 0, 1, 3, 4}, true},
		{"translateY(4px) scaleX(50%)", icon.Affine{.5, 0, 0, 1, 0, 4}, true},
		{"rotate(.25turn)", icon.Affine{0, 1, -1, 0, 0, 0}, true},
		{"none", id, true}, {"scale(invalid)", id, false}, {"rotate3d(1,0,0,3deg)", id, false},
	} {
		if got, ok := cssTransform(c.s); ok != c.ok || !nearly(got, c.want) {
			t.Errorf("%q: %v %v, want %v %v", c.s, got, ok, c.want, c.ok)
		}
	}
}

func nearly(a, b icon.Affine) bool {
	for i := range a {
		if math.Abs(a[i]-b[i]) > 1e-9 {
			return false
		}
	}
	return true
}
