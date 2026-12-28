package layout

import "testing"

// Text whose case is changed keeps its places in the source: one character
// can become two, and two one.
func TestCaseSources(t *testing.T) {
	p, doc := lay(t, page+`<div id=a style="font:16px monospace;text-transform:uppercase">aßb</div>
<div id=b lang=el style="font:16px monospace;text-transform:uppercase">αά`+"ο\u0301"+`</div>
<div id=c style="font:16px monospace;width:2ch;text-transform:uppercase;word-break:break-all">aßb</div>`, 600)
	cw := p.BoxOf(doc.ByID("a")).Lines[0].Frags[0].W / 4
	f := &p.BoxOf(doc.ByID("a")).Lines[0].Frags[0]
	if f.Text != "ASSB" || f.SrcEnd != 3 {
		t.Errorf("%q to %d; want ASSB to 3", f.Text, f.SrcEnd)
	}
	for off, want := range []float32{0, 1, 3, 4} {
		if x := runeX(f, runeOf(f, int32(off))); !near(x, want*cw) {
			t.Errorf("offset %d is at %v; want %v", off, x, want*cw)
		}
	}
	if f := p.BoxOf(doc.ByID("b")).Lines[0].Frags[0]; f.Text != "ΑΑΟ" || f.SrcEnd != 4 {
		t.Errorf("%q to %d; want ΑΑΟ to 4", f.Text, f.SrcEnd)
	}
	if n := len(p.BoxOf(doc.ByID("c")).Lines); n != 2 {
		t.Errorf("%d lines; want 2", n)
	}
}
