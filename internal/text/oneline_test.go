package text

import (
	"math/rand"
	"reflect"
	"testing"

	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/shaping"
)

// Text that isn't wrapped comes out as the line wrapper has it, whatever's
// in it, though it's not asked.
func TestOneLine(t *testing.T) {
	s := New(512, nil)
	parts := []string{"word ", "office ", "a\tb", "مرحبا ", "123 ", "שלום", "漢字かな", "  ", "-", "\u00ad", "\u200b", "e\u0301", "👩‍👩‍👧", "\u200f", "(x) ", "ก็", "\n", "\u2029"}
	rng := rand.New(rand.NewSource(1))
	n := 0
	for range 1500 {
		str := ""
		for range 1 + rng.Intn(12) {
			str += parts[rng.Intn(len(parts))]
		}
		st := Style{Size: 10 + float32(rng.Intn(20))/2, Exact: rng.Intn(2) == 0, Tab: rng.Intn(5), Dir: Dir(rng.Intn(3)), Weight: 400 + 300*font.Weight(rng.Intn(2))}
		runs := []Run{{End: len([]rune(str)), Style: st}}
		got := s.shapeRuns([]rune(str), runs, Wrap{}, 0, false)
		// (wrapped, where nothing's wide enough to be)
		want := s.shapeRuns([]rune(str), runs, Wrap{NoWrap: true, MaxWidth: 1 << 20, Ellipsis: true}, 0, false)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%q %+v:\n%+v\nnot\n%+v", str, st, got[0], want[0])
		}
		n++
	}
	if oneLine([]shaping.Output{{}}, []rune("a\u2028b")) || !oneLine([]shaping.Output{{Runes: shaping.Range{Count: 2}}}, []rune("ab")) {
		t.Error("oneLine")
	}
}
