package web

import "testing"

// Values read back as Chrome 159 has them.
func TestValueTexts(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><style>
#p { accent-color: rgb(20, 20, 20) }
#c { accent-color: rgb(250, 250, 10); color: AccentColorText; background-color: AccentColor }
</style><div id=p><div id=c></div><div id=e></div></div>`), "https://e.com/")
	eval(t, z, `var said = (p, v) => { e.style.cssText = ""; e.style.setProperty(p, v); return e.style.getPropertyValue(p) };
var comp = (p, v) => { said(p, v); return getComputedStyle(e).getPropertyValue(p) };
var mid = (p, a, b, k) => { e.style.cssText = ""; let x = e.animate([{[p]: a}, {[p]: b}], {duration: 1000, easing: k || "linear"}); x.pause(); x.currentTime = 500; let v = getComputedStyle(e)[p]; x.cancel(); return v }; ""`)
	for _, c := range [][2]string{
		{`said("display", "flow list-item")`, "list-item"},
		{`said("display", "list-item flow-root")`, "flow-root list-item"},
		{`said("display", "flex block")`, "flex"},
		{`comp("display", "inline list-item")`, "inline list-item"},
		{`said("cursor", "url(a.png) 1, pointer")`, ""},
		{`said("cursor", "nonsense")`, ""},
		{`comp("cursor", "url(https://e.com/a.png) 1 2, pointer")`, `url("https://e.com/a.png") 1 2, pointer`},
		{`said("outline-color", "invert")`, ""},
		{`said("overflow-clip-margin", "0px content-box")`, "content-box"},
		{`said("scroll-snap-type", "x proximity")`, "x"},
		{`comp("scroll-marker-group", "after")`, "after links"},
		{`said("inset-block", "inherit auto")`, ""},
		{`said("scroll-snap-align", "end end")`, "end"},
		{`comp("letter-spacing", "10.4375px")`, "10.4375px"},
		{`getComputedStyle(c).color + getComputedStyle(c).backgroundColor`, "rgb(0, 0, 0)rgb(250, 250, 10)"},
		{`comp("color", "AccentColor") + comp("color", "AccentColorText")`, "rgb(20, 20, 20)rgb(255, 255, 255)"},
		{`mid("minWidth", "0px", "100px", "cubic-bezier(0, -5, 1, -5)")`, "0px"},
		{`mid("textIndent", "10px hanging", "20px hanging")`, "15px hanging"},
		{`mid("textIndent", "10px hanging", "20px")`, "20px"},
		{`mid("aspectRatio", "auto 1 / 1", "auto 4 / 1")`, "auto 2 / 1"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %q, want %q", c[0], got, c[1])
		}
	}
}
