package web

import "testing"

// Inheriting one of the background's lists leaves the element its own
// images, as Chrome has it.
func TestBackgroundListInherited(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><body><style>p{background-image:linear-gradient(red,red)}</style>
<div style="background-size:25% 2em;font-size:20px"><p id=a style="background-size:inherit;font-size:10px"></p></div>
<div style="background-image:none,none;background-repeat:repeat-x,repeat-y"><p id=b style="background-repeat:inherit"></p></div>
<div style="background:linear-gradient(blue,blue) no-repeat"><p id=c style="background-image:inherit"></p></div>`), "https://e.com/")
	for _, c := range [][2]string{
		{"getComputedStyle(a).backgroundImage.includes('255, 0, 0')", "true"},
		{"getComputedStyle(a).backgroundSize", "25% 40px"},
		{"getComputedStyle(b).backgroundImage.includes('255, 0, 0')", "true"},
		{"getComputedStyle(b).backgroundRepeat", "repeat-x, repeat-y"},
		{"getComputedStyle(c).backgroundImage.includes('0, 0, 255')", "true"},
		{"getComputedStyle(c).backgroundRepeat", "repeat"},
	} {
		if got := eval(t, z, "String("+c[0]+")"); got != c[1] {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}
}
