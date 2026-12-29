package web

import (
	"net/http"
	"testing"
)

// Content Security Policy's script-src: inline scripts by nonce or hash,
// scripts from URLs by source, handler attributes, eval and its kin; a
// meta policy counts from where it is; report-only reports and refuses
// nothing.
func TestCSPScripts(t *testing.T) {
	h := http.Header{}
	h.Set("Content-Security-Policy", "script-src 'self' 'nonce-abc' 'sha256-jQRtno2tPX4Yu55PCYL5wYgRKPAOd6L/sGBx8EBeRyg='; img-src *")
	page := `<!doctype html><script nonce=abc>var log = [];
document.addEventListener("securitypolicyviolation", function (e) { log.push("violation " + e.effectiveDirective + " " + e.blockedURI + " " + e.disposition + " " + (e instanceof SecurityPolicyViolationEvent)); });
</script>
<script>log.push("no nonce");</script>
<script>log.push("hashed");</script>
<script src="/ok.js"></script>
<script src="https://other.test/x.js" onerror="log.push('onerror ran')"></script>
<script nonce=abc>
try { eval("1"); log.push("eval ran"); } catch (e) { log.push(e.name); }
try { new Function("return 1"); log.push("Function ran"); } catch (e) { log.push(e.name); }
setTimeout("log.push('timer string ran')", 0);
</script>
<button id=b onclick="log.push('onclick ran')"></button>`
	s := &site{pages: map[string]string{"https://e.com/": page, "https://e.com/ok.js": `log.push("same origin");`, "https://other.test/x.js": `log.push("other origin");`},
		heads: map[string]http.Header{"https://e.com/": h}}
	z := scripted(t, s, "https://e.com/")
	eval(t, z, `b.click()`)
	waitJS(t, z, `log.filter(function (x) { return x.indexOf("violation") === 0; }).length >= 7`)
	got := eval(t, z, `log.filter(function (x) { return x.indexOf("violation") !== 0; }).join()`)
	if got != "hashed,same origin,EvalError,EvalError" {
		t.Errorf("ran: %s", got)
	}
	got = eval(t, z, `log.filter(function (x) { return x.indexOf("violation") === 0; }).sort().join("\n")`)
	want := `violation script-src eval enforce true
violation script-src eval enforce true
violation script-src eval enforce true
violation script-src-attr inline enforce true
violation script-src-attr inline enforce true
violation script-src-elem https://other.test/x.js enforce true
violation script-src-elem inline enforce true`
	if got != want {
		t.Errorf("violations:\n%s\nwant\n%s", got, want)
	}

	// A meta policy, from where it is; eval refused.
	z = scripted(t, onePage(`<!doctype html><head><script>var log = ["before"];</script>
<meta http-equiv="Content-Security-Policy" content="script-src 'unsafe-inline'">
<script>log.push("inline"); try { eval("1"); log.push("eval"); } catch (e) { log.push(e.name); }</script></head>`), "https://e.com/")
	if got := eval(t, z, `log.join()`); got != "before,inline,EvalError" {
		t.Errorf("meta: %s", got)
	}

	// Report-only: everything runs.
	h = http.Header{}
	h.Set("Content-Security-Policy-Report-Only", "script-src 'none'")
	s = &site{pages: map[string]string{"https://e.com/": `<script>var log = []; document.addEventListener("securitypolicyviolation", function (e) { log.push(e.disposition); });
log.push(eval("'eval'"));</script>`}, heads: map[string]http.Header{"https://e.com/": h}}
	z = scripted(t, s, "https://e.com/")
	waitJS(t, z, `log.length >= 3`)
	if got := eval(t, z, `log.join()`); got != "eval,report,report" {
		t.Errorf("report-only: %s", got)
	}
}
