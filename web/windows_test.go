package web

import (
	"fmt"
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// A click on a link opens it where its target says, or the page's <base>'s:
// a new window (with no opener, unless rel=opener), a frame, the top.
func TestLinkTargets(t *testing.T) {
	click := func(z *Zero, y float32) {
		for _, a := range []zp.WebPointerAction{zp.WebMove, zp.WebPress, zp.WebRelease} {
			z.Pointer(zp.WebPointer{Action: a, X: 20, Y: y})
		}
		z.Settle(testText, 800, 600, time.Second)
	}
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><base target=_blank><style>body{margin:0}a,iframe{display:block;height:50px;border:0}</style>
			<a href=/new>a</a><a href=/new target=win>b</a><a href=/in target=f>c</a><iframe name=f src=/in></iframe>`,
		"https://e.com/in":  `<!doctype html><style>body{margin:0}a{display:block;height:50px}</style><a href=/top target=_top>d</a>`,
		"https://e.com/new": `<!doctype html>new`,
		"https://e.com/top": `<!doctype html>top`,
	}}
	z := scripted(t, s, "https://e.com/")
	z.Settle(testText, 800, 600, time.Second)
	click(z, 20)
	if len(z.popups) != 1 || z.popups[0].opener != nil {
		t.Fatalf("%d windows", len(z.popups))
	}
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && eval(t, z.popups[0], `location.pathname`) != "/new"; {
		z.popups[0].Settle(testText, 800, 600, 50*time.Millisecond) // (its page comes when it does)
	}
	if v := eval(t, z.popups[0], `document.referrer + location.pathname + opener`); v != "https://e.com//newnull" {
		t.Error("the new window:", v)
	}
	click(z, 70)
	click(z, 70)
	if len(z.popups) != 2 || z.popups[1].opener != z || z.popups[1].winName() != "win" {
		t.Errorf("a named window: %d", len(z.popups))
	}
	z.WaitLoaded(time.Second)
	click(z, 170)
	z.WaitLoaded(time.Second)
	z.Settle(testText, 800, 600, time.Second)
	if u := z.pageURL().Path; u != "/top" {
		t.Error("_top from a frame:", u)
	}
}

// A window has one identity, whichever window's script has it.
func TestOneWindow(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><iframe id=f srcdoc="<script>parent.told = [window, self, globalThis.window]</script><iframe name=g srcdoc=x></iframe>"></iframe>`), "https://e.com/")
	z.Settle(testText, 800, 600, time.Second)
	if v := eval(t, z, `var w = f.contentWindow, m = new Map([[w, 1]]);
		[told.every(x => x === w), told.indexOf(w), m.get(told[0]), Object.is(w, told[1]), w == w.g.parent, w.g !== w, window !== w, w.parent === window].join()`); v != "true,0,1,true,true,true,true,true" {
		t.Error(v)
	}
}

