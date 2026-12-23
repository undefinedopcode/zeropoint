//go:build !sobek

package web

import (
	"strings"
	"testing"
	"time"
)

// Keys go in clones, messages and databases, with what they may do; the
// material of one that isn't extractable stays the engine's.
func TestCryptoKeyClones(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	eval(t, z, `var out = {}, s = crypto.subtle, d = new Uint8Array(4);
(async () => {
  const k = await s.generateKey({ name: "HMAC", hash: "SHA-256" }, false, ["sign", "verify"]), sig = await s.sign("HMAC", k, d);
  const ok = async c => [c !== k, c instanceof CryptoKey, c.type, c.extractable, c.usages, c.algorithm.hash.name, await s.verify("HMAC", c, sig, d)].join();
  out.clone = await ok(structuredClone({ k }).k);
  out.port = await ok(await new Promise(r => { const m = new MessageChannel(); m.port1.onmessage = e => r(e.data); m.port2.postMessage(k); }));
  const db = await new Promise(r => { const q = indexedDB.open("k"); q.onupgradeneeded = () => q.result.createObjectStore("s"); q.onsuccess = () => r(q.result); });
  await new Promise(r => { const t = db.transaction("s", "readwrite"); t.objectStore("s").put(k, 1); t.oncomplete = r; });
  out.idb = await ok(await new Promise(r => { const q = db.transaction("s").objectStore("s").get(1); q.onsuccess = () => r(q.result); }));
  out.done = true;
})().catch(e => { out.fail = String(e); }); 0`)
	got := ""
	for range 50 {
		z.Settle(testText, 800, 600, 100*time.Millisecond)
		if got = eval(t, z, `JSON.stringify(out)`); strings.Contains(got, `"done"`) || strings.Contains(got, `"fail"`) {
			break
		}
	}
	if n := strings.Count(got, `"true,true,secret,false,sign,verify,SHA-256,true"`); n != 3 {
		t.Error(got)
	}
}

func TestGeometryClones(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body>`), "https://e.com/")
	got := eval(t, z, `(() => {
  const m = new DOMMatrix([1, 2, 3, 4, 5, 6]), m3 = new DOMMatrixReadOnly().translate(1, 2, 3), q = DOMQuad.fromRect({ x: 1, y: 2, width: 3, height: 4 });
  const c = structuredClone({ p: new DOMPoint(1, 2, 3, 4), r: new DOMRectReadOnly(1, 2, 3, 4), m, m3, q, e: new QuotaExceededError("full", { quota: 5, requested: 9 }) });
  return [c.p.constructor.name, c.p.w, c.r.constructor.name, c.r.right, c.m.f, c.m.is2D, c.m3.m43, c.m3.is2D, c.q.p3.x, c.q.p3.y, c.e.constructor.name, c.e.message, c.e.code, c.e.requested].join();
})()`)
	if want := "DOMPoint,4,DOMRectReadOnly,4,6,true,3,false,4,6,QuotaExceededError,full,22,9"; got != want {
		t.Errorf("%s, not %s", got, want)
	}
}
