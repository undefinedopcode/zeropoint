package web

import (
	"strings"
	"testing"
	"time"
)

// eval and the string timers run a TrustedScript's code.
func TestEvalTrustedScript(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><script>
var p = trustedTypes.createPolicy("p", { createScript: s => s }), S = s => p.createScript(s), o = {};
function local() { var x = 3; return eval(S("x + 1")); }
var got = [eval(S("1+1")), (0, eval)(S("typeof window")), local(), eval(o) === o, new Function(S("return 5"))()].join();
setTimeout(S("got += ',timer'"));
</script>`), "https://e.com/")
	waitJS(t, z, `/timer/.test(got)`)
	if got := eval(t, z, `got`); got != "2,object,4,true,5,timer" {
		t.Error(got)
	}
}

// A dedicated worker has Trusted Types, and its interface's members on
// its prototype.
func TestWorkerScope(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><script>
var got = "", w = new Worker(URL.createObjectURL(new Blob(["onmessage = e => postMessage([eval(self.trustedTypes.createPolicy('p', { createScript: s => s }).createScript(e.data)), e.isTrusted, crossOriginIsolated, Object.keys(self).includes('setTimeout'), 'setTimeout' in WorkerGlobalScope.prototype, typeof setTimeout].join())"])));
w.onmessage = e => { got = e.data; }; w.postMessage("6*7");
</script>`), "https://e.com/")
	waitJS(t, z, `got !== ""`)
	if got := eval(t, z, `got`); got != "42,true,false,false,true,function" {
		t.Error(got)
	}
}

// What a frame sees of another origin's window, and what it may use.
func TestCrossOriginFrame(t *testing.T) {
	const in = `<!doctype html><script>
var out = [], W = parent, d = Object.getOwnPropertyDescriptor;
function p(f) { try { out.push(String(f())); } catch (e) { out.push(e.name + ": " + e.message); } }
p(() => Object.getOwnPropertyNames(W)); p(() => Object.keys(W)); p(() => W.document); p(() => W[9]); p(() => "foo" in W); p(() => { W.foo = 1; });
p(() => W.location.href); p(() => W.then); p(() => Object.prototype.toString.call(W)); p(() => d(W, "location").set.name); p(() => W[0] === window);
p(() => W.postMessage()); p(() => Object.setPrototypeOf(W, null) === W);
p(() => document.hasFocus()); p(() => document.featurePolicy.allowsFeature("camera")); p(() => document.featurePolicy.allowsFeature("autoplay")); p(() => document.featurePolicy.allowsFeature("sync-xhr"));
document.hasStorageAccess().then(v => { out.push(v); parent.postMessage(out.join("\n"), "*"); });
</script>`
	z := scripted(t, &site{pages: map[string]string{"https://b.test/": in,
		"https://a.test/": `<!doctype html><script>var got = ""; onmessage = e => { got = e.data; };</script><iframe allow="autoplay" src="https://b.test/"></iframe>`}}, "https://a.test/")
	for i := 0; i < 80 && eval(t, z, `got`) == ""; i++ {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
	}
	const blocked = `Blocked a frame with origin "https://b.test" from accessing a cross-origin frame.`
	want := []string{"0,window,self,location,closed,frames,length,top,opener,parent,blur,close,focus,postMessage,then", "0",
		"SecurityError: Failed to read a named property 'document' from 'Window': " + blocked,
		"SecurityError: Failed to read an indexed property [9] from 'Window': " + blocked, "SecurityError: " + blocked,
		"SecurityError: Failed to set a named property 'foo' on 'Window': " + blocked,
		"SecurityError: Failed to read a named property 'href' from 'Location': " + blocked,
		"undefined", "[object Object]", "set location", "true",
		"TypeError: Failed to execute 'postMessage' on 'Window': 1 argument required, but only 0 present.", "true",
		"false", "false", "true", "true", "true"}
	got := strings.Split(eval(t, z, `got`), "\n")
	for i := range max(len(got), len(want)) {
		g, w := "", ""
		if i < len(got) {
			g = got[i]
		}
		if i < len(want) {
			w = want[i]
		}
		if g != w {
			t.Errorf("%d: got  %s\nwant %s", i, g, w)
		}
	}
}

// Once pushState has changed the document's URL, what it asks for is
// asked from there, and its links are relative to it.
func TestPushedURLIsReferrer(t *testing.T) {
	s := &site{pages: map[string]string{"https://e.com/a": `<!doctype html><form method=post action="/p?tk=2"><input name=a value=1></form><a id=l href="rel">x</a><script>
history.replaceState(null, "", "/dir/b?tk=1");
var got = [l.href, document.baseURI, document.URL].join();
fetch("sub").catch(() => {}).then(() => document.forms[0].submit());
</script>`, "https://e.com/dir/sub": "x", "https://e.com/p?tk=2": "done"}}
	z := scripted(t, s, "https://e.com/a")
	if got := eval(t, z, `got`); got != "https://e.com/dir/rel,https://e.com/dir/b?tk=1,https://e.com/dir/b?tk=1" {
		t.Error(got)
	}
	want := map[string]string{"https://e.com/dir/sub": "", "https://e.com/p?tk=2": ""}
	for i := 0; i < 80 && want["https://e.com/p?tk=2"] == ""; i++ {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		time.Sleep(5 * time.Millisecond)
		s.mu.Lock()
		for _, r := range s.asked {
			if _, ok := want[r.URL.String()]; ok && r.Referrer != nil {
				want[r.URL.String()] = r.Referrer.String()
			}
		}
		s.mu.Unlock()
	}
	for u, ref := range want {
		if ref != "https://e.com/dir/b?tk=1" {
			t.Errorf("%s asked from %q", u, ref)
		}
	}
}