// A frame taken out goes at once: it's told, its window's closed, and
// what a script kept of it is still there.
func TestFrameTakenOut(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><iframe id=f name=ff srcdoc="<p>hi</p><iframe name=g></iframe>"></iframe>`), "https://e.com/")
	z.Settle(testText, 800, 600, time.Second)
	if v := eval(t, z, `var log = [], w = f.contentWindow, d = w.document, g = w.g; w.mine = 7;
		w.addEventListener("pagehide", () => log.push(f.isConnected, w.closed));
		log.push(w.closed, w.parent === window, w.opener); f.remove();
		log.push(w.closed, w.parent, w.top, w.length, w.document === d, w.mine, w.name === "", w.self === w, g.closed, g.parent, window.length, window.ff, w.locationbar.visible);
		log.map(String).join()`); v != "false,true,null,true,false,true,null,null,0,true,7,true,true,true,null,0,undefined,false" {
		t.Error(v)
	}
}

// Pop-ups: what's asked for of their size and bars, and closing them.
func TestPopupWindows(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	z.Settle(testText, 800, 600, time.Second)
	if v := eval(t, z, `var log = [], a = open("", "a", "width=300,height=20"), b = open("", "b"), c = open("", "c", "popup=0,width=300");
		log.push(a.innerWidth, a.innerHeight, a.locationbar.visible, b.locationbar.visible, c.toolbar.visible, open("", "_self", "noopener") === window, a.document.referrer);
		a.onbeforeunload = () => log.push("before"); a.onpagehide = () => log.push("hide", open("/x"));
		a.close(); log.push(a.closed, a.opener === window, open("", "a") !== a, b.closed);
		log.map(String).join()`); v != "300,100,false,true,true,true,https://e.com/,true,true,true,false" {
		t.Error(v)
	}
	if v := till(t, z, `log.length > 12 && a.opener === null && log.slice(11).map(String).join()`); v != "before,hide,null" {
		t.Error(v)
	}
}

// localStorage's changes are told to the other windows that have it, not
// the one that made them.
func TestStorageEvents(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><iframe id=f srcdoc="x"></iframe>`), "https://e.com/")
	z.Settle(testText, 800, 600, time.Second)
	eval(t, z, `var log = [], p = open("", "p"); onstorage = e => log.push("own " + e.key);
		f.contentWindow.onstorage = e => log.push([e.key, e.oldValue, e.newValue, e.storageArea === f.contentWindow.localStorage, e.url].join());
		p.onstorage = e => log.push("popup " + e.key);
		localStorage.a = 1; localStorage.a = 1; localStorage.a = 2; localStorage.removeItem("a"); localStorage.removeItem("a"); localStorage.b = 1; localStorage.clear(); 0`)
	z.Settle(testText, 800, 600, time.Second)
	if v := till(t, z, `log.filter(x => !x.startsWith("popup")).length > 4 && log.filter(x => !x.startsWith("popup")).join(" ") + " " + log.filter(x => x.startsWith("popup")).length`); v !=
		"a,,1,true,https://e.com/ a,1,2,true,https://e.com/ a,2,,true,https://e.com/ b,,1,true,https://e.com/ ,,,true,https://e.com/ 5" {
		t.Error(v)
	}
}

// A page that goes elsewhere before it has loaded loads no further: what
// follows the script isn't parsed, there's no load, and where it goes takes
// its place in the history. A link or window.open has an entry of its own.
func TestLeavesBeforeLoad(t *testing.T) {
	const say = `<script>document.onreadystatechange = () => parent.log.push(document.readyState); onload = () => parent.log.push("load"); onpageshow = () => parent.log.push("pageshow"); onpagehide = () => parent.log.push("pagehide")</script>`
	for _, c := range []struct{ name, script, want string }{
		{"href", `location.href = "/in"; parent.log.push(document.readyState)`, "complete complete pagehide LOAD 0"},
		{"link", `var a = document.createElement("a"); a.href = "/in"; document.body.append(a); a.click()`, "complete pagehide LOAD 1"},
		{"open", `open("/in", "_self")`, "complete pagehide LOAD 1"},
		{"form", `var f = document.createElement("form"); f.action = "/in"; document.body.append(f); f.submit()`, "complete pagehide LOAD 0"},
		{"stop", `stop(); parent.log.push(document.readyState)`, "complete complete 0"},
		{"in load", `addEventListener("load", () => location.href = "/in")`, "after interactive complete load LOAD pageshow pagehide LOAD 0"},
		{"later", `addEventListener("load", () => setTimeout(() => location.href = "/in"))`, "after interactive complete load LOAD pageshow pagehide LOAD 1"},
		{"fragment", `location.hash = "x"`, "after interactive complete load LOAD pageshow 0"},
	} {
		z := scripted(t, &site{pages: map[string]string{
			"https://e.com/":   `<!doctype html><body><script>var log = []</script>`,
			"https://e.com/in": `<!doctype html>in`,
			"https://e.com/p":  `<!doctype html><body>` + say + `<script>` + c.script + `</script><script>parent.log.push("after")</script>`,
		}}, "https://e.com/")
		z.Settle(testText, 800, 600, time.Second)
		eval(t, z, `var n = history.length, f = document.createElement("iframe"); f.src = "/p"; f.onload = () => log.push("LOAD"); document.body.append(f)`)
		for i := 0; i < 10; i++ {
			z.Settle(testText, 800, 600, 100*time.Millisecond)
			time.Sleep(5 * time.Millisecond)
		}
		if v := eval(t, z, `log.join(" ") + " " + (history.length - n)`); v != c.want {
			t.Errorf("%s: %s, want %s", c.name, v, c.want)
		}
	}
}

