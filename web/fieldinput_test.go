package web

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

const fieldInputPage = `<!doctype html><title>x</title><body><form><input id=q value=12 maxlength=5><input id=n type=number><textarea id=t></textarea></form><script>
var L = [], S = 0, no = "", up = false;
document.forms[0].addEventListener("submit", e => { S++; e.preventDefault(); });
for (const t of ["keydown", "beforeinput", "textInput", "input", "paste", "cut", "copy"]) document.addEventListener(t, e => {
  if (t !== "keydown") L.push(t + " " + (e.inputType || (e.clipboardData && e.clipboardData.getData("text/plain")) || "") + " " + e.data + " " + e.target.value + ":" + e.target.selectionStart);
  if (t === no) e.preventDefault();
  if (t === "input" && up && e.target.value !== e.target.value.toUpperCase()) e.target.value = e.target.value.toUpperCase();
});
function log() { var l = L.join("~"); L = []; return l; }
</script>`

// The page hears of an edit before it's made, and may refuse it.
func TestFieldInput(t *testing.T) {
	z := scripted(t, onePage(fieldInputPage), "https://e.com/")
	z.Settle(testText, 800, 600, 50*time.Millisecond)
	typ := func(keys ...zp.WebKey) {
		for _, k := range keys {
			k.Pressed = true
			if k.Text == "" && k.Key < 0x7f && k.Key > 32 && k.Mods == 0 {
				k.Text = string(rune(k.Key))
			}
			z.TypeKey(k)
			k.Pressed = false
			z.TypeKey(k)
		}
	}
	for _, c := range []struct {
		js   string
		keys []zp.WebKey
		want string
	}{
		{`q.focus(); q.setSelectionRange(1, 1)`, []zp.WebKey{{Key: 'x'}, {Key: zp.KeyBackspace}, {Key: zp.KeyDelete}},
			"beforeinput insertText x 12:1~textInput  x 12:1~input insertText x 1x2:2~beforeinput deleteContentBackward null 1x2:2~input deleteContentBackward null 12:1~" +
				"beforeinput deleteContentForward null 12:1~input deleteContentForward null 1:1"},
		{`q.value = "12"; q.setSelectionRange(1, 1); no = "beforeinput"`, []zp.WebKey{{Key: 'x'}, {Key: zp.KeyEnter}},
			"beforeinput insertText x 12:1~beforeinput insertLineBreak null 12:1"},
		{`no = "keydown"`, []zp.WebKey{{Key: 'x'}, {Key: zp.KeyEnter}}, ""},
		{`no = ""; up = true`, []zp.WebKey{{Key: 'x'}}, "beforeinput insertText x 12:1~textInput  x 12:1~input insertText x 1x2:2"},
		{`up = false; no = "textInput"; q.value = "12"; q.setSelectionRange(1, 1)`, []zp.WebKey{{Key: 'x'}}, "beforeinput insertText x 12:1~textInput  x 12:1"},
		{`no = ""; q.value = "12345"`, []zp.WebKey{{Key: 'x'}, {Key: zp.KeyEnter}}, "beforeinput insertLineBreak null 12345:5"},
		{`t.focus()`, []zp.WebKey{{Key: 'a'}, {Key: zp.KeyEnter}},
			"beforeinput insertText a :0~textInput  a :0~input insertText a a:1~beforeinput insertLineBreak null a:1~textInput  \n a:1~input insertLineBreak null a\n:2"},
	} {
		eval(t, z, c.js)
		eval(t, z, "log()")
		typ(c.keys...)
		if got := eval(t, z, "log()"); got != c.want {
			t.Errorf("%s:\n got %q\nwant %q", c.js, got, c.want)
		}
	}
	if got := eval(t, z, "S+' '+q.value"); got != "0 12345" { // (two fields and no button: Enter doesn't send it)
		t.Error(got)
	}
	// Keys go where keydown moves the focus; a field hidden has none.
	eval(t, z, `n.value = q.value = "", n.focus(), n.onkeydown = () => q.focus()`)
	typ(zp.WebKey{Key: '7'}, zp.WebKey{Key: '8'})
	if got := eval(t, z, "n.value + '/' + q.value + q.selectionStart"); got != "/782" {
		t.Error("moved:", got)
	}
	eval(t, z, `n.onkeydown = null; q.onkeydown = () => { q.style.display = "none" }`)
	typ(zp.WebKey{Key: '9'})
	if got := eval(t, z, "q.value + document.execCommand('insertText', false, 'z')"); got != "78false" {
		t.Error("hidden:", got)
	}
	for _, c := range []struct{ was, put, want string }{{"", "1.2.e.4.", "1.2e4"}, {"", "--+1-e-3", "--1e3"}, {"", "a2b3", "23"}, {"1e5", "-", ""},
		{"", "-.5-e51", "-.5-e51"}, {"12e", "-4", "-4"}, {"", "1,234.5", "1234.5"}} {
		if got := limitNumber(c.was, c.put, ""); got != c.want {
			t.Errorf("%q in %q: %q, want %q", c.put, c.was, got, c.want)
		}
	}
	if got := limitNumber("", "-+", "1e5"); got != "-" {
		t.Error(got)
	}
}

