package web

import (
	"strings"
	"testing"
	"time"
)

// navSite is a page with a frame, for the Navigation API's tests.
func navSite() *site {
	return &site{pages: map[string]string{
		"https://e.com/":       `<!DOCTYPE html><body><iframe id=f name=fr src="/b"></iframe>`,
		"https://e.com/b":      `<!DOCTYPE html><body>b<script>window.n = navigation</script>`,
		"https://e.com/b?1":    `<!DOCTYPE html><body>b1`,
		"https://e.com/b?q=1":  `<!DOCTYPE html><body>bq`,
		"https://e.com/plain":  `<!DOCTYPE html><body><input id=i>`,
		"https://e.com/plain2": `<!DOCTYPE html><body>`,
	}}
}

func navLoaded(t *testing.T) *Zero {
	t.Helper()
	z := unloaded(t, navSite())
	z.Load("https://e.com/")
	z.WaitLoaded(5 * time.Second)
	z.Settle(testText, 800, 600, time.Second)
	till(t, z, `f.contentWindow.n && document.readyState === "complete" ? "ok" : ""`)
	return z
}

// TestNavigationKeepsStates: entries' states outlive their documents, and a
// document says what it was come to from.
func TestNavigationKeepsStates(t *testing.T) {
	z := navLoaded(t)
	const said = `(function () { var n = f.contentWindow.navigation, a = n.activation, s = function (x) { return JSON.stringify(x) || "undefined"; };
	  return [a && a.navigationType, !!a && a.entry === n.currentEntry, a && a.from ? a.from.index : "none", n.entries().length, n.currentEntry.index, s(n.currentEntry.getState()), s(f.contentWindow.history.state)].join(); })()`
	if got, want := eval(t, z, said), "replace,true,none,1,0,undefined,null"; got != want {
		t.Errorf("first: %v, want %v", got, want)
	}
	eval(t, z, `var w = f.contentWindow; w.history.replaceState({h: 1}, ""); w.navigation.updateCurrentEntry({state: {a: 2}}); w.old = 1; w.location.reload()`)
	if got, want := till(t, z, `!f.contentWindow.old && f.contentWindow.n ? `+said+` : ""`), `reload,true,0,1,0,{"a":2},{"h":1}`; got != want {
		t.Errorf("reloaded: %v, want %v", got, want)
	}
	// (a state given for another document isn't kept)
	eval(t, z, `f.contentWindow.navigation.navigate("/b?1", {state: 5}); 1`)
	if got, want := till(t, z, `/1$/.test(f.contentWindow.location.href) && f.contentDocument.readyState === "complete" ? `+said+` : ""`), `push,true,0,2,1,undefined,null`; got != want {
		t.Errorf("gone on: %v, want %v", got, want)
	}
	eval(t, z, `f.contentWindow.navigation.back(); 1`)
	if got, want := till(t, z, `/b$/.test(f.contentWindow.location.href) && f.contentWindow.n ? `+said+` : ""`), `traverse,true,1,2,0,{"a":2},{"h":1}`; got != want {
		t.Errorf("back: %v, want %v", got, want)
	}
}

