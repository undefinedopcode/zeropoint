package svg

import "testing"

// A <use> of another file's element (an icon sprite's: icons.svg#name) is
// drawn from that file, with its own ids and style rules, inheriting the
// <use>'s fill; one not there (yet) draws nothing.
func TestUseOtherFile(t *testing.T) {
	sprite, err := Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><style>.b { fill: #00f }</style>
<symbol id="half" viewBox="0 0 2 1"><rect width="1" height="1"/><rect class="b" x="1" width="1" height="1"/></symbol></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	d, err := Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="20" height="10" fill="#f00"><use xlink:href="/i/icons.svg#half"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	var asked []string
	d.Image = func(href string) *Picture {
		asked = append(asked, href)
		if href != "/i/icons.svg" {
			return nil
		}
		return &Picture{Doc: sprite, Key: "sprite"}
	}
	pix := d.Render(20, 10)
	if p := pixel(pix, 20, 4, 5); p != [4]byte{255, 0, 0, 255} {
		t.Errorf("inherited fill: %v", p)
	}
	if p := pixel(pix, 20, 15, 5); p != [4]byte{0, 0, 255, 255} {
		t.Errorf("the sprite's own rule: %v", p)
	}
	if len(asked) != 1 || asked[0] != "/i/icons.svg" {
		t.Errorf("asked for %q", asked)
	}
	d.Image = func(string) *Picture { return nil }
	if p := pixel(d.Render(20, 10), 20, 4, 5); p[3] != 0 {
		t.Errorf("not here yet, drawn: %v", p)
	}
}
