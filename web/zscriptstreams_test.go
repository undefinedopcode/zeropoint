package web

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"
)

// trickle serves /stream in parts, a little apart (a character split
// between two of them), as a server streaming its answer does.
type trickle struct{ *site }

func (s trickle) Fetch(ctx context.Context, r *Request) (*Response, error) {
	if r.URL.Path != "/stream" {
		return s.site.Fetch(ctx, r)
	}
	pr, pw := io.Pipe()
	go func() {
		parts := []string{"one,", "tw\xc3", "\xa9,", "three"} // "twé"
		for _, p := range parts {
			time.Sleep(40 * time.Millisecond)
			if _, err := pw.Write([]byte(p)); err != nil {
				return
			}
		}
		pw.Close()
	}()
	return &Response{URL: r.URL, Status: 200, ContentType: "text/plain", Header: http.Header{}, Body: pr}, nil
}

// waitJS runs the page until cond (JS) is true.
func waitJS(t *testing.T, z *Zero, cond string) {
	t.Helper()
	for i := 0; i < 300; i++ {
		if eval(t, z, cond) == "true" {
			return
		}
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("never: %s (log: %s)", cond, eval(t, z, `log.join(" | ")`))
}

// fetch's Response.body streams the body as the network gives it.
func TestFetchBodyStreams(t *testing.T) {
	s := trickle{onePage(`<!doctype html><script>
var log = [], done = 0;
fetch("/stream").then(function (r) {
  log.push("head:" + r.status + ":" + (r.body instanceof ReadableStream) + ":" + r.bodyUsed);
  var reader = r.body.getReader(), parts = 0, dec = new TextDecoder(), text = "";
  function step() {
    return reader.read().then(function (x) {
      if (x.done) { log.push("read:" + parts + ":" + text + ":" + r.bodyUsed + ":" + r.body.locked); done++; return; }
      parts++;
      text += dec.decode(x.value, {stream: true});
      return step();
    });
  }
  return step();
});
fetch("/stream").then(function (r) {
  var out = "";
  return r.body.pipeThrough(new TextDecoderStream()).pipeTo(new WritableStream({ write: function (c) { out += "[" + c + "]"; } })).then(function () {
    log.push("piped:" + out.replace(/\]\[/g, "").slice(1, -1)); done++;
  });
});
fetch("/stream").then(function (r) {
  var c = r.clone();
  return Promise.all([r.text(), c.text()]).then(function (t) {
    log.push("clone:" + t[0] + ":" + t[1] + ":" + r.bodyUsed);
    return r.text().catch(function (e) { log.push("again:" + e.name); done++; });
  });
});
var ac = new AbortController();
fetch("/stream", {signal: ac.signal}).then(function (r) {
  var reader = r.body.getReader();
  return reader.read().then(function () { ac.abort(); return reader.read(); });
}).catch(function (e) { log.push("aborted:" + e.name); done++; });
</script>`)}
	z := scripted(t, s.site, "https://e.com/", func(o *ZeroOptions) { o.Fetcher = s })
	waitJS(t, z, `done === 4`)
	got := eval(t, z, `log.sort().join(" | ")`)
	want := "aborted:AbortError | again:TypeError | clone:one,twé,three:one,twé,three:true | head:200:true:false | piped:one,twé,three | read:4:one,twé,three:true:true"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// Streams made by the page: pull, tee, pipes, transforms, iteration,
// BYOB reads, and bodies made of them.
func TestStreamsAPI(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><script>
var log = [], done = 0;
function all(rs) {
  var r = rs.getReader(), out = [];
  return (function step() { return r.read().then(function (x) { if (x.done) return out; out.push(x.value); return step(); }); })();
}
// pull, as the queue empties
var n = 0, cancelled = "";
var counter = new ReadableStream({ pull: function (c) { n++; c.enqueue(n); if (n === 3) c.close(); } });
var tees = counter.tee();
Promise.all([all(tees[0]), all(tees[1])]).then(function (r) { log.push("tee:" + r[0] + "/" + r[1] + ":" + counter.locked); done++; });
// locks and cancel
var c2 = new ReadableStream({ start: function (c) { c.enqueue("a"); }, cancel: function (why) { cancelled = why; } });
var rd = c2.getReader();
try { c2.getReader(); } catch (e) { log.push("locked:" + e.name); }
rd.cancel("bye").then(function () { return rd.read(); }).then(function (x) { log.push("cancel:" + cancelled + ":" + x.done); done++; });
// a transform, piped
var upper = new TransformStream({ transform: function (ch, c) { c.enqueue(ch.toUpperCase()); }, flush: function (c) { c.enqueue("!"); } });
all(ReadableStream.from(["a", "b"]).pipeThrough(upper)).then(function (r) { log.push("transform:" + r.join("")); done++; });
// a writable's backpressure and close
var written = [];
var ws = new WritableStream({ write: function (ch) { return new Promise(function (res) { setTimeout(function () { written.push(ch); res(); }, 5); }); } }, new CountQueuingStrategy({ highWaterMark: 2 }));
var w = ws.getWriter();
var sizes = [w.desiredSize];
w.write(1); sizes.push(w.desiredSize); w.write(2); sizes.push(w.desiredSize);
w.close().then(function () { log.push("writable:" + sizes + ":" + written); done++; });
// iteration
(async function () {
  var got = [];
  for await (var v of ReadableStream.from([1, 2, 3])) got.push(v);
  log.push("iterate:" + got); done++;
})().catch(function (e) { log.push("iterate failed:" + e); done++; });
// BYOB
var bytes = new ReadableStream({ type: "bytes", start: function (c) { c.enqueue(new Uint8Array([1, 2, 3, 4, 5])); c.close(); } });
var br = bytes.getReader({ mode: "byob" });
br.read(new Uint8Array(3)).then(function (x) {
  var first = Array.from(x.value);
  return br.read(new Uint8Array(3)).then(function (y) { log.push("byob:" + first + "/" + Array.from(y.value)); done++; });
});
// bodies
new Response(new ReadableStream({ start: function (c) { c.enqueue(new TextEncoder().encode("str")); c.enqueue(new TextEncoder().encode("eam")); c.close(); } })).text()
  .then(function (t) { log.push("response:" + t); done++; });
new Blob(["blob"]).stream().pipeThrough(new TextDecoderStream()).getReader().read().then(function (x) { log.push("blob:" + x.value); done++; });
var plain = new Response("hi");
log.push("plain:" + (plain.body instanceof ReadableStream) + ":" + (new Response(null).body) + ":" + (new Response().body));
// TextDecoder, streaming
var d = new TextDecoder(), e = new TextEncoder().encode("\u00e9\u20ac");
var fatal; try { new TextDecoder("utf-8", {fatal: true}).decode(new Uint8Array([0xc3, 0x28])); fatal = "no"; } catch (x) { fatal = x.name; }
log.push("fatal:" + fatal + ":" + new TextDecoder("utf-8", {fatal: true}).decode(new TextEncoder().encode("ok\ufffd")).length);
log.push("decode:" + d.decode(e.subarray(0, 1), {stream: true}) + d.decode(e.subarray(1, 3), {stream: true}) + d.decode(e.subarray(3)));
// an error, through a pipe
var bad = new ReadableStream({ start: function (c) { c.error(new Error("boom")); } });
bad.pipeTo(new WritableStream()).catch(function (e) { log.push("pipe error:" + e.message); done++; });
</script>`), "https://e.com/")
	waitJS(t, z, `done === 9`)
	got := eval(t, z, `log.sort().join(" | ")`)
	want := "blob:blob | byob:1,2,3/4,5 | cancel:bye:true | decode:\u00e9\u20ac | fatal:TypeError:3 | iterate:1,2,3 | locked:TypeError | pipe error:boom | plain:true:null:null | response:stream | tee:1,2,3/1,2,3:true | transform:AB! | writable:2,1,0:1,2"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A pipe that ends, either way, leaves no rejection nobody heard of (its
// own reader's and writer's are its own).
func TestPipeLeavesNoRejections(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><script>
var log = [], over = false;
addEventListener("unhandledrejection", function (e) { log.push("unhandled " + e.reason); });
addEventListener("error", function (e) { log.push("error " + e.message); });
function src(f) { return new ReadableStream({start: f}); }
(async function () {
  await src(function (c) { c.enqueue(1); c.close(); }).pipeTo(new WritableStream());
  await src(function (c) { c.error("a"); }).pipeTo(new WritableStream()).catch(function (e) { log.push("caught " + e); });
  await src(function (c) { c.enqueue(1); }).pipeTo(new WritableStream({write: function () { throw "b"; }})).catch(function (e) { log.push("caught " + e); });
  var wc, p = src(function (c) { c.enqueue(1); c.enqueue(2); }).pipeTo(new WritableStream({start: function (c) { wc = c; }}));
  wc.error("c");
  await p.catch(function (e) { log.push("caught " + e); });
  var ac = new AbortController(); p = src(function () {}).pipeTo(new WritableStream(), {signal: ac.signal}); ac.abort("d");
  await p.catch(function (e) { log.push("caught " + e); });
  setTimeout(function () { over = true; }, 20);
})();
</script>`), "https://e.com/")
	waitJS(t, z, `over`)
	if got := eval(t, z, `log.join()`); got != "caught a,caught b,caught c,caught d" {
		t.Error(got)
	}
}
