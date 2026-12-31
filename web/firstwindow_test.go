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

// A window that began with nowhere to go gets another for the page it's
// sent to later: what was put on the first isn't there (Chrome 159's).
func TestFirstWindowNowhere(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://a.test/": `<!doctype html><body><script>
var out = [], hits = 0, done = "";
async function frame(name, make, then) {
	hits = 0;
	var f = document.createElement("iframe"); make(f); document.body.append(f);
	var w = f.contentWindow; w.mark = 1; w.onload = () => hits++;
	if (then) then(f);
	while (!f.contentWindow.isPage) await new Promise(r => setTimeout(r, 5));
	await new Promise(r => setTimeout(r, 20));
	out.push(name + " " + f.contentWindow.mark + " " + hits);
}
(async function () {
	await frame("src", f => f.src = "/p.html");
	await frame("none", f => 0, f => f.src = "/p.html");
	await frame("empty", f => f.src = "", f => f.src = "/p.html");
	await frame("blank", f => f.src = "about:blank", f => f.contentWindow.location = "/p.html");
	await frame("fragment", f => f.src = "about:blank#x", f => f.src = "/p.html");
	done = out.join(" | ");
})();
</script>`,
		"https://a.test/p.html": `<!doctype html><script>var isPage = 1</script>`,
	}}, "https://a.test/")
	waitEval(t, z, `done`)
	if got, want := eval(t, z, `done`), "src 1 1 | none undefined 0 | empty undefined 0 | blank undefined 0 | fragment 1 1"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
