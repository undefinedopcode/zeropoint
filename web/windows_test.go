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