// Where a page is sent has its entry once it's there: till then the page
// that's there has its own address, and one that brings nothing (a 204)
// leaves it.
func TestHistoryArrives(t *testing.T) {
	h := NewHistory()
	is := func(want string, n, at int) {
		t.Helper()
		if h.Asked() != want || h.Len() != n || h.at != at {
			t.Errorf("at %s (%d of %d), want %s (%d of %d)", h.Asked(), h.at, h.Len(), want, at, n)
		}
	}
	h.Plan("a", false)
	is("a", 0, -1)
	h.Arrive()
	h.Plan("b", false)
	is("b", 1, 0)
	h.Stay()
	is("a", 1, 0)
	h.Plan("b", false)
	h.Plan("c", false)
	h.Arrive()
	is("c", 2, 1)
	h.Plan("d", true)
	h.Arrive()
	is("d", 2, 1)
	h.Go(-1)
	is("a", 2, 0)
	h.Stay()
	is("d", 2, 1)
	h.Go(-1)
	h.Arrive()
	h.Plan("e", false)
	doc := h.entries[h.at].Doc
	h.Arrive()
	is("e", 2, 1)
	h.Unarrive(doc)
	is("a", 2, 0)
}

// about:blank belongs to the page that sent the window there.
func TestBlankNavigation(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://e.com/": `<!doctype html><body><script>var log = []</script><iframe id=f src=/in></iframe>`, "https://e.com/in": `<!doctype html><p id=p>in`}}, "https://e.com/")
	z.Settle(testText, 800, 600, time.Second)
	eval(t, z, `f.onload = () => log.push(f.contentDocument.URL, f.contentDocument.getElementById("p"), f.contentWindow.origin); f.contentWindow.location = "about:blank#x"; 0`)
	if v := till(t, z, `log.length > 2 && log.map(String).join()`); v != "about:blank#x,null,https://e.com" {
		t.Error(v)
	}
	eval(t, z, `log = []; f.contentWindow.mark = 1; f.src = "about:blank#y"; 0`)
	if v := till(t, z, `f.contentDocument.URL.endsWith("#y") && log.length + " " + f.contentWindow.mark`); v != "0 1" {
		t.Error("only its fragment changed:", v)
	}
}