// On a thread of its own the page hears of a key once the field's control
// has done it: what it refuses is undone.
func TestFieldRefusedThreaded(t *testing.T) {
	w := newThreadWindow(t, fieldInputPage)
	look := func(f func()) {
		done := make(chan bool)
		w.peek(func() { defer close(done); f() })
		<-done
	}
	var id string
	w.until(t, 5*time.Second, "loaded", func() bool {
		look(func() {
			if w.z.scriptsOn() != nil && w.z.cur != nil && w.z.form != nil && w.z.cur.dom.ByID("t") != nil {
				w.z.setFocus(w.z.cur.dom.ByID("q"), true)
				id = w.z.FocusedField()
			}
		})
		return id != ""
	})
	run := func(js string) (s string) {
		look(func() { s = eval(t, w.z, js) })
		return s
	}
	press := func(k zp.WebKey, was, now string) {
		k.Pressed = true
		w.z.ControlKey(id, k)
		n, m := len(was), len(now)
		var sels uint64
		look(func() { sels = w.z.form.value(w.z.form.byID[id]).sels })
		w.z.ControlEvent(zp.SelectionChanged{ID: id, Anchor: m, Caret: m, Edition: sels})
		w.z.ControlEvent(zp.TextChanged{ID: id, Text: now, Edit: &zp.TextEdit{Was: was, Anchor: n, Caret: n}})
	}
	edition := func() (n uint64) {
		look(func() { f := w.z.fieldOf(id); n = w.z.form.value(f).edition })
		return n
	}
	run("log(), no = 'keydown'")
	at := edition()
	press(zp.WebKey{Key: 'a', Text: "a"}, "12", "12a")
	w.z.ControlKey(id, zp.WebKey{Key: zp.KeyEnter, Pressed: true})
	w.z.ControlEvent(zp.Submit{ID: id})
	if got := run("q.value + S + log()"); got != "120" || edition() == at {
		t.Errorf("refused at keydown: %q", got)
	}
	// Typed on, before the control had heard: only what's let in is there.
	run("no = ''")
	press(zp.WebKey{Key: 'b', Text: "b"}, "12a", "12ab")
	if got := run("q.value + ' ' + q.selectionStart"); got != "12b 3" {
		t.Errorf("typed after one refused: %q", got)
	}
	// A paste the page does itself.
	run("log(), no = 'paste'")
	press(zp.WebKey{Key: 'v', Mods: zp.ModCtrl, Pasting: true, Paste: "987654"}, "12b", "12b98")
	if got := run("q.value + ' ' + log()"); got != "12b paste 987654 undefined 12b:3" {
		t.Errorf("paste: %q", got)
	}
	run("no = ''")
	press(zp.WebKey{Key: 'v', Mods: zp.ModCtrl, Pasting: true, Paste: "987654"}, "12b", "12b98")
	if got := run("log()"); got != "paste 987654 undefined 12b:3~beforeinput insertFromPaste 98 12b:3~textInput  98 12b:3~input insertFromPaste 98 12b98:5" {
		t.Errorf("pasted: %q", got)
	}
}