// TestNavigateEventElsewhere: a window another sends somewhere, by a link, a
// form or its frame's src, has the navigate event, and may refuse it.
func TestNavigateEventElsewhere(t *testing.T) {
	z := navLoaded(t)
	eval(t, z, `var said = [], w = f.contentWindow;
	  navigation.onnavigate = function (e) { said.push("top"); e.preventDefault(); };
	  w.navigation.onnavigate = function (e) { e.preventDefault();
	    said.push([e.navigationType, e.canIntercept, e.hashChange, e.destination.url.slice(13), e.formData ? [...e.formData].join("&") : null, e.sourceElement && e.sourceElement.id, e.downloadRequest].join()); };
	  document.body.insertAdjacentHTML("beforeend", '<a id=a target=fr href="/b">x</a><a id=a2 target=fr href="/b?1">x</a><form id=g target=fr action="/b?z#wo"><input name=q value=1><button id=s name=s value=2></button></form>');
	  a.click(); a2.click(); g.method = "post"; g.requestSubmit(s);
	  setTimeout(function () { w.location.reload(); f.src = "/b?1"; setTimeout(function () { f.srcdoc = "x"; }, 60); }, 60); 1`)
	const want = "replace,true,false,/b,,a,|push,true,false,/b?1,,a2,|push,true,false,/b?z#wo,q,1&s,2,s,|reload,true,false,/b,,,|push,true,false,/b?1,,,"
	if got := till(t, z, `said.length >= 6 ? said.slice(0, 5).join("|") : ""`); got != want {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	if got := eval(t, z, `[said.length, said[5].indexOf("push,false,false"), w.location.pathname, w === f.contentWindow].join()`); got != "6,0,/b,true" {
		t.Errorf("srcdoc: %v", got)
	}
	// Its own: a download, and a form not posted.
	eval(t, z, `said = []; navigation.onnavigate = function (e) { e.preventDefault(); said.push([e.navigationType, e.downloadRequest, !!e.formData, e.sourceElement.id].join()); };
	  a.target = ""; a.download = "f.x"; a.href = "/b?1"; a.click(); g.target = ""; g.method = "get"; g.requestSubmit(); 1`)
	if got := till(t, z, `said.length > 1 ? said.join("|") : ""`); got != "push,f.x,false,a|push,,false,g" {
		t.Errorf("own: %v", got)
	}
}

// TestNavigationRefusals: what the API answers where it can't do as it's
// asked, both of its promises left for the page to hear of.
func TestNavigationRefusals(t *testing.T) {
	z := navLoaded(t)
	eval(t, z, `var said = [], heard = 0, w = f.contentWindow, n = w.navigation, en = n.currentEntry;
	  addEventListener("unhandledrejection", function (e) { heard++; e.preventDefault(); });
	  function no(what, r) { r.finished.catch(function () {}); r.committed.catch(function (e) { said.push(what + " " + e.name + " " + e.message); }); }
	  navigation.back(); no("back", navigation.back()); no("key", navigation.traverseTo("x")); no("js", navigation.navigate("javascript:1", {history: "push"}));
	  no("clone", navigation.navigate("#a", {state: document.body}));
	  try { navigation.updateCurrentEntry({state: new WritableStream}); } catch (e) { said.push(e.name + " " + e.message); }
	  f.remove(); no("nav", n.navigate("#x")); no("reload", n.reload()); no("to", n.traverseTo("x"));
	  said.push([n.currentEntry, n.entries().length, n.activation, n.transition, en.key, en.url, en.index, en.sameDocument, en.getState()].join());
	  setTimeout(function () { said.push("heard " + heard, "end"); }, 50); 1`)
	got := till(t, z, `said[said.length - 1] === "end" ? said.sort().join("\n") : ""`)
	for _, want := range []string{
		"back InvalidStateError Cannot go back",
		"key InvalidStateError Invalid key",
		"js NotSupportedError The javascript: protocol is not supported",
		"clone DataCloneError Failed to execute 'navigate' on 'Navigation': HTMLBodyElement object could not be cloned.",
		"DataCloneError Failed to execute 'updateCurrentEntry' on 'Navigation': A WritableStream could not be cloned because it was not transferred.",
		"nav InvalidStateError navigate() cannot be called when the Window is detached.",
		"reload InvalidStateError reload() cannot be called when the Window is detached.",
		"to InvalidStateError traverseTo()/back()/forward() cannot be called when the Window is detached.",
		",0,,,,,-1,false,",
		"heard 2",
	} {
		if !strings.Contains("\n"+got+"\n", "\n"+want+"\n") {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
}

// TestNavigationFocusAndErrors: the focus goes once a navigation the page
// took is over, unless it moved meanwhile; a failure says where it's from.
func TestNavigationFocusAndErrors(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><body><input id=i><input id=j autofocus><script>async function bad() { throw new Error("x"); }</script>`), "https://e.com/")
	eval(t, z, `var said = [], how;
	  navigation.onnavigate = function (e) { e.intercept({handler: how}); };
	  navigation.onnavigatesuccess = function () { said.push(document.activeElement.id); };
	  navigation.onnavigateerror = function (e) { said.push([e.message, e.filename, e.lineno > 0, document.activeElement.id].join()); };
	  function go(f) { how = f; i.focus(); return navigation.navigate("#" + said.length).finished.catch(function () {}); }
	  (async function () {
	    await go(async function () {});
	    await go(async function () { i.blur(); i.focus(); });
	    await go(bad);
	    await go(async function () { throw new DOMException("d", "AbortError"); });
	    said.push("end");
	  })(); 1`)
	const want = "j|i|Uncaught Error: x,https://e.com/,true,j|Uncaught ,https://e.com/#3,false,j|end"
	if got := till(t, z, `said[said.length - 1] === "end" ? said.join("|") : ""`); got != want {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

// TestSandboxedFrameBack: a sandboxed frame can't take the page around it
// back, and says so.
func TestSandboxedFrameBack(t *testing.T) {
	s := navSite()
	s.pages["https://e.com/"] = `<!DOCTYPE html><body><iframe id=f sandbox="allow-scripts allow-same-origin" src="/b"></iframe>`
	z := unloaded(t, s)
	z.Load("https://e.com/")
	z.WaitLoaded(5 * time.Second)
	z.Settle(testText, 800, 600, time.Second)
	till(t, z, `f.contentWindow.n && document.readyState === "complete" ? "ok" : ""`)
	eval(t, z, `var said = ""; setTimeout(function () { f.contentWindow.location.href = "/b?1"; f.onload = function () {
	  location.hash = "x"; setTimeout(function () {
	    var r = f.contentWindow.navigation.back(); r.finished.catch(function () {}); r.committed.catch(function (e) { said = e.name + location.hash; }); }, 20); }; }, 20); 1`)
	if got := till(t, z, `said`); got != "SecurityError#x" {
		t.Errorf("got %v", got)
	}
}

// TestCommandButtons: commands are told of whether or not their target can
// do them, buttons that send their form or say nothing in one have none, and
// a button's value is its attribute's as it is now. (All as Chrome.)
func TestCommandButtons(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><body><form id=f><button id=a command="--x" commandfor=d></button><button id=b type=button command="--x" commandfor=d></button>
	  <button id=c type=submit command="--x" commandfor=d></button><input type=submit id=i></form><dialog id=d></dialog>`), "https://e.com/")
	const js = `var log = [], v = []; d.oncommand = function (e) { log.push(e.command + (e.composed ? " composed" : "") + (e.bubbles ? " bubbles" : "")); };
	  f.onsubmit = function (e) { e.preventDefault(); log.push("submit"); };
	  [a, b, c].forEach(function (x) { log.push(x.type); x.click(); }); b.command = "show-popover"; b.click(); b.command = "close"; b.click();
	  [a, i].forEach(function (x) { v.push(x.value); x.setAttribute("value", "foo"); v.push(x.value); x.value = "bar"; v.push(x.getAttribute("value")); });
	  c.type = "reset"; c.removeAttribute("command"); c.removeAttribute("commandfor"); f.onreset = function () { log.push("reset"); }; c.click();
	  log.join("|") + " " + v.join()`
	if got, want := eval(t, z, js), "button|button|--x composed|submit|submit|show-popover composed|close composed|reset ,foo,bar,,foo,bar"; got != want {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}
