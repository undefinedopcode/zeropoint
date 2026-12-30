package web

import (
	"testing"
)

// Selectors as Chrome has them: what's a rule, what matches what's typed,
// a media element's doings, :has() with :target and text.
func TestSelectorsAsChrome(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style id=s></style>
<input id=i placeholder=Name><label id=l>Name</label><input id=f type=file>
<div id=box><p id=in></p></div><div id=far><span id=t>x</span></div><a id=a href="#">up</a>
<select id=sel><option id=o>1</select><video id=v></video><div id=host class=h></div>`), "https://e.com/")
	z.Settle(testText, 800, 600, 100e6)
	eval(t, z, `var color = e => getComputedStyle(e).color, css = t => { s.textContent = t }, rules = t => { css(t); return Array.from(s.sheet.cssRules, r => r.selectorText).join(" | ") }; 0`)
	for _, c := range [][2]string{
		// What's a rule, and how it's written.
		{`rules("a{} [a=b c]{} [a='b' i i]{} #5a{} :nth-child(n- 1 2){} :blank{} ::foo{} a:hover,::foo{} b{}")`, "a | b"},
		{`rules(":is(a,!!, b){} *|*:hover{} ::-WebKit-X{} :nth-child(2n + 1){} [|a]{}")`, ":is(a, b) | :hover | ::-webkit-x | :nth-child(2n+1) | [a]"},
		{`rules("@namespace url(x); *|a{}")`, " | *|a"},
		{`rules("::file-selector-button:hover{} ::before:hover{} ::slotted(a b){} :host(a, b){}")`, "::file-selector-button:hover"},
		// A file button's :hover isn't always.
		{`css("::file-selector-button { color: rgb(1, 1, 1) } ::file-selector-button:hover { color: rgb(2, 2, 2) }"), getComputedStyle(f, "::file-selector-button").color`, "rgb(1, 1, 1)"},
		// What's typed is what :placeholder-shown goes by.
		{`css("label { color: rgb(1, 1, 1) } input:not(:placeholder-shown) + label { color: rgb(2, 2, 2) }"), color(l)`, "rgb(1, 1, 1)"},
		{`i.value = "x", color(l)`, "rgb(2, 2, 2)"},
		{`i.value = "", color(l)`, "rgb(1, 1, 1)"},
		{`i.dir = "auto", i.value = "\u05ea", i.matches(":dir(rtl)")`, "true"},
		// :has() with text, :target and an ancestor's disabled.
		{`css("#box { color: rgb(1, 1, 1) } #box:has(:empty) { color: rgb(2, 2, 2) } #far:not(:has(:target)) { color: rgb(3, 3, 3) } #far { color: rgb(4, 4, 4) } body:has(option:disabled) #host { color: rgb(5, 5, 5) }"), color(box)`, "rgb(2, 2, 2)"},
		{`in_ = document.getElementById("in"), in_.append("text"), color(box)`, "rgb(1, 1, 1)"},
		{`in_.firstChild.data = "", color(box)`, "rgb(2, 2, 2)"},
		{`color(far)`, "rgb(3, 3, 3)"},
		{`location.hash = "t", color(far)`, "rgb(4, 4, 4)"},
		{`sel.disabled = true, color(host)`, "rgb(5, 5, 5)"},
		// A media element's.
		{`[v.matches(":paused"), v.matches(":muted"), v.muted = true, v.matches(":muted"), v.play().catch(() => 0) && v.matches(":playing"), v.load(), v.matches(":paused")].join()`, "true,false,true,true,true,,true"},
		// A shadow host from inside its tree.
		{`css(""), r = host.attachShadow({mode: "open"}), r.innerHTML = "<style>:is(:not(:not(:host))) { color: rgb(6, 6, 6) } :not(.nope) { --no: 1 } :host:has(b) { --has: 1 }</style><b></b>", [color(host), getComputedStyle(host).getPropertyValue("--no"), getComputedStyle(host).getPropertyValue("--has")].join()`, "rgb(6, 6, 6),,1"},
		// Languages by their subtags.
		{`host.lang = "de-Latn-DE", [":lang(DE)", ":lang(de-DE)", ":lang(\\*-DE)", ":lang(d)"].map(x => host.matches(x)).join()`, "true,false,false,false"},
	} {
		if got := eval(t, z, `String((`+c[0]+`))`); got != c[1] {
			t.Errorf("%s\n got %s\nwant %s", c[0], got, c[1])
		}
	}
}

// A link to # is a move like any to a fragment: the hash changes, and the
// page hears.
func TestBareHashLink(t *testing.T) {
	z := scripted(t, onePage(`<a id=a href="#">up</a><p id=t>x</p><script>var heard = []; addEventListener("hashchange", e => heard.push(e.newURL))</script>`), "https://e.com/")
	z.Settle(testText, 400, 300, 50e6)
	eval(t, z, `location.hash = "t"; 0`)
	till(t, z, `heard.length > 0`)
	eval(t, z, `heard = []; a.click()`)
	if got := till(t, z, `heard.join()`); got != "https://e.com/#" {
		t.Errorf("got %q", got)
	}
}

// A handler that moves the focus as it's going somewhere: what was to have
// it doesn't.
func TestFocusTakenElsewhere(t *testing.T) {
	z := scripted(t, onePage(`<div id=w><input id=a><button id=b>b</button></div><button id=c>c</button><div id=r><p id=k tabindex=0><input id=i></p></div>`), "https://e.com/")
	z.Settle(testText, 400, 300, 50e6)
	if got := eval(t, z, `a.focus(); a.onblur = () => c.focus(); b.focus(); [document.activeElement.id, b.matches(":focus"), w.matches(":focus-within"), c.matches(":focus")].join()`); got != "c,false,false,true" {
		t.Error(got)
	}
	if got := eval(t, z, `var K = k; i.focus(); i.addEventListener("focusout", () => r.innerHTML = ""); K.focus(); [document.activeElement.tagName, K.matches(":focus-within"), r.matches(":focus-within")].join()`); got != "BODY,false,false" {
		t.Error(got)
	}
}
