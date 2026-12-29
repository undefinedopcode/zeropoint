package web

import (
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
