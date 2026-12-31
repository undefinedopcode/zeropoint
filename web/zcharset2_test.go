package web

import (
	"net/http"
	"testing"
)

// TextDecoder's byte order marks, read in pieces; the names a deleted
// store's indexes had; the encodings documents say they are of.
func TestSmallTextAndStores(t *testing.T) {
	s := onePage(`<!doctype html><script>
var d = new TextDecoder(), bom = [[0xef, 0xbb], [0xbf], [0xef, 0xbb], [0xbf]].map(b => d.decode(Uint8Array.from(b), { stream: true }).length).join();
var log = "", r = indexedDB.open("a", 1);
r.onupgradeneeded = function () {
  var st = r.result.createObjectStore("s"); st.createIndex("i", "x");
  log += st.indexNames.length; r.result.deleteObjectStore("s"); log += st.indexNames.length;
};
r.onsuccess = function () { log += "."; };
r.onerror = function () { log += "e"; };
var sets = {};
["a.html", "b.xml", "c.xml"].forEach(function (u) {
  var f = document.createElement("iframe"); f.src = u;
  f.onload = function () { sets[u] = f.contentDocument.characterSet; }; document.documentElement.append(f);
});
</script>`)
	s.heads = map[string]http.Header{"https://e.com/b.xml": {"Content-Type": {"application/xml"}}, "https://e.com/c.xml": {"Content-Type": {"application/xml"}}}
	s.pages["https://e.com/a.html"] = `<meta charset="iso-8859-8 visual">x`
	s.pages["https://e.com/b.xml"] = "\x00\x00\xfe\xff\x00\x00\x00<"
	s.pages["https://e.com/c.xml"] = "\xff\xfe<\x00a\x00/\x00>\x00"
	z := scripted(t, s, "https://e.com/")
	waitJS(t, z, `log.length === 3 && Object.keys(sets).length === 3`)
	if got, want := eval(t, z, `[bom, log, sets["a.html"], sets["b.xml"], sets["c.xml"]].join(" ")`), "0,0,0,1 10. UTF-8 UTF-8 UTF-16LE"; got != want {
		t.Errorf("%s, not %s", got, want)
	}
}
