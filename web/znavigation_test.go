package web

import "testing"

// The Navigation API: navigate events for the page's navigations (an
// API navigation to a fragment, one to another URL intercepted into a
// same-document one, a cancelled one, pushState, a traversal back, a
// link click intercepted), currententrychange, entries' state, and
// navigation.back.
func TestNavigationAPI(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://n.test/": `<!doctype html><div id=frag></div><a id=lnk href="/other">o</a>
<script>
var log = [], done = false;
var sleep = function (ms) { return new Promise(function (r) { setTimeout(r, ms); }); };
addEventListener('load', function () { setTimeout(async function () {
  var nav = function (e) { log.push('nav:' + e.navigationType + ':' + e.canIntercept + ':' + e.hashChange + ':' + e.destination.sameDocument); };
  navigation.addEventListener('navigate', nav);
  navigation.addEventListener('currententrychange', function (e) { log.push('cec:' + e.navigationType); });
  var r = navigation.navigate('#frag', {state: {s: 1}});
  await r.finished;
  log.push('state:' + JSON.stringify(navigation.currentEntry.getState()) + ' ' + location.hash);
  navigation.addEventListener('navigate', function (e) { e.intercept({handler: async function () { await sleep(5); log.push('handler:' + location.pathname); }}); }, {once: true});
  r = navigation.navigate('/spa/one', {state: {p: 1}});
  var c = await r.committed; await r.finished;
  log.push('fin:' + c.url.replace('https://n.test', '') + ':' + JSON.stringify(c.getState()));
  navigation.addEventListener('navigate', function (e) { e.preventDefault(); }, {once: true});
  try { await navigation.navigate('/spa/no').finished; } catch (e) { log.push('cancelled:' + e.name + ':' + location.pathname); }
  history.pushState(null, '', '/spa/two');
  log.push('entries:' + navigation.entries().length + ':' + navigation.currentEntry.index + ':' + navigation.canGoBack);
  await navigation.back().finished;
  log.push('back:' + location.pathname + ':' + navigation.canGoForward);
  navigation.addEventListener('navigate', function (e) { e.intercept(); }, {once: true});
  document.getElementById('lnk').click();
  await sleep(10);
  log.push('link:' + location.pathname + ':' + !!document.getElementById('lnk'));
  done = true;
}, 0); });
</script>`}}, "https://n.test/")
	waitJS(t, z, `done`)
	got := eval(t, z, `log.join(' | ')`)
	want := "nav:push:true:true:true | cec:push | state:{\"s\":1} #frag | nav:push:true:false:false | cec:push | handler:/spa/one | fin:/spa/one:{\"p\":1} | " +
		"nav:push:true:false:false | cancelled:AbortError:/spa/one | nav:push:true:false:true | cec:push | entries:4:3:true | " +
		"nav:traverse:true:false:true | cec:traverse | back:/spa/one:true | nav:push:true:false:false | cec:push | link:/other:true"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// An event handler that returns a window (onload = () => window.open(...))
// doesn't hang the page: what it returns is only checked for false.
func TestHandlerReturnsWindow(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://w.test/": `<!doctype html><script>
var done = false;
onload = function () { return window; };
addEventListener('load', function () { setTimeout(function () { done = true; }, 0); });
</script>`}}, "https://w.test/")
	waitJS(t, z, `done`)
}
