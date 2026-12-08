package text

import (
	"fmt"
	"testing"
	"time"

	"github.com/go-text/typesetting/font"
)

// The UI's sans-serif is the menu bar's San Francisco, at the weight
// asked for, not fontscan's Verdana.
func TestSystemUI(t *testing.T) {
	s := New(256, nil)
	start := time.Now()
	s.loadSystemUI()
	t.Logf("San Francisco added in %v", time.Since(start))
	coords := map[font.Weight]string{}
	for _, w := range []font.Weight{font.WeightNormal, font.WeightBold} {
		fm, err := s.fontMap("sans-serif", w, false)
		if err != nil {
			t.Fatal(err)
		}
		f := fm.ResolveFace('J')
		if f == nil {
			t.Fatal("no face for J")
		}
		if fam := fm.FontLocation(f.Font).File; s.sysUI != 1 {
			t.Skipf("no San Francisco here (got %s)", fam)
		}
		if !s.isSystemUI(f) {
			t.Errorf("weight %v: J from %+v, want San Francisco", w, fm.FontLocation(f.Font))
		}
		coords[w] = fmtCoords(f.Coords())
	}
	t.Logf("loaded in %v", time.Since(start))
	if coords[font.WeightNormal] == coords[font.WeightBold] {
		t.Errorf("regular and bold the same instance: %v", coords)
	}
}

func (s *System) isSystemUI(f *font.Face) bool {
	for _, a := range s.added[systemUI] {
		if a.face == f || a.face.Font == f.Font {
			return true
		}
	}
	return false
}

func fmtCoords(c any) string { return fmt.Sprint(c) }
