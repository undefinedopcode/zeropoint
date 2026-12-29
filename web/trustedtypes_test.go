package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

const ttPolicy = `<meta http-equiv=Content-Security-Policy content="require-trusted-types-for 'script'; trusted-types a default">`

// Strings are refused wherever they'd be markup or code, and reported;
// trusted values and the policy's own scripts go by.
func TestTrustedTypes(t *testing.T) {
	z := scripted(t, onePage(ttPolicy+`<body><iframe id=i></iframe><script>
var L=[], V=[];
document.addEventListener("securitypolicyviolation", e => V.push(e.blockedURI + "^" + e.sample));
var d = document.createElement("div"), s = document.createElement("script"), v = document.createElementNS("http://www.w3.org/2000/svg", "script");
var T = {
  inner() { d.innerHTML = "<b>" }, outer() { i.outerHTML = "x" }, adj() { d.insertAdjacentHTML("beforeend", "x") },
  unsafe() { d.setHTMLUnsafe("x") }, write() { document.write("x", "y") }, parse() { new DOMParser().parseFromString("x", "text/html") },
  phu() { Document.parseHTMLUnsafe("x") }, frag() { document.createRange().createContextualFragment("x") }, srcdoc() { i.srcdoc = "x" },
  src() { s.src = "x" }, text() { s.text = "x" }, inn() { s.innerText = "x" }, tc() { s.textContent = "x" }, svg() { v.href.baseVal = "x" },
  attr() { d.setAttribute("onclick", "x") }, ns() { d.setAttributeNS(null, "onclick", "x") },
  node() { var a = document.createAttribute("onclick"); a.value = "x"; d.setAttributeNode(a) },
  worker() { new Worker("x") }, to() { setTimeout("x") }, ev() { eval("1") }, fn() { new Function("a", "b") },
  exec() { document.execCommand("insertHTML", false, "x") }, pol() { trustedTypes.createPolicy("zz", {}) },
  plain() { d.setAttribute("title", "x"); d.textContent = "x"; d.onclick = null; document.createElementNS("urn:x", "b").setAttribute("onclick", "x") } };
for (var k in T) try { T[k](); L.push(k + " ok") } catch (e) { L.push(k + " " + e.name) }
</script>`), "https://e.com/")
	got := strings.Fields(strings.ReplaceAll(eval(t, z, `L.join("\n")`), " ", ":"))
	for _, l := range got {
		k, r, _ := strings.Cut(l, ":")
		want := "TypeError"
		switch k {
		case "ev", "fn":
			want = "EvalError"
		case "plain":
			want = "ok"
		}
		if r != want {
			t.Errorf("%s: %s, want %s", k, r, want)
		}
	}
	if len(got) != 24 {
		t.Errorf("%d sinks tried", len(got))
	}
	waitJS(t, z, `V.length >= 23`)
	for _, s := range []string{"trusted-types-sink^Element innerHTML|<b>", "trusted-types-sink^Document write|xy", "trusted-types-sink^eval|1",
		"trusted-types-policy^zz", "trusted-types-sink^Function|(a\n) {\nb\n})"} {
		if got := eval(t, z, "V.includes(`"+s+"`)"); got != "true" {
			t.Errorf("no report %q in %s", s, eval(t, z, `V.join()`))
		}
	}
	// What a policy made is taken; a script given it runs, one built of
	// strings doesn't.
	if got := eval(t, z, `var p = trustedTypes.createPolicy("a", {createHTML: s => s, createScript: s => s});
		d.innerHTML = p.createHTML("<i>x</i>"); s.text = p.createScript("window.ran = 1"); document.body.append(s);
		var q = document.createElement("script"); q.append("window.bad = 1"); document.body.append(q);
		[d.innerHTML, window.ran, window.bad, eval(p.createScript("1+1")), new Function(p.createScript("return 3"))()].join()`); got != "<i>x</i>,1,,2,3" {
		t.Errorf("trusted: %s", got)
	}
	// The default policy is asked about strings.
	if got := eval(t, z, `var A = []; trustedTypes.createPolicy("default", {createHTML: (s, k, n) => { A.push(s + "/" + k + "/" + n); return s === "no" ? null : s.toUpperCase() }});
		d.innerHTML = "yes"; try { d.innerHTML = "no" } catch (e) { A.push(e.name) } A.push(d.innerHTML); A.join()`); got != "yes/TrustedHTML/Element innerHTML,no/TrustedHTML/Element innerHTML,TypeError,YES" {
		t.Errorf("default policy: %s", got)
	}
}

