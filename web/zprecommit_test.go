package web

import (
	"testing"
	"time"
)

// Navigations a page takes with a precommit handler stay where they are
// till it's done, can be sent elsewhere by it, and go nowhere if it fails
// or they're stopped. (What's told, and when, as recorded from Chrome.)
func TestPrecommitHandlers(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><a id=lk href="#link">l</a><script>
var N = navigation, r = [], L = s => r.push(s), S = ms => new Promise(f => setTimeout(f, ms));
["navigatesuccess", "navigateerror", "currententrychange"].forEach(t => N.addEventListener(t, () => L(t + location.hash + (N.transition ? "+" : ""))));
["popstate", "hashchange"].forEach(t => addEventListener(t, () => L(t)));
var out = [];
async function run(opts, go) {
	r = [];
	N.addEventListener("navigate", e => { L("navigate " + e.navigationType); if (opts) e.intercept(opts) }, {once: true});
	var p = go();
	L("after" + location.hash);
	if (p) { p.committed.then(() => L("committed"), e => L("no " + e.name)); p.finished.then(() => L("finished"), e => L("unfinished " + e.name)) }
	await S(40);
	out.push(r.join(" "));
}
var slow = f => ({ precommitHandler: async c => { L("pre" + location.hash); await S(1); if (f) await f(c) }, handler: async () => L("handler" + location.hash) });
onload = () => setTimeout(async () => {
	await run(null, () => N.navigate("#a"));
	await run(slow(), () => N.navigate("#b"));
	await run(slow(), () => { lk.click() });
	await run(slow(), () => { history.pushState(7, "", "#p") });
	out.push(JSON.stringify(history.state));
	await run(slow(), () => N.back());
	await run(slow(() => { throw new TypeError("x") }), () => N.navigate("#c"));
	await run(slow(), () => { var p = N.navigate("#d"); stop(); return p });
	await run(slow(c => c.redirect("#e", {state: 5, history: "replace"})), () => N.navigate("#f"));
	out.push(N.currentEntry.getState() + " " + N.entries().map(e => new URL(e.url).hash));
	done = out.join("\n");
}, 0);
</script>`), "https://e.com/")
	want := `navigate push currententrychange#a popstate after#a navigatesuccess#a committed finished hashchange
navigate push pre#a after#a currententrychange#b+ handler#b committed navigatesuccess#b+ finished
navigate push pre#b after#b currententrychange#link+ handler#link popstate navigatesuccess#link+
navigate push pre#link after#link currententrychange#p+ handler#p navigatesuccess#p+
7
after#p navigate traverse pre#p currententrychange#link+ handler#link popstate committed navigatesuccess#link+ finished
navigate push pre#link after#link navigateerror#link+ no TypeError unfinished TypeError
navigate push pre#link navigateerror#link+ after#link no AbortError unfinished AbortError
navigate push pre#link after#link currententrychange#e+ handler#e committed navigatesuccess#e+ finished
5 ,#a,#b,#e,#p`
	if got := till(t, z, `window.done || ""`); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A page is asked once about a navigation to another document, and a
// frame's going back can't be stopped.
func TestNavigateOnce(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/":  `<iframe id=f src="/a"></iframe>`,
		"https://e.com/a": `<!DOCTYPE html>a`, "https://e.com/b": `<!DOCTYPE html>b`,
	}}, "https://e.com/")
	till(t, z, `f.contentDocument.readyState == "complete" ? "y" : ""`)
	eval(t, z, `var log = [], w = f.contentWindow; w.navigation.onnavigate = e => log.push(e.navigationType + e.cancelable);
w.location.hash = "#x"; w.navigation.back().finished.then(() => { w.location.href = "/b" }); 1`)
	if got := till(t, z, `f.contentWindow.location.pathname == "/b" ? log.join() : ""`); got != "pushtrue,traversefalse,pushtrue" {
		t.Error(got)
	}
}

// An intercepted navigation to a fragment of nothing leaves no :target,
// however often the page is laid out after.
func TestInterceptedTargetStays(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><div id=a>a</div>`), "https://e.com/")
	z.Settle(testText, 400, 300, time.Second)
	eval(t, z, `navigation.navigate("#a"); 0`)
	z.Settle(testText, 400, 300, 100*time.Millisecond)
	if v := eval(t, z, `a.matches(":target")`); v != "true" {
		t.Fatal("not the target:", v)
	}
	eval(t, z, `var done; navigation.addEventListener("navigate", e => e.intercept({handler: async () => {}}), {once: true}); navigation.navigate("#none").finished.then(() => done = 1); 0`)
	turnTill(t, z, `done == 1`)
	eval(t, z, `document.body.append("more"); document.body.offsetHeight`)
	z.Settle(testText, 400, 300, 100*time.Millisecond)
	if v := eval(t, z, `a.matches(":target")`); v != "false" {
		t.Error("the old target is marked again")
	}
}

// A callback of a frame that's been taken out isn't run: what was to run
// it fails instead, as in Chrome.
func TestCallbacksOfGoneFrames(t *testing.T) {
	s := &site{pages: map[string]string{"https://e.com/f": `<p>f`, "https://e.com/": `<!doctype html><body><script>
var r = [], ran = 0;
async function gone() {
  const f = document.createElement("iframe"); f.src = "/f"; document.body.append(f);
  await new Promise(q => f.onload = q);
  const F = new f.contentWindow.Function("top.ran++; return Promise.resolve()");
  f.remove();
  return F;
}
const why = e => e instanceof Error ? e.message : "not an Error of this window's";
async function go() {
  for (const k of ["handler", "precommitHandler", "add"]) {
    const F = await gone();
    navigation.addEventListener("navigate", e => e.intercept(k == "add" ? {precommitHandler: c => { c.addHandler(F) }} : {[k]: F}), {once: true});
    const n = navigation.navigate("#" + k);
    await n.committed.then(() => r.push(k + " committed"), e => r.push(k + " " + why(e)));
    await n.finished.then(() => r.push(k + " finished"), e => r.push(k + " " + why(e)));
  }
  const F = await gone();
  for (const f of [() => document.createTreeWalker(document.body, -1, F).nextNode(), () => new Headers([["a", "b"]]).forEach(F)])
    try { f(); r.push("ran"); } catch (e) { r.push(why(e)); }
  scheduler.postTask(F).then(() => r.push("task ran"), e => r.push("task failed"));
  await scheduler.postTask(() => 0);
  await new Promise(q => setTimeout(q, 20));
  r.push(ran);
}
</script>`}}
	z := scripted(t, s, "https://e.com/")
	eval(t, z, `go().then(() => done = true, e => { r.push("" + e); done = true }); var done = false; 0`)
	turnTill(t, z, `done`)
	const no = "The provided callback is no longer runnable."
	want := "handler committed\nhandler " + no + "\nprecommitHandler " + no + "\nprecommitHandler " + no + "\nadd committed\nadd " + no +
		"\nFailed to execute 'nextNode' on 'TreeWalker': " + no + "\nFailed to execute 'forEach' on 'Headers': " + no + "\n0"
	if got := eval(t, z, `r.join("\n")`); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
