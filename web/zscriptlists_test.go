package web

import "testing"

// Lists' items are made as they're read, and a query's answer is kept
// only while the document's unchanged.
func TestScriptQueriesKept(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><div id=r><p class=a>1</p><p>2</p><input type=checkbox id=c></div>`), "https://e.com/")
	js := `var r = document.getElementById("r"), out = [];
var q = () => r.querySelectorAll("p.a").length + "/" + r.getElementsByClassName("a").length + "/" + r.getElementsByTagName("p").length + "/" + (r.querySelector(".a") ? r.querySelector(".a").textContent : "-");
out.push(q());
r.children[1].className = "a"; out.push(q());
var p = document.createElement("p"); p.className = "a"; p.textContent = "3"; r.prepend(p); out.push(q());
r.removeChild(p); r.children[0].removeAttribute("class"); out.push(q());
out.push(r.querySelectorAll(":checked").length); document.getElementById("c").checked = true; out.push(r.querySelectorAll(":checked").length);
var l = r.querySelectorAll("p"); out.push(l !== r.querySelectorAll("p"), l[0] === r.querySelectorAll("p")[0], Object.keys(l).join(","), l[5] === undefined);
out.join(" ")`
	if got, want := eval(t, z, js), "1/1/2/1 2/2/2/1 3/3/3/3 1/1/2/2 0 1 true true 0,1 true"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// classList, style and dataset are each the same object every time
// ([SameObject]), and follow the element.
func TestScriptSameObjects(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><div id=d class=a data-x=1 style="color: red"></div>`), "https://e.com/")
	js := `var d = document.getElementById("d"), c = d.classList, s = d.style, ds = d.dataset;
d.className = "b c"; d.setAttribute("style", "width: 5px"); d.dataset.y = "2";
[c === d.classList, s === d.style, ds === d.dataset, c.length, c.contains("b"), s.width, s.color === "", ds.x, d.getAttribute("data-y")].join()`
	if got, want := eval(t, z, js), "true,true,true,2,true,5px,true,1,2"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
