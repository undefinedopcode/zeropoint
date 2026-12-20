package web

import "testing"

// scheduler.postTask runs tasks by priority (a yield's continuation ahead
// of its priority's tasks), follows a TaskController's changes and
// aborts; and a BYOB read waiting as a fetched body ends is answered
// (it used to wait for ever).
func TestSchedulerAndByob(t *testing.T) {
	z := NewZero(ZeroOptions{Fetcher: pages(map[string]string{
		"https://e.com/":  `<!doctype html><script>var R = {};</script>`,
		"https://e.com/b": `0123456789`,
	}), Scripts: true})
	t.Cleanup(z.Close)
	z.Load("https://e.com/")
	if !z.WaitLoaded(2e9) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, 2e9)
	eval(t, z, `(async function () {
  var log = [];
  await Promise.all([scheduler.postTask(function () { log.push('bg'); }, {priority: 'background'}), scheduler.postTask(function () { log.push('uv1'); }),
    scheduler.postTask(function () { log.push('ub'); }, {priority: 'user-blocking'}), scheduler.postTask(function () { log.push('uv2'); }, {priority: 'user-visible'})]);
  R.order = log.join();
  var c = new TaskController({priority: 'background'}), ev = [], l2 = [];
  c.signal.onprioritychange = function (e) { ev.push(e.previousPriority + '>' + c.signal.priority); };
  var a = scheduler.postTask(function () { l2.push('moved'); }, {signal: c.signal}), b = scheduler.postTask(function () { l2.push('uv'); });
  c.setPriority('user-blocking'); await Promise.all([a, b]);
  R.moved = l2.join() + ' ' + ev.join();
  var k = new TaskController(), p = scheduler.postTask(function () { return 'ran'; }, {signal: k.signal}); k.abort();
  R.abort = await p.catch(function (e) { return e.name; });
  R.value = await scheduler.postTask(function () { return 42; });
  var l3 = []; scheduler.postTask(function () { l3.push('task'); }); await scheduler.yield().then(function () { l3.push('yield'); }); await scheduler.postTask(function () {});
  R.yield = l3.join();
  var r = await fetch('/b'), rd = r.body.getReader({mode: 'byob'}), n = 0;
  for (;;) { var x = await rd.read(new Uint8Array(4)); if (x.done) break; n += x.value.byteLength; }
  R.byob = n;
  R.done = true;
})()`)
	waitJS(t, z, "R.done")
	if got := eval(t, z, `[R.order, R.moved, R.abort, R.value, R.yield, R.byob].join(' | ')`); got != "ub,uv1,uv2,bg | moved,uv background>user-blocking | AbortError | 42 | yield,task | 10" {
		t.Errorf("got %s", got)
	}
}
