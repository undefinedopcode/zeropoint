package web

import (
	"net/http"
	"testing"
	"time"
)

// A page's refresh, by its header or a <meta> (a script's too), counts from
// its load event, and the shortest one asked for is the one.
func TestRefresh(t *testing.T) {
	const tell = `<script>onload = () => top.log.push("load " + location.pathname + " " + document.referrer.replace("https://e.com", ""))</script>`
	for name, c := range map[string]struct {
		page, head, want string
	}{
		"header":           {tell, "0;/b?\x80\xff", "load /a /,load /b /a /b?%C2%80%C3%BF"},
		"header over meta": {`<meta http-equiv=refresh content="1;/c">` + tell, "0, ./b", "load /a /,load /b /a /b"},
		"shortest":         {`<meta http-equiv=refresh content="0;/b"><meta http-equiv=refresh content="9;/c">` + tell, "", "load /a /,load /b /a /b"},
		"a script's":       {tell + `<script>onpageshow = () => setTimeout(() => { const m = document.createElement("meta"); m.httpEquiv = "refresh"; m.content = "0;url=/b"; document.head.append(m) })</script>`, "", "load /a /,load /b /a /b"},
		"a place in it":    {tell + `<p id=x>x<script>onhashchange = () => top.log.push("hash")</script>`, "0;#x", "load /a /,hash /a#x"},
		"javascript":       {tell, "0;javascript:top.log.push(1)", "load /a / /a"},
	} {
		s := &site{pages: map[string]string{
			"https://e.com/":  `<!doctype html><script>var log = []</script><iframe id=f src=/a></iframe>`,
			"https://e.com/a": `<!doctype html>` + c.page,
		}, all: `<!doctype html>` + tell}
		if c.head != "" {
			s.heads = map[string]http.Header{"https://e.com/a": {"Refresh": {c.head}}}
		}
		z := scripted(t, s, "https://e.com/")
		for i := 0; i < 8; i++ {
			z.Settle(testText, 800, 600, 50*time.Millisecond)
			time.Sleep(10 * time.Millisecond)
		}
		if v := eval(t, z, `log.join() + " " + f.contentWindow.location.href.slice(13)`); v != c.want {
			t.Errorf("%s: %s, want %s", name, v, c.want)
		}
	}
}
