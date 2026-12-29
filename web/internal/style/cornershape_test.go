package style

import (
	"math"
	"testing"
)

func TestCornerShapeValues(t *testing.T) {
	doc, _ := styled(t, `<style>#a{corner-shape:square notch superellipse(30) scoop}#b{corner-block-start-shape:bevel;direction:rtl}</style><p id=a></p><p id=b></p>`, testEnv)
	if k, ok := sel(t, doc, "#a").CornerShapes(); !ok || k != [4]float64{math.Inf(1), math.Inf(-1), math.Inf(1), -1} {
		t.Errorf("shapes are %v", k)
	}
	if k, _ := sel(t, doc, "#b").CornerShapes(); k != [4]float64{0, 0, 1, 1} {
		t.Errorf("a side's are %v", k)
	}
	for _, c := range [][3]string{{"round", "bevel", "superellipse(0.36)"}, {"superellipse(1)", "scoop", "superellipse(-0.18)"}} {
		if got := blendCorner(c[0], c[1], 0.6); math.Abs(CornerCurve(got)-CornerCurve(c[2])) > 0.01 {
			t.Errorf("%s to %s is %s, want %s", c[0], c[1], got, c[2])
		}
	}
}
