package web

import "testing"

// webkitURL is URL itself, whatever order the bindings are made in (it was
// a copy that couldn't be constructed, on some pages and not others).
func TestConstructorAliases(t *testing.T) {
	for range 12 {
		z := scripted(t, onePage(`<!doctype html><body><p id=p></p><script>
p.textContent = [webkitURL === URL, WebKitMutationObserver === MutationObserver, WebKitCSSMatrix === DOMMatrix, new webkitURL("https://a.b/c").pathname].join();
</script>`), "https://e.com/")
		if got := z.cur.dom.ByID("p").TextContent(); got != "true,true,true,/c" {
			t.Fatal(got)
		}
	}
}
