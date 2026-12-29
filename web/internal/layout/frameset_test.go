package layout

import (
	"fmt"
	"strings"
	"testing"
)

// Frames are sized as Chrome sizes them (all recorded, in a window 500 by
// 300).
func TestFrameSizes(t *testing.T) {
	for _, c := range []struct {
		cols string
		bar  int
		want string
	}{
		{"100,*,2*", 6, "100 129 259"},
		{"100,*,2*", 0, "100 133 267"},
		{"50%,50%", 6, "247 247"},
		{"20%,20%", 6, "247 247"},
		{"100,100", 6, "247 247"},
		{"400,400", 6, "247 247"},
		{"400,80%,*", 6, "400 88 0"},
		{"33%,33%,33%", 6, "162 162 164"},
		{"0,*", 6, "0 494"},
		{"-5,*", 6, "0 494"},
		{"0*,1*", 6, "247 247"},
		{"a,*", 6, "0 494"},
		{" 100 , * , ", 6, "100 194 194"},
		{"100,*,", 6, "100 394"},
		{"100.7,*", 6, "100 394"},
		{"100px,*", 6, "100 394"},
		{"12.5%,*", 6, "61 433"},
		{"1.5*,*", 6, "247 247"},
		{"", 6, "500"},
		{"4294967227%,*", 6, "494 0"},
		{"4294967227,*", 6, "494 0"},
		{"1*,100,20%,3*", 6, "71 100 96 215"},
		{"1,2,3", 6, "81 162 245"},
		{"100 200 *", 6, "500"},
	} {
		ts := frameTracks(c.cols)
		got := strings.Trim(fmt.Sprint(frameSizes(ts, 500-c.bar*(len(ts)-1))), "[]")
		if got != c.want {
			t.Errorf("%q: %s, want %s", c.cols, got, c.want)
		}
	}
}

// A frameset fills the window, framesets in it their part, and bars are as
// thick as border and frameborder say.
func TestFrameset(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{`<frameset rows="50,*"><frame id=a><frameset cols="30%,*"><frame id=b style="display:none"><frame id=c></frameset></frameset>`,
			"0,0,500,50 0,56,148,544 154,56,346,544"},
		{`<frameset rows="50,*" border=0><frame id=a><frameset cols="30%,*" border=4><frame id=b><frame id=c></frameset></frameset>`,
			"0,0,500,50 0,50,148,550 152,50,348,550"},
		{`<frameset cols="*,*" frameborder=no border=5><frame id=a><frame id=b><frame id=c></frameset>`,
			"0,0,250,600 250,0,250,600 0,0,0,0"},
	} {
		p, doc := lay(t, "<html>"+c.src+"</html>", 500)
		var got []string
		for _, id := range []string{"a", "b", "c"} {
			r, _ := p.RectOf(doc.ByID(id))
			got = append(got, fmt.Sprintf("%g,%g,%g,%g", r[0], r[1], r[2], r[3]))
		}
		if g := strings.Join(got, " "); g != c.want {
			t.Errorf("%s:\n %s, want\n %s", c.src, g, c.want)
		}
		if p.Height != 600 {
			t.Errorf("%s: the page is %g high", c.src, p.Height)
		}
	}
}
