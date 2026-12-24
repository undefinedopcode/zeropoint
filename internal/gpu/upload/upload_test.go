package upload

import (
	"testing"
	"time"
)

func TestPace(t *testing.T) {
	var p Pace
	var got int
	slow := func(y, n int) {
		if y != got {
			t.Fatalf("row %d after %d", y, got)
		}
		got += n
		time.Sleep(3 * time.Millisecond)
	}
	const row = 1 << 18 // four to a slice
	p.Begin()
	at := p.Rows(0, 18, row, slow)
	if at != 8 || !p.Late {
		t.Errorf("the first frame got to %d, late %v", at, p.Late)
	}
	if n := p.Rows(0, 5, row, func(int, int) { t.Error("no time left for another") }); n != 0 {
		t.Errorf("another got to %d", n)
	}
	for frames := 1; at < 18; frames++ {
		p.Begin()
		if at = p.Rows(at, 18, row, slow); frames > 3 {
			t.Fatal("never done")
		}
	}
	if p.Late || got != 18 {
		t.Errorf("done, but late %v, %d rows", p.Late, got)
	}
	p.Whole = true
	p.Begin()
	got = 0
	if at = p.Rows(0, 40, row, slow); at != 40 || p.Late {
		t.Errorf("a whole one got to %d", at)
	}
}

func TestPreview(t *testing.T) {
	for _, c := range [][4]int{{2000, 1500, 125, 93}, {1, 5000, 1, 125}, {100, 40, 100, 40}, {5000, 3, 125, 1}} {
		pix := make([]byte, c[0]*c[1]*4)
		for i := range pix {
			pix[i] = 7
		}
		w, h, s := Preview(c[0], c[1], pix)
		if w != c[2] || h != c[3] || len(s) != w*h*4 || s[len(s)-1] != 7 {
			t.Errorf("%v: %dx%d", c, w, h)
		}
	}
}
