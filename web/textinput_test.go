package web

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// textInput comes to an editor between beforeinput and input, and stops
// the edit if it's cancelled, as in Chrome.
func TestTextInputEvent(t *testing.T) {
	z := scripted(t, onePage(`<body><div id=d contenteditable><p>ab</p></div><script>var L = [], no = false;
for (const t of ["beforeinput", "textInput", "input"]) document.addEventListener(t, e => { L.push(t + JSON.stringify(e.data) + d.innerHTML); if (no && t === "textInput") e.preventDefault(); });
d.focus(); getSelection().collapse(d.firstChild.firstChild, 1);</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, 50*time.Millisecond)
	z.Key(zp.WebKey{Key: 'x', Text: "x", Pressed: true})
	z.Key(zp.WebKey{Key: zp.KeyEnter, Pressed: true})
	z.Key(zp.WebKey{Key: zp.KeyBackspace, Pressed: true})
	eval(t, z, "no = true")
	z.Key(zp.WebKey{Key: 'y', Text: "y", Pressed: true})
	want := `beforeinput"x"<p>ab</p> textInput"x"<p>ab</p> input"x"<p>axb</p> ` +
		`beforeinputnull<p>axb</p> textInput"\n"<p>axb</p> inputnull<p>ax</p><p>b</p> ` +
		`beforeinputnull<p>ax</p><p>b</p> inputnull<p>axb</p> ` +
		`beforeinput"y"<p>axb</p> textInput"y"<p>axb</p>`
	if got := eval(t, z, "L.join(' ')"); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
