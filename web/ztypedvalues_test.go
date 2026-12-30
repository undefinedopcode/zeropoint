package web

import (
	"strings"
	"testing"
)

// Typed values as Chrome gives them (recorded from Chrome 159): which are
// lists, which are text, how sums are read, and what's refused.
func TestTypedValues(t *testing.T) {
	z := scripted(t, onePage(`<body><div id=d></div><script>
function show(x) { return x == null ? String(x) : x.constructor.name + " " + x }
function said(p, v) { d.style.cssText = ""; d.style.setProperty(p, v);
  return d.attributeStyleMap.getAll(p).map(show).join(" ; ") + " | " + d.computedStyleMap().getAll(p).map(show).join(" ; ") }
function set(p, v) { d.style.cssText = ""; try { d.attributeStyleMap.set(p, v); return d.style.cssText } catch (e) { return e.name } }
</script></body>`), "https://e.com/")
	for _, c := range [][2]string{
		{`said("transition-duration", "1s, 2s")`, "CSSUnitValue 1s ; CSSUnitValue 2s | CSSUnitValue 1s ; CSSUnitValue 2s"},
		{`said("font-family", "a, serif")`, "CSSStyleValue a, serif | CSSStyleValue a, serif"},
		{`said("align-items", "center")`, "CSSStyleValue center | CSSStyleValue center"},
		{`said("flex-basis", "content")`, "CSSKeywordValue content | CSSKeywordValue content"},
		{`said("animation-duration", "auto")`, "CSSKeywordValue auto | CSSKeywordValue auto"},
		{`said("width", "calc(1px + 2% + 3px)")`, "CSSMathSum calc(2% + 4px) | CSSMathSum calc(2% + 4px)"},
		{`said("aspect-ratio", "2")`, "CSSStyleValue 2 / 1 | CSSStyleValue 2 / 1"},
		{`set("align-items", new CSSKeywordValue("center"))`, "TypeError"},
		{`set("color", new CSSKeywordValue("red"))`, "TypeError"},
		{`set("color", new CSSKeywordValue("inherit"))`, "color: inherit;"},
		{`set("width", CSS.px(-3))`, "width: calc(-3px);"},
		{`set("width", CSS.s(3))`, "TypeError"},
		{`CSSStyleValue.parseAll("transition-duration", "1s, 2s").length`, "2"},
		{`String(new CSSKeywordValue(" a b"))`, `\ a\ b`},
		{`JSON.stringify(CSSNumericValue.parse("calc(1px + 2%)").type())`, `{"length":1,"percentHint":"length"}`},
		{`String(CSS.px(1).add(CSS.em(2)))`, "calc(1px + 2em)"},
		{`String(new CSSTransformValue([new CSSPerspective(CSS.px(0))]).toMatrix().m34)`, "-1"},
		{`document.createElement("p").computedStyleMap().size`, "0"},
		{`[...d.computedStyleMap().keys()][0]`, "accent-color"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}
}

// Calculations out of a property's range are clamped to it; the same
// numbers written plainly make the declaration invalid. url()s take their
// modifiers, each once.
func TestClampedAndModified(t *testing.T) {
	z := scripted(t, onePage(`<body><div id=d></div><script>
function said(p, v) { d.style.cssText = ""; d.style.setProperty(p, v); return d.style.getPropertyValue(p) + " | " + getComputedStyle(d).getPropertyValue(p) }
</script></body>`), "https://e.com/")
	for _, c := range [][2]string{
		{`said("tab-size", "-1")`, " | 8"},
		{`said("line-height", "calc(-1)")`, "calc(-1) | 0px"},
		{`said("padding-left", "calc(-3%)")`, "calc(-3%) | 0px"},
		{`said("scroll-margin-top", "-4px")`, "-4px | -4px"},
		{`said("scale", "2 2")`, "2 | 2"},
		{`said("page", "Big")`, "Big | Big"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}
	got := eval(t, z, `said("background-image", 'url("a" cross-origin(anonymous) integrity("x"))').split(" | ")[0]`)
	if !strings.Contains(got, "cross-origin(anonymous) integrity(\"x\")") {
		t.Errorf("url modifiers: %q", got)
	}
	if got := eval(t, z, `said("background-image", 'url("a" foo(b))')`); got != " | none" {
		t.Errorf("an unknown modifier: %q", got)
	}
}

// @namespace only counts before the rules, and never inside a group.
func TestNamespacePlacement(t *testing.T) {
	z := scripted(t, onePage(`<style>@supports (color: red) { @namespace "http://x/"; p { color: rgb(1, 2, 3) } }
b {} @namespace "http://y/"; i { color: rgb(4, 5, 6) }</style><p id=p>a<i id=i>b</i>`), "https://e.com/")
	if got := eval(t, z, `getComputedStyle(p).color + getComputedStyle(i).color`); got != "rgb(1, 2, 3)rgb(4, 5, 6)" {
		t.Errorf("got %q", got)
	}
}
