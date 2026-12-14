package web

import "testing"

// Streams in transfer lists: structuredClone and postMessage move them
// (piped across a channel, a stream again where they arrive), locked
// ones can't go; structuredClone's transfer detaches buffers; and what a
// message can't carry (a URL) is a DataCloneError, not an empty object.
func TestStreamTransfer(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><script>
var log = [], done = 0;
function threw(f) { try { f(); return "none"; } catch (e) { return e.name; } }
function read(rs) { var r = rs.getReader(), out = []; return (function step() { return r.read().then(function (x) { if (x.done) return out.join(""); out.push(x.value); return step(); }); })(); }
var rs = new ReadableStream({ start: function (c) { c.enqueue("a"); c.enqueue("b"); c.close(); } });
var moved = structuredClone(rs, { transfer: [rs] });
log.push("cloned:" + (moved instanceof ReadableStream) + ":" + (moved !== rs) + ":" + rs.locked);
read(moved).then(function (s) { log.push("read:" + s); done++; });
var got = "";
var ws = new WritableStream({ write: function (c) { got += c; }, close: function () { log.push("sink:" + got); done++; } });
var mc = new MessageChannel();
mc.port2.onmessage = function (e) { var w = e.data.getWriter(); w.write("x"); w.write("y"); w.close(); };
mc.port1.postMessage(ws, [ws]);
var ts = new TransformStream({ transform: function (c, k) { k.enqueue(c.toUpperCase()); } });
var ts2 = structuredClone(ts, { transfer: [ts] });
var w2 = ts2.writable.getWriter(); w2.write("q"); w2.close();
read(ts2.readable).then(function (s) { log.push("ts:" + (ts2 instanceof TransformStream) + ":" + s); done++; });
var locked = new ReadableStream(); locked.getReader();
log.push("locked:" + threw(function () { structuredClone(locked, { transfer: [locked] }); }));
var buf = new Uint8Array([1, 2, 3]).buffer, c = structuredClone({ b: buf }, { transfer: [buf] });
log.push("buf:" + buf.byteLength + ":" + buf.detached + ":" + new Uint8Array(c.b).join(""));
log.push("url:" + threw(function () { new MessageChannel().port1.postMessage(new URL("https://x.test/")); }));
log.push("untransferred:" + threw(function () { structuredClone(new ReadableStream()); }));
</script>`), "https://e.com/")
	waitJS(t, z, `done === 3`)
	got := eval(t, z, `log.sort().join(" | ")`)
	want := "buf:0:true:123 | cloned:true:true:true | locked:DataCloneError | read:ab | sink:xy | ts:true:Q | untransferred:DataCloneError | url:DataCloneError"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
