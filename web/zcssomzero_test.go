package web

import "testing"

// A plain 0 that's a length is written 0px, one that's a number as it is.
// (Chrome's answers.)
func TestCSSOMZero(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://e.com/": `<p id=p>`}}, "https://e.com/")
	for _, c := range [][2]string{
		{"left:0", "left: 0px;"}, {"margin:0 auto", "margin: 0px auto;"}, {"border:0", "border: 0px;"},
		{"opacity:0", "opacity: 0;"}, {"z-index:0", "z-index: 0;"}, {"line-height:0", "line-height: 0;"}, {"flex-basis:0", "flex-basis: 0px;"},
		{"transform:translateX(0) rotate(0) scale(0)", "transform: translateX(0px) rotate(0deg) scale(0);"},
		{"box-shadow:inset 0 0 0 1px red", "box-shadow: red 0px 0px 0px 1px inset;"},
		{"grid-template-columns:0 repeat(2, minmax(0, 1fr))", "grid-template-columns: 0px repeat(2, minmax(0px, 1fr));"},
		{"background:0 0", "background: 0px 0px;"}, {"margin-inline-start:0", "margin-inline-start: 0px;"},
		{"filter:blur(0) opacity(0)", "filter: blur(0px) opacity(0);"}, {"--x:0", "--x: 0;"}, {"color:rgb(0,0,0)", "color: rgb(0, 0, 0);"},
	} {
		if got := eval(t, z, "p.style.cssText = '"+c[0]+"'; p.style.cssText"); got != c[1] {
			t.Errorf("%s: %s, want %s", c[0], got, c[1])
		}
	}
}