// Back and Forward go through what the page's frames did too, as Chrome's
// do (recorded there).
func TestJointHistory(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/":   `<!doctype html><body><script>var log = []; onpopstate = () => log.push("pop" + location.hash)</script>`,
		"https://e.com/x":  `<!doctype html>x`,
		"https://e.com/x2": `<!doctype html>x`,
	}, all: `<!doctype html>x`}, "https://e.com/")
	z.Settle(testText, 800, 600, time.Second)
	eval(t, z, `var n0 = history.length, mk = s => { const f = document.createElement("iframe"); f.src = s; f.onload = () => log.push("LOAD " + f.contentWindow.location.search); document.body.append(f); return f };
		// (two frames loading at once: either may be done first)
		var told = () => { const l = log.splice(0), loads = l.filter(x => x.startsWith("LOAD")).sort(); return l.map(x => x.startsWith("LOAD") ? loads.shift() : x) };
		var at = () => [a, b].map(f => f.contentWindow.location.search + f.contentWindow.location.hash).join(" ") + " top" + location.hash + " +" + (history.length - n0) + " [" + told() + "]"; var a = mk("/x?a1"), b = mk("/x?b1"); 0`)
	rest := func() {
		for i := 0; i < 5; i++ {
			z.Settle(testText, 800, 600, 100*time.Millisecond)
			time.Sleep(5 * time.Millisecond)
		}
	}
	rest()
	eval(t, z, `log = []; 0`)
	for _, c := range [][2]string{
		{`a.src = "/x?a2"`, "?a2 ?b1 top +1 [LOAD ?a2]"},
		{`b.contentWindow.location.href = "/x?b2"`, "?a2 ?b2 top +2 [LOAD ?b2]"},
		{`history.pushState(1, "", "#t")`, "?a2 ?b2 top#t +3 []"},
		{`history.back()`, "?a2 ?b2 top +3 [pop]"},
		{`history.back()`, "?a2 ?b1 top +3 [LOAD ?b1]"},
		{`a.contentWindow.history.back()`, "?a1 ?b1 top +3 [LOAD ?a1]"},
		{`history.forward()`, "?a2 ?b1 top +3 [LOAD ?a2]"},
		{`history.go(2)`, "?a2 ?b2 top#t +3 [pop#t,LOAD ?b2]"},
		{`history.go(-3)`, "?a1 ?b1 top +3 [pop,LOAD ?a1,LOAD ?b1]"},
		{`b.contentWindow.history.go(3)`, "?a2 ?b2 top#t +3 [pop#t,LOAD ?a2,LOAD ?b2]"},
		{`history.go(9)`, "?a2 ?b2 top#t +3 []"},
		{`history.go(-2)`, "?a2 ?b1 top +3 [pop,LOAD ?b1]"},
		{`b.contentWindow.location.hash = "h"`, "?a2 ?b1#h top +2 []"},
		// navigation.back goes to the nearest step with the entry.
		{`history.pushState(1, "", "#u"); a.contentWindow.location.hash = "k"; history.pushState(1, "", "#v")`, "?a2#k ?b1#h top#v +5 []"},
		{`navigation.back()`, "?a2#k ?b1#h top#u +5 [pop#u]"},
	} {
		eval(t, z, c[0]+"; 0")
		rest()
		if v := eval(t, z, `at()`); v != c[1] {
			t.Errorf("%s: %s, want %s", c[0], v, c[1])
		}
	}
}

// The browser's Back goes past what the page added by itself, but not
// what the person did.
func TestBackPastThePages(t *testing.T) {
	z := scripted(t, &site{all: `<!doctype html><body style="margin:0"><iframe id=f src=/x></iframe>`, pages: map[string]string{"https://e.com/x": `x`}}, "https://e.com/1")
	z.Settle(testText, 800, 600, time.Second)
	back := func() bool { return z.Status().CanBack }
	eval(t, z, `history.pushState(1, "", "/2"); f.contentWindow.location.hash = "a"; 0`)
	z.Settle(testText, 800, 600, time.Second)
	if back() {
		t.Error("back to where the page itself went on from")
	}
	z.Pointer(zp.WebPointer{Action: zp.WebPress, X: 500, Y: 500})
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, X: 500, Y: 500})
	eval(t, z, `history.pushState(1, "", "/3"); 0`)
	if !back() {
		t.Fatal("no going back once the person did something")
	}
	z.Back()
	z.Settle(testText, 800, 600, time.Second)
	if u := z.Status().URL; u != "https://e.com/2" || back() || !z.Status().CanForward {
		t.Error("back at", u)
	}
	z.Load("https://e.com/9")
	z.WaitLoaded(time.Second)
	z.Settle(testText, 800, 600, time.Second)
	if !back() {
		t.Error("an address typed: no going back")
	}
}