// javascript: links are code too; a page that asks for nothing takes
// strings as ever.
func TestTrustedTypesLinks(t *testing.T) {
	for _, c := range []struct{ head, want string }{{ttPolicy, "undefined"}, {"", "1"}} {
		z := scripted(t, onePage(c.head+`<body><p id=p><script>p.innerHTML = window.trustedTypes ? "" : "x"</script>`), "https://e.com/")
		eval(t, z, `location.href = "javascript:void(window.ran = 1)"; 0`)
		z.Settle(testText, 800, 600, 300*time.Millisecond)
		if got := eval(t, z, `String(window.ran)`); got != c.want {
			t.Errorf("%q: ran %s, want %s", c.head, got, c.want)
		}
	}
}

// A worker is under its script's response's policy, one made of a blob
// under the page's; it's told of what's refused itself.
func TestWorkerPolicy(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/": ttPolicy + `<body><script>var got = []; var p = trustedTypes.createPolicy("a", {createScriptURL: s => s});
			for (var u of ["/w.js", "/free.js", URL.createObjectURL(new Blob(["self.addEventListener('securitypolicyviolation', e => postMessage('blob ' + e.sample)); try { eval('1'); postMessage('blob ran') } catch (e) { postMessage('blob ' + e.name) }"]))])
				new Worker(p.createScriptURL(u)).onmessage = e => got.push(e.data);</script>`,
		"https://e.com/w.js":    `self.addEventListener("securitypolicyviolation", e => postMessage("own " + e.effectiveDirective)); try { eval("1"); postMessage("own ran") } catch (e) { postMessage("own " + e.name) }`,
		"https://e.com/free.js": `postMessage("free " + eval("1+1"))`,
	}, heads: map[string]http.Header{"https://e.com/w.js": {"Content-Security-Policy": {"script-src 'self'"}, "Content-Type": {"text/javascript"}}}}, "https://e.com/")
	waitJS(t, z, `got.length >= 5`)
	if got := eval(t, z, `got.sort().join()`); got != "blob EvalError,blob eval|1,free 2,own EvalError,own script-src" {
		t.Error(got)
	}
}

// connect-src: fetches, XMLHttpRequests and sockets go only where the
// page's policy lets them, redirected or not, and by the sources' paths.
func TestConnectSrc(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/": `<meta http-equiv=Content-Security-Policy content="connect-src https://e.com/ok/"><body><script>
			var got = [], V = [];
			document.addEventListener("securitypolicyviolation", e => V.push(e.effectiveDirective + " " + e.blockedURI));
			(async () => {
				for (var u of ["/ok/a", "/no/a", "https://other.com/a"]) got.push(await fetch(u).then(r => r.text(), e => e.name));
				var x = new XMLHttpRequest; x.open("GET", "/no/b"); x.onerror = () => { got.push("xhr error");
					var w = new WebSocket("wss://e.com/s"); w.onclose = () => { got.push("closed"); done = 1 } }; x.send();
			})(); var done = 0;</script>`,
		"https://e.com/ok/a": "yes", "https://e.com/no/a": "no", "https://e.com/no/b": "no", "https://other.com/a": "no",
	}}, "https://e.com/")
	waitJS(t, z, `done == 1 && V.length >= 4`)
	if got := eval(t, z, `got.join()`); got != "yes,TypeError,TypeError,xhr error,closed" {
		t.Error(got)
	}
	if got := eval(t, z, `V.join()`); got != "connect-src https://e.com/no/a,connect-src https://other.com/a,connect-src https://e.com/no/b,connect-src wss://e.com/s" {
		t.Error(got)
	}
}

// What a policy's sources take in: hosts, ports, paths, sockets.
func TestSourceMatches(t *testing.T) {
	for _, c := range []struct {
		src, u, self string
		want         bool
	}{
		{"https://a.com/x/", "https://a.com/x/y", "https://e.com/", true},
		{"https://a.com/x/", "https://a.com/z", "https://e.com/", false},
		{"https://a.com/x", "https://a.com/x/y", "https://e.com/", false},
		{"a.com", "https://a.com/any", "https://e.com/", true},
		{"*:*", "http://b.com:81/", "http://e.com/", true},
		{"*:81", "http://b.com:82/", "http://e.com/", false},
		{"'self'", "wss://e.com/s", "https://e.com/", true},
		{"'self'", "ws://e.com/s", "https://e.com/", false},
		{"'self'", "https://e.com/s", "http://e.com/", true},
		{"*", "wss://b.com/", "https://e.com/", true},
		{"ws:", "wss://b.com/", "https://e.com/", true},
		{"http:", "ws://b.com/", "http://e.com/", false},
		{"*", "blob:https://e.com/1", "https://e.com/", false},
	} {
		u, _ := url.Parse(c.u)
		self, _ := url.Parse(c.self)
		if got := sourceMatches([]string{c.src}, u, self); got != c.want {
			t.Errorf("%s, %s on %s: %v", c.src, c.u, c.self, got)
		}
	}
}
