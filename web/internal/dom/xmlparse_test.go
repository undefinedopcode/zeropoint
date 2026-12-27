package dom

import (
	"strings"
	"testing"
)

func TestParseXML(t *testing.T) {
	src := `<?xml version="1.0"?>
<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Strict//EN" "http://www.w3.org/TR/xhtml1/DTD/xhtml1-strict.dtd">
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:s="http://www.w3.org/2000/svg" xmlns:x="http://e.com/x"><body id="b">
<s:svg viewBox="0 0 1 1"><s:g x:Foo="1" xml:lang="en"/></s:svg><?pi data?><!--c--><Mixed>a&amp;b&nbsp;</Mixed></body></html>`
	d, err := ParseXML(strings.NewReader(src), "application/xhtml+xml")
	if err != nil {
		t.Fatal(err)
	}
	dt := d.Root.FirstChild
	if dt.Type != DoctypeNode || dt.Data != "html" || dt.Attr("public") != "-//W3C//DTD XHTML 1.0 Strict//EN" {
		t.Errorf("doctype %+v", dt)
	}
	h := d.DocumentElement()
	if h.Namespace != "" || h.Tag != "html" || !d.IsXML {
		t.Errorf("root %q %q", h.Namespace, h.Tag)
	}
	b := d.ByID("b")
	svg := b.FirstElement()
	if svg.Namespace != "svg" || svg.Prefix != "s" || svg.QName() != "s:svg" || svg.Attr("viewBox") != "0 0 1 1" {
		t.Errorf("svg %q %q %q", svg.Namespace, svg.Prefix, svg.Attrs)
	}
	g := svg.FirstElement()
	if i := g.AttrIndexNS("http://e.com/x", "Foo"); i < 0 || g.Attrs[i].Name != "x:Foo" {
		t.Errorf("g attrs %+v", g.Attrs)
	}
	if g.AttrIndexNS(NSXML, "lang") < 0 {
		t.Errorf("xml:lang %+v", g.Attrs)
	}
	var kinds []NodeType
	for k := svg.Next; k != nil; k = k.Next {
		kinds = append(kinds, k.Type)
	}
	m := b.LastChild
	if len(kinds) != 3 || kinds[0] != ProcessingInstructionNode || kinds[1] != CommentNode || m.Tag != "Mixed" || m.Namespace != "" || m.FirstChild.Data != "a&b " {
		t.Errorf("kinds %v, last %q %q", kinds, m.Tag, m.FirstChild.Data)
	}
	for _, bad := range []string{``, `<a>`, `<a><b></a>`, `<p:a/>`, `<a x="1" x="2"/>`, `<a/><b/>`, `<a b=c/>`, `x<a/>`, `<x> <!CDATA[ y ]]></x>`, `<x/><!DOCTYPE x>`} {
		if _, err := ParseXML(strings.NewReader(bad), "application/xml"); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

// HTML's named entities are XHTML doctypes' only: any other document
// using one isn't well formed.
func TestXMLEntities(t *testing.T) {
	const strict = `<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Strict//EN" "http://www.w3.org/TR/xhtml1/DTD/xhtml1-strict.dtd">`
	for _, c := range []struct {
		src, want string
		ok        bool
	}{
		{strict + `<p>&nbsp;&nLt;&amp;</p>`, "\u00a0\u226a\u20d2&", true},
		{`<!DOCTYPE html><p>&nbsp;</p>`, "", false},
		{`<p>&eacute;</p>`, "", false},
		{`<p>&lt;&#233;</p>`, "<é", true},
	} {
		d, err := ParseXML(strings.NewReader(c.src), "application/xhtml+xml")
		if (err == nil) != c.ok {
			t.Errorf("%s: %v", c.src, err)
		} else if err == nil && d.DocumentElement().TextContent() != c.want {
			t.Errorf("%s: %q, want %q", c.src, d.DocumentElement().TextContent(), c.want)
		}
	}
}
