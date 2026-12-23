//go:build !sobek

package web

import "testing"

// What nothing catches is told to the window as an error event, whose
// message, place and error are Chrome's (recorded from Chrome 159).
func TestUncaughtErrors(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><div id=d></div><script>
var got = [], ret = false;
window.onerror = function (m, f, l, c, e) { got.push([arguments.length, m, l, c, e && e.message].join('|')); return ret; };
</script><script>
  throw new Error('one');
</script><script>
function f() { undefinedThing(); }
try { throw new Error('orig') } catch (e) { got.push('caught') }
queueMicrotask(function () { throw 7; });
f();
</script></body>`), "https://e.com/")
	want := "5|Uncaught Error: one|"
	if g := eval(t, z, `got[0]`); len(g) < len(want) || g[:len(want)] != want {
		t.Errorf("a script's: %q", g)
	}
	for _, c := range []struct{ js, want string }{
		{`got.slice(1).map(function (s) { return s.split('|').slice(0, 2).join('|'); }).join()`, "caught,5|Uncaught ReferenceError: undefinedThing is not defined,5|Uncaught 7"},
		{`got = []; d.addEventListener('x', function () { throw {}; }); d.dispatchEvent(new Event('x')); got[0].split('|')[1]`, "Uncaught [object Object]"},
		{`got = []; reportError(new TypeError('r')); reportError(undefined); got.map(function (s) { return s.split('|')[1]; }).join()`, "Uncaught TypeError: r,Uncaught undefined"},
		{`try { reportError(); 'no' } catch (e) { e.name }`, "TypeError"},
		{`ret = true; var seen; addEventListener('error', function (e) { seen = e.isTrusted + ' ' + e.cancelable; }, { once: true }); reportError(1); seen`, "true true"},
		{`ret = true; dispatchEvent(new ErrorEvent('error', { cancelable: true }))`, "false"},
	} {
		if g := eval(t, z, c.js); g != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.js, g, c.want)
		}
	}
}

// An on<type> attribute set after the property is the handler; <body>'s are
// the window's; a handler runs where it was first set among listeners.
func TestEventHandlers(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><div id=d></div><input type=checkbox id=c><input type=radio name=r id=r1 checked><input type=radio name=r id=r2><form id=f><button id=b><span id=s>x</span></button></form></body>`), "https://e.com/")
	for _, c := range []struct{ js, want string }{
		{`var o = []; d.onclick = function () { o.push('prop'); }; d.setAttribute('onclick', 'o.push("attr")'); d.click(); d.onclick = function () { o.push('prop2'); }; d.click(); d.removeAttribute('onclick'); d.click(); o + ' ' + d.onclick`, "attr,prop2 null"},
		{`o = []; d.addEventListener('y', function () { o.push(1); }); d.onclick = null; d.addEventListener('click', function () { o.push(1); }); d.onclick = function () { o.push(2); }; d.addEventListener('click', function () { o.push(3); }); d.click(); o.join()`, "1,2,3"},
		{`document.body.onblur = function g() {}; window.onblur === document.body.onblur && window.onblur.name`, "g"},
		{`document.body.setAttribute('onerror', '1'); String(onerror.length) + onerror.name`, "5onerror"},
		{`o = []; d.addEventListener('z', function () { o.push('b'); }); d.addEventListener('z', function () { o.push('c'); }, true); d.dispatchEvent(new Event('z')); o.join()`, "c,b"},
		{`try { document.dispatchEvent(document.createEvent('Event')) } catch (e) { e.name }`, "InvalidStateError"},
		// a click has changed a checkbox by the time it's told
		{`o = []; c.onclick = function () { o.push(c.checked); }; c.onchange = function (e) { o.push('change ' + e.isTrusted); }; c.click(); c.dispatchEvent(new MouseEvent('click')); o.join()`, "true,change true,false,change true"},
		{`c.onclick = function () { return false; }; c.click(); c.checked`, "false"},
		{`r2.onclick = function (e) { o = r1.checked + ' ' + r2.checked; e.preventDefault(); }; r2.click(); o + ' ' + r1.checked + ' ' + r2.checked`, "false true true false"},
		{`o = []; f.onsubmit = function (e) { o.push(e.submitter.id); return false; }; s.dispatchEvent(new MouseEvent('click', { bubbles: true })); s.dispatchEvent(new MouseEvent('click')); s.dispatchEvent(new Event('click', { bubbles: true })); o.join()`, "b"},
	} {
		if g := eval(t, z, c.js); g != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.js, g, c.want)
		}
	}
}

func TestObservable(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><div id=d></div></body>`), "https://e.com/")
	for _, c := range []struct{ js, want string }{
		{`var o = []; new Observable(function (s) { s.next(1); s.next(2); s.complete(); }).map(function (x) { return x * 2; }).subscribe({ next: function (x) { o.push(x); }, complete: function () { o.push('done'); } }); o.join()`, "2,4,done"},
		{`o = []; var ac = new AbortController(); d.when('x').subscribe(function (e) { o.push(e.type); }, { signal: ac.signal }); d.dispatchEvent(new Event('x')); ac.abort(); d.dispatchEvent(new Event('x')); o.join()`, "x"},
		{`o = []; Observable.from([1, 2, 3, 4]).filter(function (x) { return x % 2; }).take(1).subscribe(function (x) { o.push(x); }); o.join()`, "1"},
		{`Observable.prototype.subscribe.length + ' ' + AbortSignal.any([AbortSignal.abort(3)]).reason`, "0 3"},
	} {
		if g := eval(t, z, c.js); g != c.want {
			t.Errorf("%s\n got %s\nwant %s", c.js, g, c.want)
		}
	}
}
