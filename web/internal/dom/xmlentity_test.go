package dom

import (
	"strings"
	"testing"
)

// Entities a document's DOCTYPE declares, as drawing programs' SVG files
// do; and a DOCTYPE that's not well-formed.
func TestXMLOwnEntities(t *testing.T) {
	const svg = `<?xml version="1.0"?><!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.0//EN" "svg10.dtd" [
		<!ENTITY ns_svg "http://www.w3.org/2000/svg"><!ENTITY st0 "fill:#f00;"><!ENTITY who "World">]>
		<svg xmlns="&ns_svg;"><text style="&st0;stroke:none">Hello &who;</text></svg>`
	d, err := ParseXML(strings.NewReader(svg), "image/svg+xml")
	if err != nil {
		t.Fatal(err)
	}
	r := d.DocumentElement()
	if x := r.Find(func(n *Node) bool { return n.IsSVG("text") }); !r.IsSVG("svg") || x == nil || x.TextContent() != "Hello World" || x.Attr("style") != "fill:#f00;stroke:none" {
		t.Error("the entities weren't used:", r.Namespace, x)
	}
	for _, bad := range []string{`<!DOCTYPE a PUBLIC "x"><a/>`, `<a>&nope;</a>`, `<!DOCTYPE a [<!ENTITY x SYSTEM "f">]><a>&y;</a>`} {
		if _, err := ParseXML(strings.NewReader(bad), "text/xml"); err == nil {
			t.Error("taken:", bad)
		}
	}
}
