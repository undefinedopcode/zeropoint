package web

import (
	"strings"
	"testing"
)

// TestFontValues: font properties' values as Chrome 159 writes them, as
// specified and computed.
func TestFontValues(t *testing.T) {
	z := scripted(t, onePage(`<style id=st></style><div id=d></div>`), "https://e.com/")
	for _, c := range []struct{ decl, said, computed string }{
		{"font-palette:palette-mix(in srgb, light 10%, dark)", "palette-mix(in srgb, light 10%, dark 90%)", "palette-mix(in srgb, light 10%, dark 90%)"},
		{"font-palette:palette-mix(in hsl shorter hue, light 50%, --a 50%)", "palette-mix(in hsl, light, --a)", "palette-mix(in hsl, light, --a)"},
		{"font-palette:palette-mix(in srgb, light calc(10%), dark)", "palette-mix(in srgb, light calc(10%), dark)", "palette-mix(in srgb, light 10%, dark 90%)"},
		{"font-palette:palette-mix(light, dark)", "", "normal"},
		{"font-palette:palette-mix(in oklab, dark -10%, light)", "", "normal"},
		{"font-synthesis:style weight", "weight style", "weight style"},
		{"font-synthesis:position", "", "weight style small-caps"},
		{"font-size-adjust:ex-height 0.5", "0.5", "0.5"},
		{"font-size-adjust:0", "0", "0"},
		{"font-language-override:'ENG '", `"ENG"`, `"ENG"`},
		{"font-language-override:'ABCDE'", "", "normal"},
		{"font-variation-settings:'wght' 1, 'abcd' 2, 'wght' 3", `"wght" 1, "abcd" 2, "wght" 3`, `"abcd" 2, "wght" 3`},
		{"font-feature-settings:'liga' off, 'dlig' 1", `"liga" 0, "dlig"`, `"liga" 0, "dlig"`},
		{"font-variant:styleset(a, B) small-caps", "small-caps styleset(a, B)", "small-caps styleset(a, B)"},
		{"font-style:oblique 1rad", "oblique 1rad", "oblique 57.25deg"},
		{"font:italic oblique 10px serif", "", "16px serif"},
		{"font:normal normal normal normal normal 10px serif", "", "16px serif"},
		{"font:oblique 10deg 700.5 10px serif", "oblique 10deg 700.5 10px serif", "oblique 10deg 700.5 10px serif"},
	} {
		p, _, _ := strings.Cut(c.decl, ":")
		got := eval(t, z, "d.style.cssText=`"+c.decl+"`; d.style.getPropertyValue('"+p+"')+' | '+getComputedStyle(d).getPropertyValue('"+p+"')")
		if want := c.said + " | " + c.computed; got != want {
			t.Errorf("%s: %s\n\tnot %s", c.decl, got, want)
		}
	}
	for _, c := range [][2]string{
		{"@font-palette-values --p { font-family: 'a b', c; base-palette: 1; base-palette: x; override-colors: 0 #123 }",
			`@font-palette-values --p { font-family: "a b", c; base-palette: 1; override-colors: 0 rgb(17, 34, 51); }`},
		{"@font-palette-values --p { font-family: serif; base-palette: -1; override-colors: 0 currentcolor }", "@font-palette-values --p { }"},
		{"@font-palette-values p { }", "SyntaxError"},
		{"@font-feature-values bongo, 'Super b' { @styleset { q: 5; a: 1 2 } @swash { c: 1 } }",
			`@font-feature-values bongo, "Super b" { @swash { c: 1; } @styleset { q: 5; a: 1 2; } }`},
		{"@font-feature-values serif { }", "SyntaxError"},
		{"@font-face { font-width: 75% 125%; unicode-range: u+4??, u+41; src: url(b) format(woff), url(c) format(svg) }",
			`@font-face { unicode-range: U+400-4FF, U+41; src: url("b") format("woff"); font-stretch: 75% 125%; }`},
	} {
		got := eval(t, z, "(function(){try{st.sheet.insertRule(`"+c[0]+"`,0)}catch(e){return e.name}return st.sheet.cssRules[0].cssText})()")
		if got != c[1] {
			t.Errorf("%s:\n\t%s\n\tnot %s", c[0], got, c[1])
		}
	}
	// A quarter is dropped, not rounded, and curves are kept to the last digit.
	if got := eval(t, z, `(function(){var o=[],k;[[0.3],[0.6]].forEach(function(x){k=d.animate([{fontStyle:"normal",fontWeight:100},{fontStyle:"oblique 10deg",fontWeight:400}],{duration:100,easing:"cubic-bezier(0,"+(x[0]*8-1)/6+",1,"+(x[0]*8-1)/6+")"});k.pause();k.currentTime=50;var c=getComputedStyle(d);o.push(c.fontStyle+" "+c.fontWeight);k.cancel()});return o.join()})()`); got != "oblique 3deg 190,oblique 6deg 280" {
		t.Errorf("halfway: %s", got)
	}
}
