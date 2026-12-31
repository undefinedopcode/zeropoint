package xmlent

import (
	"maps"
	"strings"
	"testing"
)

func TestDeclared(t *testing.T) {
	for in, want := range map[string]map[string]string{
		`DOCTYPE svg`:                     nil,
		`DOCTYPE foo [ <!ENTITY x "y"> ]`: {"x": "y"},
		`DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.0//EN" "http://w/svg10.dtd" [
			<!-- <!ENTITY no "1"> --><!ENTITY ns_svg "http://www.w3.org/2000/svg">
			<!ELEMENT a (b|c)*><!ATTLIST a x CDATA ">"> <?pi ]>?> %pe; <!ENTITY % pe "z">
			<!ENTITY st0 'fill:&#35;f&#x30;0;'><!ENTITY st0 "again"><!ENTITY both "&st0;&amp;">
			<!ENTITY far SYSTEM "x.xml"><!ENTITY tag "<b/>"><!ENTITY none "&far;">
		]`: {"ns_svg": "http://www.w3.org/2000/svg", "st0": "fill:#f00;", "both": "fill:#f00;&"},
	} {
		if got := Declared(in); !maps.Equal(got, want) {
			t.Errorf("%s: %q, not %q", in, got, want)
		}
	}
	// (a billion laughs)
	s := `DOCTYPE a [<!ENTITY a0 "ha">`
	for i := range 20 {
		s += `<!ENTITY a` + string(rune('1'+i)) + ` "` + strings.Repeat(`&a`+string(rune('0'+i))+`;`, 10) + `">`
	}
	n := 0
	for _, v := range Declared(s + "]") {
		n += len(v)
	}
	if n > most || n < 1000 {
		t.Error("they come to", n)
	}
}
