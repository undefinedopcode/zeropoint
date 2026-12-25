package web

import (
	"context"
	"strings"
	"testing"
	"time"
)

// heldSite is a site some of whose pages come when they're let.
type heldSite struct {
	*site
	hold map[string]chan bool
}

func (s *heldSite) Fetch(ctx context.Context, r *Request) (*Response, error) {
	if c := s.hold[r.URL.String()]; c != nil {
		select {
		case <-c:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return s.site.Fetch(ctx, r)
}

func heldPage(t *testing.T, src string, scripts map[string]string, held ...string) (*Zero, map[string]chan bool) {
	s := &heldSite{site: onePage(src), hold: map[string]chan bool{}}
	for k, v := range scripts {
		s.pages["https://e.com/"+k] = v
	}
	for _, k := range held {
		s.hold["https://e.com/"+k] = make(chan bool)
	}
	z := NewZero(ZeroOptions{Fetcher: s, Scripts: true})
	t.Cleanup(z.Close)
	z.Load("https://e.com/")
	return z, s.hold
}

// logged settles the page till its log (window.L) is want.
func logged(t *testing.T, z *Zero, what, want string) {
	t.Helper()
	got := ""
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		if z.js == nil {
			continue
		}
		if got, _ = z.js.evalString(`(window.L || []).join(" ")`); got == want {
			return
		}
	}
	t.Fatalf("%s: ran %q, want %q", what, got, want)
}

const logPage = `<script>
var L = [];
document.addEventListener("readystatechange", () => L.push(document.readyState));
document.addEventListener("DOMContentLoaded", () => L.push("dcl"));
addEventListener("load", () => L.push("load"));
</script>`

// An async script that's slow holds up nothing but load; one that's come
// runs while the parser waits for another.
func TestAsyncScriptsDontWait(t *testing.T) {
	z, hold := heldPage(t, logPage+`
<script async src=slow.js></script><script async src=quick.js></script>
<p><script src=block.js></script><p id=after><script>L.push("inline:" + document.readyState)</script>
<script defer src=defer.js></script><script type=module>L.push("module")</script>
<script type=module async src=am.js></script>`,
		map[string]string{"slow.js": `L.push("slow"); document.write("<b id=w>")`, "quick.js": `L.push("quick")`,
			"block.js": `L.push("block:" + document.getElementById("after")); document.write("<i id=bw>")`,
			"defer.js": `L.push("defer:" + document.readyState); document.write("<b id=w>")`, "am.js": `L.push("amodule")`},
		"slow.js", "quick.js", "block.js", "am.js")
	logged(t, z, "at first", "")
	close(hold["https://e.com/quick.js"])
	logged(t, z, "quick here", "quick")
	close(hold["https://e.com/block.js"])
	logged(t, z, "block here", "quick block:null inline:loading interactive defer:interactive module dcl")
	close(hold["https://e.com/am.js"])
	logged(t, z, "module here", "quick block:null inline:loading interactive defer:interactive module dcl amodule")
	close(hold["https://e.com/slow.js"])
	logged(t, z, "slow here", "quick block:null inline:loading interactive defer:interactive module dcl amodule slow complete load")
	if got := eval(t, z, `[!!document.getElementById("bw"), !!document.getElementById("w"), document.currentScript].join()`); got != "true,false," {
		t.Errorf("written: %s", got)
	}
}

// Scripts that take long let others have a turn between them.
func TestScriptsTakeTurns(t *testing.T) {
	busy := `for (var t = performance.now(); performance.now() - t < 60;);`
	z, _ := heldPage(t, logPage+`<script>setTimeout(() => L.push("timer"), 0);`+busy+`L.push(1)</script>
<script>`+busy+`L.push(2)</script><script>L.push(3)</script>`, nil)
	logged(t, z, "turns", "1 timer 2 3 interactive dcl complete load")
}

// A script parsed off the page's thread says what's wrong with it, and
// where, as others do.
func TestParsedScriptErrors(t *testing.T) {
	long := "/*" + strings.Repeat("x", parseAside) + "*/"
	z, _ := heldPage(t, `<script>var L = []; onerror = (m, f, l, c) => L.push(m.replace(/ /g, "_"), f.slice(14), l, c)</script>
<script>`+long+`
let a = ;</script>
<script>`+long+` L.push("ok"); null.x</script>
<script src=bad.js></script><script src=let.js></script><script src=let.js></script>`,
		map[string]string{"bad.js": "\n  var = 1", "let.js": "let once = 1"})
	logged(t, z, "errors", "Uncaught_SyntaxError:_Unexpected_token_';'  3 9 ok "+
		"Uncaught_TypeError:_Cannot_read_properties_of_null_(reading_'x')  4 16417 "+
		"Uncaught_SyntaxError:_Unexpected_token_'=' bad.js 2 7 "+
		"Uncaught_SyntaxError:_Identifier_'once'_has_already_been_declared let.js 0 0")
}
