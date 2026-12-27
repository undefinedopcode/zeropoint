package web

import (
	_ "embed"
	"strings"
	"testing"
)

//go:embed testdata/cssom/rules.html
var cssomRulesPage string

// Chrome's answers for that page.
//
//go:embed testdata/cssom/rules.txt
var cssomRulesWant string

// Rules of every kind have the parts and the text Chrome gives them.
func TestCSSOMRules(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://e.com/": cssomRulesPage}}, "https://e.com/")
	if got := eval(t, z, `out.textContent`); got != strings.TrimRight(cssomRulesWant, "\n") {
		t.Errorf("got\n%s", got)
	}
}

// CSSOM's objects as Chrome has them: live lists, media lists that can be
// changed, and rules whose parts are accessors.
func TestCSSOMObjects(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style id=st>@media print, (min-width: 10px) { i { color: red } }
@keyframes k { from { top: 0 } 50% { top: 1px } } @counter-style c { system: cyclic; symbols: "a" } p { color: red }
@font-face { font-family: F; src: url(x) }</style><i id=i>x</i>`), "https://e.com/")
	for _, c := range [][2]string{
		{`var s = st.sheet, l = s.cssRules; [document.styleSheets === document.styleSheets, document.styleSheets[0] === s, l === s.cssRules, String(l), [...l].length, Array.isArray(l), Object.keys(l[3])].join()`,
			"true,true,true,[object CSSRuleList],5,false,"},
		{`var m = l[0]; getComputedStyle(i).color + (m.media.deleteMedium("(min-width:10px)"), getComputedStyle(i).color) + m.conditionText + m.media.length`, "rgb(255, 0, 0)rgb(0, 0, 0)print1"},
		{`m.media.appendMedium("(min-width:  5px)"); getComputedStyle(i).color + m.media + (m.media.mediaText = "foo bar, print", m.media)`, "rgb(255, 0, 0)print, (min-width: 5px)not all, print"},
		{`var k = l[1]; k.appendRule("to { top: 2px }"); k.name = "zz"; k[0].keyText = "10%"; k.deleteRule("50%"); k.length + k.cssText + k.findRule("to").keyText`, "2@keyframes zz { \n  10% { top: 0px; }\n  100% { top: 2px; }\n}100%"},
		{`var n = l[2]; n.suffix = "'x'"; n.pad = "bad"; n.system = "numeric"; n.name = "none"; n.cssText`, `@counter-style c { system: cyclic; symbols: "a"; suffix: "x"; }`},
		{`l[4].style.setProperty("font-family", "G"); l[4].cssText`, `@font-face { font-family: G; src: url("x"); }`},
		{`var p = l[3]; p.style = "color: green"; s.deleteRule(3); [p.cssText, p.parentStyleSheet, l.length].join()`, "p { color: green; },,4"},
		{`try { s.insertRule("@import url(x)", 1) } catch (e) { e.name }`, "HierarchyRequestError"},
		{`try { CSSRule.prototype.cssText } catch (e) { e.name }`, "TypeError"},
		{`Object.getPrototypeOf(CSSStyleSheet) === StyleSheet && s instanceof StyleSheet`, "true"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s:\n%s, not %s", c[0], got, c[1])
		}
	}
}
