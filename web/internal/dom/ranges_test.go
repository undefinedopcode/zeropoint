package dom

import "testing"

// Live ranges move as the tree changes: text replaced, split, merged;
// nodes inserted and removed.
func TestLiveRanges(t *testing.T) {
	d, _ := ParseString(`<p id=p>hello<b>x</b>world</p>`)
	p := d.ByID("p")
	hello := p.FirstChild
	r := NewRange(hello)
	r.Set(hello, 3, p, 3) // "hel|lo<b>x</b>world|"
	hello.ReplaceData(0, 2, "J")
	if r.SC != hello || r.SO != 2 {
		t.Fatalf("after replace: %v %d", r.SC, r.SO)
	}
	rest := hello.SplitText(1) // "J" "llo"
	if r.SC != rest || r.SO != 1 || r.EC != p || r.EO != 4 {
		t.Fatalf("after split: start %q %d, end %d", r.SC.Data, r.SO, r.EO)
	}
	p.Normalize(func() {})
	if r.SC != hello || r.SO != 2 || r.EO != 3 {
		t.Fatalf("after normalize: start %q %d, end %d", r.SC.Data, r.SO, r.EO)
	}
	b := hello.Next
	p.RemoveChild(b)
	if r.EC != p || r.EO != 2 {
		t.Fatalf("after remove: end %d", r.EO)
	}
	p.InsertBefore(d.NewText("!"), hello)
	if r.SC != hello || r.EO != 3 {
		t.Fatalf("after insert: end %d", r.EO)
	}
}
