package web

import (
	"strings"
	"testing"
)

// WebSocketStream reads, writes, and ends as Chrome 159's does.
func TestWebSocketStream(t *testing.T) {
	z, _, _ := socketPage(t)
	eval(t, z, `var out = [], over = false;
function d(e) { return e && e.constructor ? e.constructor.name + "|" + e.name + "|" + e.message + "|" + e.closeCode : String(e); }
function thr(f) { try { return f(); } catch (e) { return d(e); } }
(async function () {
  var w = new WebSocketStream("/chat", {protocols: ["chat"]}), i = await w.opened;
  out.push(Object.keys(i) + " " + i.protocol + " " + w.url.replace(location.host, "HOST"));
  var wr = i.writable.getWriter(), rd = i.readable.getReader();
  await wr.write("héllo"); await wr.write(new Uint8Array([7, 8]).subarray(1)); await wr.write("");
  out.push(JSON.stringify([await rd.read(), Array.from((await rd.read()).value), await rd.read()]));
  out.push("resizable " + d(await wr.write(new ArrayBuffer(1, {maxByteLength: 2})).catch(function (e) { return e; })));
  w.close();
  out.push("closed " + JSON.stringify(await w.closed));

  w = new WebSocketStream("/echo"); i = await w.opened; wr = i.writable.getWriter();
  await wr.write("bye");
  out.push(JSON.stringify(await w.closed) + JSON.stringify(await i.readable.getReader().read()));
  out.push("write after " + d(await wr.write("x").catch(function (e) { return e; })));

  w = new WebSocketStream("/echo"); i = await w.opened;
  i.readable.cancel(new WebSocketError("", {closeCode: 3456, reason: "set"}));
  out.push("cancelled " + JSON.stringify(await w.closed));

  w = new WebSocketStream("/echo"); i = await w.opened; wr = i.writable.getWriter();
  await wr.close();
  out.push("writer closed " + JSON.stringify(await w.closed));

  w = new WebSocketStream("/drop"); i = await w.opened;
  var e = await w.closed.catch(function (e) { return e; });
  out.push("dropped " + d(e) + " " + (e === await i.writable.getWriter().ready.catch(function (e) { return e; })) + " " + (e === await i.readable.getReader().read().catch(function (e) { return e; })));

  w = new WebSocketStream("/404");
  out.push("refused " + d(await w.opened.catch(function (e) { return e; })) + " " + d(await w.closed.catch(function (e) { return e; })));

  var ac = new AbortController(); w = new WebSocketStream("/echo", {signal: ac.signal}); ac.abort();
  out.push("aborted " + d(await w.opened.catch(function (e) { return e; })) + " " + d(await w.closed.catch(function (e) { return e; })));

  out.push(thr(function () { w.close({closeCode: 999}); }));
  out.push(thr(function () { new WebSocketStream("foo:bar"); }));
  out.push(thr(function () { new WebSocketStream("/echo", {protocols: "hi"}); }));
  out.push(d(new WebSocketError("m", {reason: "r"})) + " " + new WebSocketError().closeCode);
  out.push(thr(function () { return d(structuredClone(new WebSocketError("m"))); }));
  over = true;
})().catch(function (e) { out.push("!! " + d(e)); over = true; });`)
	waitJS(t, z, `over`)
	want := `extensions,protocol,readable,writable chat ws://HOST/chat
[{"done":false,"value":"héllo"},[8],{"done":false,"value":""}]
resizable TypeError|TypeError|Failed to execute 'write' on 'WritableStreamDefaultWriter': The provided ArrayBuffer value must not be resizable.|undefined
closed {"closeCode":1005,"reason":""}
{"closeCode":4001,"reason":"done"}{"done":true}
write after DOMException|InvalidStateError|Cannot write to a closed WebSocketStream.|undefined
cancelled {"closeCode":3456,"reason":"set"}
writer closed {"closeCode":1005,"reason":""}
dropped WebSocketError|WebSocketError|WebSocket was not cleanly closed.|1006 true true
refused WebSocketError|WebSocketError|WebSocket closed before handshake complete.|null WebSocketError|WebSocketError|WebSocket was not cleanly closed.|1006
aborted DOMException|AbortError|WebSocket handshake was aborted|undefined DOMException|AbortError|WebSocket handshake was aborted|undefined
DOMException|InvalidAccessError|Failed to execute 'close' on 'WebSocketStream': The close code must be either 1000, or between 3000 and 4999. 999 is neither.|undefined
DOMException|SyntaxError|Failed to construct 'WebSocketStream': The URL's scheme must be either 'http', 'https', 'ws', or 'wss'. 'foo' is not allowed.|undefined
TypeError|TypeError|Failed to construct 'WebSocketStream': Failed to read the 'protocols' property from 'WebSocketStreamOptions': The provided value cannot be converted to a sequence.|undefined
WebSocketError|WebSocketError|m|1000 null
DOMException|DataCloneError|Failed to execute 'structuredClone' on 'Window': WebSocketError object could not be cloned.|undefined`
	if got := eval(t, z, `out.join("\n")`); got != want {
		g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
		for i := range max(len(g), len(w)) {
			if i >= len(g) || i >= len(w) || g[i] != w[i] {
				t.Errorf("line %d:\n got %q\nwant %q", i, append(g, make([]string, 20)...)[i], append(w, make([]string, 20)...)[i])
			}
		}
	}
}