// A page that adds an entry whenever it's gone back in can't hold anyone,
// though they've clicked in it.
func TestBackOutOfATrap(t *testing.T) {
	z := scripted(t, &site{all: `<!doctype html><body>x`}, "https://e.com/0")
	settle := func() { z.Settle(testText, 800, 600, time.Second) }
	settle()
	z.Load("https://e.com/1")
	z.WaitLoaded(time.Second)
	settle()
	z.Pointer(zp.WebPointer{Action: zp.WebPress, X: 500, Y: 500})
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, X: 500, Y: 500})
	eval(t, z, `onpopstate = () => history.pushState(1, "", "/trap"); history.pushState(1, "", "/2"); 0`)
	for _, want := range []string{"https://e.com/trap", "https://e.com/0"} {
		z.Key(zp.WebKey{Key: zp.KeyLeft, Mods: zp.ModAlt, Pressed: true})
		z.WaitLoaded(time.Second)
		settle()
		if u := z.Status().URL; u != want {
			t.Fatalf("back at %s, want %s", u, want)
		}
	}
}

// A sandboxed frame's scripts can't take the page around it back.
func TestSandboxedHistory(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/":  `<!doctype html><body><iframe sandbox="allow-scripts" src=/f></iframe>`,
		"https://e.com/f": `<!doctype html><script>onmessage = () => history.back()</script>`,
	}}, "https://e.com/")
	z.Settle(testText, 800, 600, time.Second)
	eval(t, z, `history.pushState(1, "", "#a"); frames[0].postMessage("", "*"); 0`)
	for i := 0; i < 5; i++ {
		z.Settle(testText, 800, 600, 100*time.Millisecond)
	}
	if v := eval(t, z, `location.hash`); v != "#a" {
		t.Errorf("a sandboxed frame took its page back: at %q", v)
	}
}

// A script right after iframes runs before theirs, wherever in
// the page's parsing its time runs out.
func TestScriptAfterFrame(t *testing.T) {
	for spin := 42; spin <= 50; spin++ {
		z := scripted(t, &site{pages: map[string]string{
			"https://e.com/":  fmt.Sprintf(`<!doctype html><body><script>for (const t = performance.now(); performance.now() - t < %d;);</script>%s<script>var here = "yes"</script>`, spin, strings.Repeat("<iframe src=/f></iframe>", 3)),
			"https://e.com/f": `<!doctype html><script>top.saw ??= String(top.here)</script>`,
		}}, "https://e.com/")
		till(t, z, `typeof saw == "string"`)
		if v := eval(t, z, `saw`); v != "yes" {
			t.Errorf("after %d ms, the frame's script saw %s", spin, v)
		}
	}
}

// An iframe given an address doesn't begin scripting for the blank page it
// has till that comes (it's as slow to begin as a page's).
func TestFrameWaitsBare(t *testing.T) {
	hold := make(chan bool)
	s := &heldSite{site: &site{pages: map[string]string{
		"https://e.com/":  `<!doctype html><body><iframe id=f src=/f></iframe><script>var there = f.contentWindow !== null</script>`,
		"https://e.com/f": `x`,
	}}, hold: map[string]chan bool{"https://e.com/f": hold}}
	z := NewZero(ZeroOptions{Fetcher: s, Scripts: true})
	defer z.Close()
	defer close(hold)
	z.Load("https://e.com/")
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		if z.js != nil && eval(t, z, `typeof there`) == "boolean" {
			break
		}
	}
	fs := z.childFrames()
	if len(fs) != 1 || fs[0].child == nil {
		t.Fatal("no frame")
	}
	if fs[0].child.js != nil {
		t.Error("the frame's blank page has its scripting, and nothing's reached into it")
	}
}

