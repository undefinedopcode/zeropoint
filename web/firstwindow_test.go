package web

import "testing"

// What's put on a frame's window before its page comes is there when it
// has (Chrome 159's answers), but not on another origin's page, nor on
// the page after.
func TestFirstWindowKept(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://a.test/": `<!doctype html><body><script>
var out = [];
function frame(src) {
	var f = document.createElement("iframe"); f.src = src; document.body.append(f);
	var w = f.contentWindow, gone = function () { out.push("removed"); };
	w.mark = 1; w.Array = w.Array;
	w.addEventListener("pagehide", function () { out.push("pagehide"); });
	w.onload = function () { out.push("onload"); };
	w.addEventListener("load", function () { out.push("listener"); });
	w.addEventListener("load", gone); w.removeEventListener("load", gone);
	return new Promise(function (r) { f.onload = function () { f.onload = null; r(f); }; });
}
var done = "";
(async function () {
	var f = await frame("/same.html");
	out.push("mark " + f.contentWindow.mark);
	var again = new Promise(function (r) { f.onload = r; });
	f.src = "/next.html"; await again;
	out.push("then " + f.contentWindow.mark);
	await frame("https://b.test/");
	done = out.join(" | ");
})();
</script>`,
		"https://a.test/same.html": `<!doctype html><script>parent.out.push("child sees " + window.mark)</script>`,
		"https://a.test/next.html": `<!doctype html>`,
		"https://b.test/":          `<!doctype html>`,
	}}, "https://a.test/")
	waitEval(t, z, `done`)
	if got, want := eval(t, z, `done`), "pagehide | child sees 1 | onload | listener | mark 1 | pagehide | then undefined | pagehide"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
