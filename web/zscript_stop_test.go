//go:build !sobek

package web

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

// A script stopped for running too long says where it was; a script
// inserted by one that's stopped isn't blamed for its stop (and doesn't
// undo it).
func TestScriptStoppedWhere(t *testing.T) {
	old := scriptTaskLimit
	scriptTaskLimit = 100 * time.Millisecond
	defer func() { scriptTaskLimit = old }()
	z := scripted(t, onePage(`<!doctype html><body><script>
function spin() {
  while (true) {}
}
setTimeout(function tick() { spin(); }, 0);
setTimeout(function () {
  var s = document.createElement("script");
  s.textContent = "while (true) {}";
  var t = Date.now();
  while (Date.now() - t < 60) {}
  document.body.appendChild(s);
  window.after = 1;
}, 10);
</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, time.Second)
	time.Sleep(400 * time.Millisecond)
	z.Settle(testText, 800, 600, time.Second)
	all := strings.Join(z.Console(), "\n")
	if !strings.Contains(all, "too long") || !strings.Contains(all, "at spin (https://e.com/ (inline):3:") ||
		!strings.Contains(all, "at tick (") {
		t.Errorf("no stopped spin in:\n%s", all)
	}
	if strings.Contains(all, "Uncaught interrupted") {
		t.Errorf("an inner script blamed for an outer stop:\n%s", all)
	}
	if got := eval(t, z, `String(window.after)`); got != "undefined" {
		t.Errorf("the outer script went on after its stop: %s", got)
	}
}

// A script stopped for running too long says what it had the page do:
// the layouts it asked for, with their time.
func TestScriptStoppedCost(t *testing.T) {
	old := scriptTaskLimit
	scriptTaskLimit = 100 * time.Millisecond
	defer func() { scriptTaskLimit = old }()
	z := scripted(t, onePage(`<!doctype html><body><p id=m>m</p><script>
setTimeout(function measure() {
  var m = document.getElementById("m");
  for (;;) {
    m.appendChild(document.createElement("i"));
    m.getBoundingClientRect();
  }
}, 0);
</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, time.Second)
	all := strings.Join(z.Console(), "\n")
	if !strings.Contains(all, "too long") || !regexp.MustCompile(`it had the page do \d+ layouts \(\d`).MatchString(all) {
		t.Errorf("no layouts told in:\n%s", all)
	}
}

// The engine's work for a script (layouts it forced) isn't the script's
// time, up to maxEngineGrace times the limit: past that it's stopped.
func TestScriptLimitEngineGrace(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><p>x</p>`), "https://e.com/")
	e := z.js
	const limit = 60 * time.Millisecond
	work := func(engine, wall time.Duration) func() error {
		return func() error {
			e.engineWork.Add(int64(engine))
			time.Sleep(wall)
			return nil
		}
	}
	// two limits' layouts: given the time
	if err := e.guardErr(limit, work(2*limit, 2*limit+limit/2)); err != nil {
		t.Errorf("stopped for the engine's work: %v", err)
	}
	// no engine work: stopped at the limit
	if err := e.guardErr(limit, work(0, 2*limit)); err == nil {
		t.Error("not stopped")
	}
	// more engine work than the grace: stopped all the same
	if err := e.guardErr(limit, work(100*limit, (maxEngineGrace+2)*limit)); err == nil {
		t.Error("not stopped past the grace")
	}
}

// A promise job stopped for running too long takes only itself: the
// jobs queued behind it (other scripts' work) still run. A promise loop
// that runs on past its own limit is dropped, and the page goes on.
func TestScriptStoppedJobKeepsQueue(t *testing.T) {
	old := scriptTaskLimit
	scriptTaskLimit = 100 * time.Millisecond
	defer func() { scriptTaskLimit = old }()
	z := scripted(t, onePage(`<!doctype html><body><script>
setTimeout(function () {
  Promise.resolve().then(function spin() { while (true) {} });
  Promise.resolve().then(function () { window.other = 1; });
}, 0);
setTimeout(function () {
  (function loop() { Promise.resolve().then(loop); })();
}, 20);
setTimeout(function () { window.after = 1; }, 40);
</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, time.Second)
	time.Sleep(600 * time.Millisecond)
	z.Settle(testText, 800, 600, time.Second)
	if got := eval(t, z, `String(window.other) + "," + String(window.after)`); got != "1,1" {
		t.Errorf("other, after: %s\n%s", got, strings.Join(z.Console(), "\n"))
	}
	if all := strings.Join(z.Console(), "\n"); !strings.Contains(all, "at spin (") {
		t.Errorf("no stopped spin in:\n%s", all)
	}
}

// What a callback throws that isn't the engine's Error is reported as
// consoles show it: a DOMException by its stack, another object by its
// properties (not "[object Object]").
func TestThrownObjectReported(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><script>
setTimeout(function () { throw new DOMException("Blocked a frame.", "SecurityError"); }, 0);
setTimeout(function () { throw {code: 3, why: "nope"}; }, 0);
</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, time.Second)
	all := strings.Join(z.Console(), "\n")
	if !strings.Contains(all, "SecurityError: Blocked a frame.") || !strings.Contains(all, `{code: 3, why: "nope"}`) ||
		strings.Contains(all, "[object Object]") {
		t.Errorf("console:\n%s", all)
	}
}
