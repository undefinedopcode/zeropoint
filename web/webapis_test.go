package web

import (
	"testing"
	"time"
)

// The Cookie Store, CloseWatcher, Trusted Types, DOMQuad, multipart
// bodies and FormData.set with a file, as Chrome 159 answers.
func TestWebAPIs(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><p>x</p>`), "https://e.com/")
	for _, c := range []struct{ src, want string }{
		{`(() => { const l = [], w = new CloseWatcher(); w.oncancel = e => l.push("cancel " + e.cancelable); w.onclose = () => l.push("close");
			w.requestClose(); w.requestClose(); w.close(); const v = new CloseWatcher(); v.onclose = () => l.push("close2"); v.close(); v.destroy(); return l.join() })()`, "cancel true,close,close2"},
		{`(() => { const c = new AbortController(), w = new CloseWatcher({signal: c.signal}); let n = 0; w.onclose = () => n++; c.abort(); w.close(); return n })()`, "0"},
		{`(() => { const p = trustedTypes.createPolicy("x", {createHTML: (s, a) => s + a}), h = p.createHTML("<b>", 5), d = document.createElement("div"); d.innerHTML = h;
			return [p.name, d.innerHTML, JSON.stringify(h), trustedTypes.isHTML(h), trustedTypes.isHTML("<b>"), trustedTypes.getAttributeType("script", "src")].join("|") })()`, `x|<b>5</b>|"<b>5"|true|false|TrustedScriptURL`},
		{`(() => { try { trustedTypes.createPolicy("x", {}).createScript("a") } catch (e) { return e.message } })()`,
			"Failed to execute 'createScript' on 'TrustedTypePolicy': Policy x's TrustedTypePolicyOptions did not specify a 'createScript' member."},
		{`(() => { const q = DOMQuad.fromRect({x: 1, width: 3, height: -4}); return [q.p3.x, q.p3.y, q.getBounds().top, q.p1 === q.p1, JSON.stringify(q.p2)].join("|") })()`, `4|-4|-4|true|{"x":4,"y":0,"z":0,"w":1}`},
		{`[90, 180, 45].map(a => new DOMMatrix().rotate(a)).join(" ")`, "matrix(0, 1, -1, 0, 0, 0) matrix(-1, 0, 0, -1, 0, 0) matrix(0.7071067811865476, 0.7071067811865476, -0.7071067811865476, 0.7071067811865476, 0, 0)"},
		{`(() => { const f = new FormData(); f.append("b", "1"); f.append("c", "2"); f.append("b", "3"); f.set("b", new Blob(["x"]), "n.bin"); return [...f].map(p => p[0] + ":" + (p[1].name || p[1])).join() })()`, "b:n.bin,c:2"},
	} {
		if got := eval(t, z, c.src); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.src, got, c.want)
		}
	}
	eval(t, z, `var log = ""; (async () => {
		const body = "--B\r\nContent-Disposition: form-data; name=\"f\"; filename=\"\u00e9.txt\"\r\nContent-Type: text/plain\r\n\r\nfi\r\nle\r\n--B\r\nContent-Disposition: form-data; name=\"t\"\r\n\r\n\u00e9\r\n--B--\r\n";
		const fd = await new Response(body, {headers: {"content-type": "multipart/form-data; boundary=B"}}).formData(), f = fd.get("f");
		log += [f.name, f.type, f.size, fd.get("t")].join() + ";";
		const own = new FormData(); own.set("k", new File(["abc"], "k.bin")); own.set("s", "v");
		const back = await new Response(own).formData(); log += [back.get("k").name, await back.get("k").text(), back.get("s")].join() + ";";
		try { await new Response("x", {headers: {"content-type": "text/plain"}}).formData() } catch (e) { log += e.name }
	})().catch(e => log += e); ""`)
	z.Settle(testText, 800, 600, 2*time.Second)
	if got, want := eval(t, z, `log`), "é.txt,text/plain,6,é;k.bin,abc,v;TypeError"; got != want {
		t.Errorf("multipart: got %q, want %q", got, want)
	}
}
