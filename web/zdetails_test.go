package web

import (
	"testing"
	"time"
)

// <details>: closed, only its summary is laid out; clicking the summary
// opens and closes it; a toggle event follows (one for several changes
// in a task); of those with the same name only one stays open.
func TestDetails(t *testing.T) {
	s := &site{pages: map[string]string{"https://d.test/": `<!doctype html><body>
<details id=d><summary id=s>S</summary><p>one</p>bare text<p>two</p></details>
<details id=a name=g open><summary>A</summary>a</details><details id=b name=g><summary>B</summary>b</details>`}}
	z := scripted(t, s, "https://d.test/")
	z.Settle(testText, 800, 600, 50*time.Millisecond)
	eval(t, z, `var d = document.getElementById("d"), log = [];
d.ontoggle = function (e) { log.push(e.oldState + ">" + e.newState); };
var closedH = d.offsetHeight;
document.getElementById("s").click();
var out = [d.open, d.offsetHeight > closedH];
d.open = false; d.open = true; d.open = false;
document.getElementById("b").open = true;
out.push(document.getElementById("a").open, document.getElementById("b").open);`)
	for i := 0; i < 5; i++ {
		z.Settle(testText, 800, 600, 20*time.Millisecond)
	}
	if got, want := eval(t, z, `JSON.stringify([out, log])`), `[[true,true,false,true],["closed>closed"]]`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
