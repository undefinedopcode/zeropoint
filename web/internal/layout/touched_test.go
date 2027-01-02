package layout

import (
	"strings"
	"testing"
)

// A box is hit in every pixel any of it is in; text and inline boxes, in
// those nearest (Chrome's).
func TestHitAtFractionsOfPixels(t *testing.T) {
	for _, c := range []struct {
		html   string
		x0, x1 float32
	}{
		{`<div id=a style="margin-left:10.5px;width:20px;height:20px">`, 10, 30},
		{`<div id=a style="margin-left:10.5px;width:0;height:20px">`, -1, -1},
		{`<div id=a style="margin-left:10.75px;width:20.5px;height:20px">`, 10, 31},
		{`<div id=a style="margin-left:10px;width:20px;height:20px">`, 10, 29},
		{`<i style="padding-left:10.5px"></i><span id=a><img style="width:20px;height:9px"></span>x`, 10, 30},
		{`<span id=a style="margin-left:10.5px;padding-right:20px;line-height:20px"></span>x`, 11, 30},
	} {
		p, _ := lay(t, `<body style="margin:0;font-size:16px">`+c.html, 300)
		x0, x1 := float32(-1), float32(-1)
		for x := float32(0); x < 60; x++ {
			if n, _ := p.Hit(x, 8, 0); n != nil && (n.Attr("id") == "a" || n.Tag == "img") {
				if x0 < 0 {
					x0 = x
				}
				x1 = x
			}
		}
		if c.x1 == 30 && !strings.Contains(c.html, "<i") && !strings.Contains(c.html, "<span") { // (the pixel is from the point, not a whole one)
			if n, _ := p.Hit(30.6, 8, 0); n != nil && n.Attr("id") == "a" {
				t.Errorf("%s: hit at 30.6", c.html)
			}
		}
		if x0 != c.x0 || x1 != c.x1 {
			t.Errorf("%s: hit from %v to %v, want %v to %v", c.html, x0, x1, c.x0, c.x1)
		}
	}
}
