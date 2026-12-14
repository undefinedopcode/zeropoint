package web

import (
	"testing"
	"time"
)

// Streams as the standard has them: a byte stream's BYOB request filled
// with respond and by enqueue, autoAllocateChunkSize, read's min, the
// buffer transferred away, a byte tee, pipeTo's write order and its abort
// by a signal, a transform's flush, ReadableStream.from and values with
// preventCancel, the strategies' cached size and enumerable members.
func TestStreamsConformance(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><script>
var log = [], done = false;
function threw(f) { try { f(); return "none"; } catch (e) { return e.name; } }
(async function () {
  var rs = new ReadableStream({ type: "bytes", pull: function (c) {
    var r = c.byobRequest; r.view[0] = 7; r.view[1] = 8; r.respond(2);
  } });
  var rd = rs.getReader({ mode: "byob" }), buf = new ArrayBuffer(4);
  var res = await rd.read(new Uint8Array(buf));
  log.push(buf.byteLength, res.value.byteLength, res.value.buffer.byteLength, res.value.join(""));
  var n = 0, rs2 = new ReadableStream({ type: "bytes", autoAllocateChunkSize: 3, pull: function (c) {
    if (n++ === 2) { c.close(); c.byobRequest.respond(0); return; }
    c.byobRequest.view.set([n, n, n]); c.byobRequest.respond(3);
  } });
  var r2 = await rs2.getReader({ mode: "byob" }).read(new Uint16Array(3), { min: 3 });
  log.push(r2.value.constructor.name, r2.value.length, r2.done);
  var t = new ReadableStream({ type: "bytes", start: function (c) { c.enqueue(new Uint8Array([1, 2])); c.close(); } }).tee();
  var a = await t[0].getReader().read(), b = await t[1].getReader().read();
  log.push(a.value.join(""), b.value.join(""), a.value.buffer !== b.value.buffer);
  var order = [], ws = new WritableStream({ write: function (c) { order.push("w" + c); return new Promise(function (r) { setTimeout(r, 1); }); },
    close: function () { order.push("close"); } }, new CountQueuingStrategy({ highWaterMark: 2 }));
  await ReadableStream.from([1, 2, 3]).pipeTo(ws);
  log.push(order.join(","));
  var ac = new AbortController(), aborted = [];
  var p = new ReadableStream({ cancel: function (r) { aborted.push("cancel:" + r); } }).pipeTo(new WritableStream({ abort: function (r) { aborted.push("abort:" + r); } }), { signal: ac.signal });
  ac.abort("x");
  try { await p; } catch (e) { aborted.push("rejected:" + e); }
  log.push(aborted.join(","));
  var ts = new TransformStream({ transform: function (c, ctl) { ctl.enqueue(c * 2); }, flush: function (ctl) { ctl.enqueue("end"); } });
  var w = ts.writable.getWriter(); w.write(1); w.write(2); w.close();
  var got = [];
  for await (var v of ts.readable) got.push(v);
  log.push(got.join(","));
  var canceled = false, src = new ReadableStream({ start: function (c) { c.enqueue("a"); c.enqueue("b"); }, cancel: function () { canceled = true; } });
  for await (var v2 of src.values({ preventCancel: true })) break;
  log.push(canceled, src.locked, (await src.getReader().read()).value);
  var q = new ByteLengthQueuingStrategy({ highWaterMark: 1 });
  log.push(q.size === new ByteLengthQueuingStrategy({ highWaterMark: 2 }).size, Object.keys(ReadableStream.prototype).join(","),
    threw(function () { new ReadableStreamBYOBRequest(); }), threw(function () { new ReadableStream({ type: "bytes" }).getReader().read.call({}); }));
})().then(function () { done = true; }, function (e) { log.push("err " + e); done = true; });
</script>`), "https://e.com/")
	for i := 0; i < 10; i++ {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
	}
	waitJS(t, z, `done`)
	got := eval(t, z, `JSON.stringify(log)`)
	want := `[0,2,4,"78","Uint16Array",3,false,"12","12",true,"w1,w2,w3,close","abort:x,cancel:x,rejected:x","2,4,end",false,false,"b",` +
		`true,"locked,cancel,getReader,pipeThrough,pipeTo,tee,values","TypeError","none"]`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
