package svg

import "testing"

// An image's root's background is under what's drawn, all over it; an
// <svg> in a page has its box's, not one of the drawing's.
func TestRootBackground(t *testing.T) {
	const at = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10" style="background%s"><rect x="0" width="5" height="10" fill="#00f" fill-opacity="0.5"/></svg>`
	for _, c := range []struct {
		say         string
		left, right [4]uint8
	}{
		{"-color:#f00", [4]uint8{127, 0, 128, 255}, [4]uint8{255, 0, 0, 255}},
		{":#f00", [4]uint8{127, 0, 128, 255}, [4]uint8{255, 0, 0, 255}},
		{":none", [4]uint8{0, 0, 128, 128}, [4]uint8{}},
	} {
		src := []byte(replaceOne(at, c.say))
		d, err := Parse(src)
		if err != nil {
			t.Fatal(err)
		}
		d.Whole = true
		pix := d.Render(20, 20)
		px := func(x int) (o [4]uint8) { copy(o[:], pix[(10*20+x)*4:]); return }
		if l, r := px(4), px(15); far(l, c.left) || far(r, c.right) {
			t.Errorf("background%s: %v and %v, want %v and %v", c.say, l, r, c.left, c.right)
		}
	}
}

func replaceOne(s, by string) string {
	for i := range s {
		if s[i] == '%' {
			return s[:i] + by + s[i+2:]
		}
	}
	return s
}

func far(a, b [4]uint8) bool {
	for i := range a {
		if d := int(a[i]) - int(b[i]); d > 2 || d < -2 {
			return true
		}
	}
	return false
}
