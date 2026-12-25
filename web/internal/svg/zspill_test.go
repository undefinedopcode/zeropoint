package svg

import "testing"

// A document's drawn with room for what it paints past its edges, and a
// stroke that doesn't scale is as wide however the shape is scaled.
func TestSpilling(t *testing.T) {
	parse := func(body string) *Doc {
		d, err := Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="28" height="28">` + body + `</svg>`))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	if _, room := parse(`<circle cx="14" cy="14" r="14"/>`).Spilling(28, 28); room != [4]int{} {
		t.Errorf("what fits has room %v", room)
	}
	d, room := parse(`<rect x="-10" y="-6" width="20" height="40"/>`).Spilling(28, 28)
	if room[0] < 6 || room[0] > 8 || room[1] != 0 || room[2] < 6 || room[2] > 8 || room[3] < 10 || room[3] > 12 {
		t.Fatalf("room %v", room)
	}
	w, h := 28+room[1]+room[3], 28+room[0]+room[2]
	pix := d.Render(w, h)
	alpha := func(x, y int) byte { return pix[((y+room[0])*w+x+room[3])*4+3] }
	for _, c := range []struct {
		x, y int
		ink  bool
	}{{-10, -6, true}, {-11, 0, false}, {9, 33, true}, {10, 10, false}, {0, 34, false}, {0, -7, false}} {
		if (alpha(c.x, c.y) == 255) != c.ink {
			t.Errorf("at %d, %d: alpha %d", c.x, c.y, alpha(c.x, c.y))
		}
	}
}

func TestFixedStroke(t *testing.T) {
	pix := render(t, `<path d="M0 500H1000" transform="scale(.04)" stroke="red" stroke-width="4" vector-effect="non-scaling-stroke"/>`, 40, 40, nil)
	rows := 0
	for y := range 40 {
		if pix[(y*40+20)*4+3] == 255 {
			rows++
		}
	}
	if rows != 4 {
		t.Errorf("the stroke is %d pixels wide, want 4", rows)
	}
}
