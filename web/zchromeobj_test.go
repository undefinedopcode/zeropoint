package web

import "testing"

// window.chrome is as a page in Chrome 159 has it with no extensions,
// its times the page's own.
func TestWindowChrome(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://v.test/": `<!doctype html><p style="color: ActiveText">x</p><script>
var log = [], done = 0;
addEventListener('load', function () { setTimeout(function () {
  var c = chrome, l = c.loadTimes(), t = performance.timing, d = Object.getOwnPropertyDescriptor(window, 'chrome');
  log.push(Object.keys(c).join(), d.writable && d.enumerable && d.configurable, 'runtime' in c);
  log.push(c.csi.name === '' && 'prototype' in c.csi, c.csi.toString(), 'prototype' in c.app.getDetails);
  log.push(l.requestTime === t.navigationStart / 1000, l.finishLoadTime === t.loadEventEnd / 1000, l.finishLoadTime > 0, l.navigationType);
  log.push(c.csi().startE === t.navigationStart, c.csi().tran, c.app.runningState(), c.app.getDetails());
  try { c.app.getDetails(1); } catch (e) { log.push(String(e)); }
  log.push(getComputedStyle(document.querySelector('p')).color);
  c.app.installState(function (s) { log.push(s); done = 1; });
}, 0); });
</script>`}}, "https://v.test/")
	waitJS(t, z, `done === 1`)
	got := eval(t, z, `log.join(' | ')`)
	want := "loadTimes,csi,app | true | false | true | function () { [native code] } | false | true | true | true | Other | true | 15 | cannot_run |  | " +
		"TypeError: Error in invocation of app.getDetails():  | rgb(255, 0, 0) | not_installed"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
