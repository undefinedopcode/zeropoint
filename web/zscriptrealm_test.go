package web

import (
	"testing"
	"time"
)

// A same-origin window's globals and objects, from another window: read,
// called, set, constructed, with identity kept and exceptions carried;
// a cross-origin one's stay out of reach.
func TestSameOriginWindowObjects(t *testing.T) {
	z := framed(t, map[string]string{
		"https://a.com/": `<!doctype html><body><script>
var log = [];
// A fresh about:blank frame's built-ins (as reCAPTCHA takes its JSON).
var f = document.createElement("iframe");
f.style.display = "none";
document.body.appendChild(f);
var w = f.contentWindow;
var saved = Array.prototype.toJSON;
log.push("json:" + typeof w.JSON + ":" + w.JSON.parse('{"a":[1,2]}').a[1] + ":" + w.JSON.stringify({b: [3]}));
log.push("ident:" + (w.JSON === w.JSON) + ":" + (w.JSON !== JSON) + ":" + (w.Array.isArray([])) + ":" + Array.isArray(new w.Array(1, 2)));
log.push("realm:" + (new w.Array() instanceof Array) + ":" + (new w.Array() instanceof w.Array));
w.shared = {n: 1};
log.push("set:" + w.eval("shared.n + 1") + ":" + (w.shared === window.shared || w.shared.n));
w.eval("function twice(f, x) { return f(f(x)); } var Pt = function (x) { this.x = x; };");
log.push("call:" + w.twice(function (x) { return x * 3; }, 2) + ":" + new w.Pt(5).x + ":" + (typeof w.twice));
try { w.eval("throw new TypeError('inner')"); } catch (e) { log.push("threw:" + e.name + ":" + e.message + ":" + (e instanceof TypeError)); }
log.push("back:" + (w.eval("parent") === window) + ":" + (w.eval("parent.document") === document) + ":" + (w.document.defaultView === w));
log.push("keys:" + ("JSON" in w) + ":" + ("nope" in w) + ":" + Object.keys(w.eval("({p: 1, q: 2})")).join(","));
delete w.shared;
log.push("deleted:" + typeof w.shared);
</script><iframe id=other src="https://b.com/"></iframe>`,
		"https://b.com/": `<!doctype html><script>var secret = 1;</script>`,
	})
	z.Settle(testText, 800, 600, 2*time.Second)
	want := `json:object:2:{"b":[3]}|ident:true:true:true:true|realm:false:true|set:2:1|call:18:5:function|threw:TypeError:inner:false|back:true:true:true|keys:true:false:p,q|deleted:undefined`
	if got := eval(t, z, `log.join("|")`); got != want {
		t.Errorf("log:\n got %s\nwant %s", got, want)
	}
	// (reading what HTML doesn't let other origins reach throws, as
	// setting it does)
	if got := eval(t, z, `var o = document.getElementById("other").contentWindow; function threw(f) { try { f(); return "none"; } catch (e) { return e.name; } } [threw(function () { return o.secret; }), threw(function () { return o.JSON; }), threw(function () { o.secret = 2; }), typeof o.postMessage].join(":")`); got != "SecurityError:SecurityError:SecurityError:function" {
		t.Errorf("a cross-origin window: %s", got)
	}
}