// Addresses scripts navigate to are relative to the page the browser began
// the script of, and tell the address of the one whose script asks, by its
// referrer policy.
func TestNavigatingOthers(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/top/":    `<!doctype html><meta name=referrer content=origin><body><form target=w action=/form><input name=p></form><iframe id=f src=/in/f></iframe><iframe id=g></iframe><script>var log = []</script>`,
		"https://e.com/in/f":    `<!doctype html><script>function go() { location.href = "x" }</script>`,
		"https://e.com/a":       `<!doctype html><script>opener.log.push("a" + history.length); opener.document.forms[0].submit()</script>`,
		"https://e.com/form?p=": `<!doctype html><script>opener.log.push("form" + history.length)</script>`,
	}, all: `<!doctype html>x`}, "https://e.com/top/")
	rest := func() {
		for i := 0; i < 5; i++ {
			z.Settle(testText, 800, 600, 100*time.Millisecond)
			for _, p := range z.popups {
				p.Settle(testText, 400, 300, 50*time.Millisecond)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	rest()
	for _, c := range [][3]string{
		{`setTimeout(() => f.contentWindow.go())`, `f.contentWindow.location.pathname + " " + f.contentDocument.referrer`, "/top/x https://e.com/in/f"},
		{`f.contentWindow.location = "y"`, `f.contentWindow.location.pathname + " " + f.contentDocument.referrer`, "/top/y https://e.com/"},
		{`f.contentWindow.location.href = "z"`, `f.contentWindow.location.pathname + " " + f.contentDocument.referrer`, "/top/z https://e.com/"},
		{`w = open("/a", "w")`, `log.join() + " " + w.document.referrer`, "a1,form2 https://e.com/"},
		{`l = document.createElement("a"); l.href = "javascript:this.ran = 1"; l.target = "gg"; g.name = "gg"; document.body.append(l); l.click()`, `g.contentWindow.ran`, "1"},
		{`document.querySelector("meta").content = "no-referrer"; f.contentWindow.location = "q"`, `f.contentDocument.referrer + "."`, "."},
	} {
		eval(t, z, c[0]+"; 0")
		rest()
		if v := eval(t, z, c[1]); v != c[2] {
			t.Errorf("%s: %s, want %s", c[0], v, c[2])
		}
	}
}

// A frame's window a script has is still usable once the frame's removed,
// though nothing had reached into it before.
func TestRemovedWindowUsable(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/":  `<!doctype html><body><iframe id=f src=/f></iframe>`,
		"https://e.com/f": `<!doctype html>x`,
	}}, "https://e.com/")
	till(t, z, `f.contentWindow !== null && f.contentWindow.length === 0`)
	if v := eval(t, z, `var w = f.contentWindow; f.remove(); [w.eval("1 + 1"), w.eval("window") === w, w.closed].join()`); v != "2,true,true" {
		t.Errorf("a removed frame's window: %s", v)
	}
}

// A frame's page keeps to the policy it has from the page it's in, though
// its scripts run before it's laid out; reloading a blank frame loads it
// again.
func TestFrameScriptsPolicy(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><meta http-equiv="Content-Security-Policy" content="frame-src 'none'"><body><script>var log = [], first;
onload = () => {
	f = document.createElement("iframe");
	f.src = "javascript:addEventListener('securitypolicyviolation', e => { parent.log.push(e.blockedURI) }); let i = document.createElement('iframe'); i.src = 'x'; document.body.append(i); void 0";
	document.body.append(f);
	b = document.createElement("iframe");
	b.onload = () => log.push("load" + (b.contentDocument === first));
	document.body.append(b);
	first = b.contentDocument;
	b.contentWindow.mark = 1;
	setTimeout(() => b.contentWindow.location.reload(), 30);
	d = document.createElement("iframe");
	d.srcdoc = "<p>doc";
	d.onload = () => { log.push("zdoc" + d.contentDocument.body.textContent); d.onload = () => log.push("zdoc" + d.contentDocument.body.textContent); d.contentWindow.location.reload() };
	document.body.append(d);
}</script>`,
	}, all: `<!doctype html>x`}
	z := scripted(t, s, "https://e.com/")
	till(t, z, `log.length > 4`)
	if v := eval(t, z, `log.sort().join() + "," + b.contentWindow.mark`); v != "https://e.com/x,loadfalse,loadfalse,zdocdoc,zdocdoc,undefined" {
		t.Errorf("frames: %s", v)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.asked {
		if r.URL.Path == "/x" {
			t.Error("a frame the policy refuses was asked for")
		}
	}
}
