package xpath

import (
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

const page = `<!doctype html><html><head><title>T</title></head><body>
<div id="a" class="x"><p>one</p><p lang="en">two <b>bold</b></p></div>
<div id="b"><span>3</span><span>4</span><!--c--></div>
<svg><circle r="1"/></svg>
</body></html>`

// show is a result as text: a node-set's nodes as names (#text and
// #comment for those, @name for an attribute), others as strings.
func show(v Value) string {
	ns, ok := v.([]Node)
	if !ok {
		return ToString(v)
	}
	var out []string
	for _, n := range ns {
		switch {
		case n.isAttr():
			out = append(out, "@"+n.N.Attrs[n.Attr].Name)
		case n.N.Type == dom.TextNode:
			out = append(out, "#text")
		case n.N.Type == dom.CommentNode:
			out = append(out, "#comment")
		case n.N.Type == dom.DocumentNode:
			out = append(out, "#document")
		case n.N.Type == dom.DoctypeNode:
			out = append(out, n.N.Data)
		default:
			out = append(out, n.N.Tag)
		}
	}
	return strings.Join(out, ",")
}

func TestXPath(t *testing.T) {
	d, err := dom.ParseString(page)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ expr, want string }{
		{"//p", "p,p"},
		{"//P", "p,p"},
		{"/HTML/BODY/DIV[2]/SPAN[last()]", "span"},
		{"string(//div[2]/span[last()])", "4"},
		{"count(//span)", "2"},
		{"//div[@id='b']/node()", "span,span,#comment"},
		{"//@*", "@id,@class,@lang,@id,@r"},
		{"//b/ancestor::*", "html,body,div,p"},
		{"//b/ancestor::*[1]", "p"},
		{"//span[1]/following::node()", "span,#text,#comment,#text,svg,circle,#text"},
		{"//span[2]/preceding::*", "head,title,div,p,p,b,span"},
		{"//span[2]/preceding-sibling::*[1]", "span"},
		{"//svg", ""},
		{"//*[local-name()='circle']", "circle"},
		{"sum(//span)", "7"},
		{"//span[. > 3]", "span"},
		{"//p[contains(., 'two')]/b", "b"},
		{"normalize-space('  a   b ')", "a b"},
		{"substring('12345', 1.5, 2.6)", "234"},
		{"substring('12345', 0, 3)", "12"},
		{"translate('bar', 'abc', 'ABC')", "BAr"},
		{"concat('a', 1, true())", "a1true"},
		{"1 div 0", "Infinity"},
		{"0.5 + 1", "1.5"},
		{"round(-0.5)", "0"},
		{"10 mod 3", "1"},
		{"id('a b')", "div,div"},
		{"//div[1] | //p", "div,p,p"},
		{"(//p)[2]/@lang", "@lang"},
		{"name(//div)", "div"},
		{"/", "#document"},
		{"//text()[. = '3']/..", "span"},
		{"count(//div[1]//text())", "3"},
		{"string-length('abc')", "3"},
		{"boolean(//nothing)", "false"},
		{"2 = //span", "false"},
		{"4 = //span", "true"},
		{"//span != 3", "true"},
		{"$x", ""},
		{"/node()[1]", "html"},
		{"count(/node())", "2"},
		{"string(123456789)", "1.23457e+8"},
		{"string(1000000)", "1.00000e+6"},
		{"string(999999)", "999999"},
		{"string(0.000001)", "0.000001"},
		{"string(0.0000001)", "1.00000e-7"},
		{"string(1 div 3)", "0.333333"},
		{"string(-1.5)", "-1.5"},
		{"string(99999.95)", "99999.9"},
		{"string-length('\U0001F600')", "2"},
		{"number('1e3')", "NaN"},
		{"number(' .5 ')", "0.5"},
	} {
		x, err := Compile(c.expr)
		if err != nil {
			t.Errorf("%s: %v", c.expr, err)
			continue
		}
		v, err := x.Eval(Of(d.Root), nil)
		if err != nil {
			t.Errorf("%s: %v", c.expr, err)
			continue
		}
		if got := show(v); got != c.want {
			t.Errorf("%s = %q, want %q", c.expr, got, c.want)
		}
	}
	for _, bad := range []string{"[", "a/", "//", "foo(", "1 +", "child::", "1e3", "nope()", "a[1", "@", "a::b"} {
		if _, err := Compile(bad); err == nil {
			t.Errorf("%s: compiled", bad)
		}
	}
	x, _ := Compile("//x:a")
	if _, err := x.Eval(Of(d.Root), nil); err == nil || !strings.Contains(err.Error(), "unresolvable") {
		t.Errorf("unresolved prefix: %v", err)
	}
}
