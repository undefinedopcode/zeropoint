package web

import "testing"

// A click is the nearest thing's that takes it, as Chrome 159 has it: a
// button with a form in a link submits it, one without leaves the link the
// click.
func TestNestedClicks(t *testing.T) {
	z := scripted(t, onePage(`<div id=T></div><input id=other type=checkbox>`), "https://e.com/")
	eval(t, z, `var did = (outer, inner) => {
		T.innerHTML = outer;
		var c = T.querySelector(".c"), t = document.createElement("template"), got = [];
		t.innerHTML = inner; c.append(t.content);
		T.onsubmit = e => { e.preventDefault(); got.push("submit " + (e.target.id || "inner")) };
		T.onreset = e => got.push("reset");
		other.checked = false; if (location.hash) history.replaceState(null, "", "/");
		T.querySelector(".x").click();
		if (location.hash) got.push(location.hash);
		for (var d of T.querySelectorAll("details")) if (d.open) got.push("open " + (d.id || "inner"));
		for (var i of T.querySelectorAll("input")) if (i.checked) got.push("check " + (i.id || "inner"));
		if (other.checked) got.push("check other");
		return got.join() }; 0`)
	link, sum, label, form := `<a href="#outer" class=c></a>`, `<details id=od><summary class=c></summary></details>`,
		`<label><input type=checkbox id=oc><span class=c></span></label>`, `<form id=of><button class=c></button></form>`
	for _, c := range []struct{ outer, inner, want string }{
		{link, `<button class=x>`, "#outer"},
		{link, `<form><button class=x></button></form>`, "submit inner"},
		{link, `<form><button type=reset class=x></button></form>`, "reset"},
		{link, `<button disabled class=x>`, ""},
		{link, `<button disabled><i class=x></i></button>`, "#outer"},
		{link, `<input type=checkbox class=x>`, "check inner"},
		{link, `<label for=other class=x>`, "check other"},
		{link, `<label class=x>`, "#outer"},
		{link, `<details><summary class=x></summary></details>`, "open inner"},
		{sum, `<button class=x>`, ""},
		{sum, `<input class=x>`, ""},
		{sum, `<i class=x></i>`, "open od"},
		{sum, `<audio controls class=x>`, "open od"},
		{sum, `<a href="#inner" class=x>`, "#inner"},
		{label, `<button class=x>`, ""},
		{label, `<p tabindex=0 class=x>`, "check oc"},
		{label, `<a href="#inner" class=x>`, "#inner"},
		{form, `<button type=button class=x>`, "submit of"},
		{form, `<button type=reset class=x>`, "reset"},
		{form, `<a href="#inner" class=x>`, "#inner"},
	} {
		if got := eval(t, z, "did(`"+c.outer+"`, `"+c.inner+"`)"); got != c.want {
			t.Errorf("%s in %s: %q, not %q", c.inner, c.outer, got, c.want)
		}
	}
}

// What's in a disabled fieldset's first legend isn't disabled.
func TestLegendControls(t *testing.T) {
	z := scripted(t, onePage(`<form id=f><fieldset disabled><legend><input id=a type=checkbox name=a><button id=b>x</button></legend>
		<legend><input id=c type=checkbox></legend><input id=d type=checkbox></fieldset></form>`), "https://e.com/")
	if got := eval(t, z, `var r = []; f.onsubmit = e => { e.preventDefault(); r.push("submit " + [...new FormData(f)]) };
		for (var x of [a, c, d]) { x.click(); r.push(x.id + x.checked) } b.click(); r.push(b.willValidate, d.willValidate); r.join()`); got != "atrue,cfalse,dfalse,submit a,on,true,false" {
		t.Error(got)
	}
}

// A click a button's child gets submits its form, though the page takes the
// child out as it hears of it.
func TestSubmitWithoutItsChild(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/": `<iframe name=w id=fr></iframe><form target=w action="/to"><button id=b><span id=out><i id=in>s</i></span></button></form>
<script>var log = []; onload = () => { fr.addEventListener("load", () => log.push(fr.contentDocument.body.textContent));
var c = document.getElementById("b"); c.addEventListener("click", () => document.getElementById("out").remove()); document.getElementById("in").click() }</script>`,
		"https://e.com/to?": `there`, "https://e.com/to": `there`,
	}}, "https://e.com/")
	if got := till(t, z, `log.join()`); got != "there" {
		t.Error(got)
	}
}
