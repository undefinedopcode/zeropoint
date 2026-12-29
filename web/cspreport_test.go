package web

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// What a policy refuses is posted where it says, once for each thing.
func TestPolicyReports(t *testing.T) {
	got := map[string][]string{}
	page := &site{pages: map[string]string{
		"https://e.com/a": `<!doctype html><body><script>var log = [];
			for (var i = 0; i < 3; i++) try { eval("1") } catch (e) { log.push(e.name) }
			</script>`,
		"https://e.com/r": "", "https://e.com/api": "",
	}, heads: map[string]http.Header{"https://e.com/a": {
		"Content-Security-Policy":             {"script-src 'unsafe-inline'; report-uri /r"},
		"Content-Security-Policy-Report-Only": {"script-src 'unsafe-inline' 'report-sample'; report-uri /no; report-to main"},
		"Reporting-Endpoints":                 {`other="/x";a=1, main="/api"`},
	}}}
	z := scripted(t, page, "https://e.com/a")
	waitJS(t, z, `log.length == 3`)
	posted := func() (n int) {
		page.mu.Lock()
		defer page.mu.Unlock()
		for _, r := range page.asked {
			if r.Method == http.MethodPost {
				n++
			}
		}
		return n
	}
	for end := time.Now().Add(5 * time.Second); posted() < 2 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
	}
	page.mu.Lock()
	defer page.mu.Unlock()
	for _, r := range page.asked {
		if r.Method == http.MethodPost {
			b, _ := io.ReadAll(r.Body)
			k := r.URL.Path + " " + r.Header.Get("Content-Type")
			got[k] = append(got[k], string(b))
		}
	}
	uri, api := got["/r application/csp-report"], got["/api application/reports+json"]
	if len(uri) != 1 || !strings.Contains(uri[0], `"blocked-uri":"eval"`) || !strings.Contains(uri[0], `"script-sample":""`) {
		t.Error(uri)
	}
	if len(api) != 1 || !strings.Contains(api[0], `"sample":"1"`) || !strings.Contains(api[0], `"disposition":"report"`) || len(got) != 2 {
		t.Error(got)
	}
}

// Inline handlers are checked as they're set, strings for timers as
// they're given; a nonce isn't its script's whose tag took in others.
func TestPolicyHandlersAndTimers(t *testing.T) {
	s := onePage(`<!doctype html><script nonce=n>var log = [], got = [];
		document.addEventListener('securitypolicyviolation', function (e) { got.push(e.effectiveDirective + ' ' + (e.target.id || '') + ' ' + (e.lineNumber > 0)); });</script>
		<body><p id=a onclick="got.push('ran')"></p><p id=b></p>
		<script nonce=n data-x="<script "> got.push('ran') </script>
		<script nonce=n>
		b.setAttribute('onclick', "got.push('ran')");
		a.click(); b.click();
		log.push(setTimeout("got.push('ran')", 0), setInterval("got.push('ran')", 0));
		try { eval("1\n//# sourceURL=x.js") } catch (e) { log.push(e.name) }
		setTimeout(function () { log.push(got.join()) }, 50);
		</script>`)
	s.heads = map[string]http.Header{"https://e.com/": {"Content-Security-Policy": {"script-src 'nonce-n'"}}}
	z := scripted(t, s, "https://e.com/")
	waitJS(t, z, `log.length == 4`)
	want := "0|0|EvalError|script-src-attr a false,script-src-elem  true,script-src-attr b true,script-src  true,script-src  true,script-src  true"
	if got := eval(t, z, "log.join('|')"); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
