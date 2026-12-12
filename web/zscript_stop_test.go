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
