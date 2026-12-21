package web

import "testing"

// Nested style rules in the CSSOM: a style rule's cssRules (nested rules,
// with "& " made explicit, and declarations after them as
// CSSNestedDeclarations), insertRule and deleteRule restyling the page,
// and cssText serialized as Chrome does. (A compatibility checker tests
// nesting by a constructed sheet's cssRules[0].cssRules.length.)
func TestCSSNestingOM(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://i.test/": `<!doctype html><style id=st>.a{color:rgb(0,0,255); & .b{color:rgb(255,0,0)} margin-left:3px; .c &{color:green}}</style><div class=a id=a><span class=b id=b>b</span><i class=x id=x>x</i></div>`}}, "https://i.test/")
	got := eval(t, z, `var out = [], cs = function (id) { return getComputedStyle(document.getElementById(id)).color; };
var s = new CSSStyleSheet(); s.replaceSync('.a { & .b { color: red } }');
out.push(s.cssRules[0].cssRules.length, s.cssRules[0].cssText);
var r = document.getElementById('st').sheet.cssRules[0];
out.push([].map.call(r.cssRules, function (x) { return x.constructor.name + ':' + (x.selectorText || x.cssText); }).join(','));
out.push(r.style.length, cs('b'));
r.insertRule('.x{color:rgb(9,9,9)}', 1); out.push(r.cssRules[1].selectorText, cs('x'));
r.deleteRule(0); out.push(cs('b'));
try { r.insertRule('.y{}', 99); } catch (e) { out.push(e.name); }
out.join(' | ')`)
	want := ".a {\n  & .b { color: red; }\n}"
	want = "1 | " + want + " | CSSStyleRule:& .b,CSSNestedDeclarations:margin-left: 3px;,CSSStyleRule:.c & | 1 | rgb(255, 0, 0) | & .x | rgb(9, 9, 9) | rgb(0, 0, 255) | IndexSizeError"
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
