package web

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

// copied is what's been put on the clipboard last, by type.
func copied(z *Zero) map[string]string {
	var out map[string]string
	for _, e := range zupdate(z).Effects {
		if c, ok := e.(zp.WebCopied); ok {
			out = map[string]string{}
			if c.Items == nil {
				out["text/plain"] = c.Text
			}
			for _, it := range c.Items {
				out[it.MIME] = string(it.Data)
			}
		}
	}
	return out
}

func testPNG(t *testing.T) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// What's copied of a page is put there as HTML too, with the styles it has
// from where it is and its addresses whole, as Chrome does.
func TestCopyHTML(t *testing.T) {
	z := scripted(t, onePage(`<base href="/d/"><style>body{font:16px serif;color:#222}.k{color:red}</style>
<p id=a>One <b>two</b> <a href="x.html">link</a> end</p><ul id=u><li>i</li><li class=k>ii</li></ul>
<div id=h>vis<span style="display:none">no</span><!--c--><script>1</script></div>`), "https://e.com/")
	copyOf := func(id string) string {
		eval(t, z, `getSelection().selectAllChildren(document.getElementById("`+id+`"))`)
		z.Key(zp.WebKey{Key: 'c', Mods: zp.ModCtrl, Pressed: true})
		return strings.TrimPrefix(copied(z)["text/html"], htmlMark)
	}
	got := copyOf("a")
	for _, want := range []string{`<span style="color: rgb(34, 34, 34); font-family: serif; font-size: 16px; font-style: normal;`, `display: inline !important; float: none;">One </span><b style="color: rgb(34, 34, 34);`,
		`">two</b>`, `<a href="https://e.com/d/x.html" style="font-family: serif;`, `"> end</span>`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}
	if got = copyOf("u"); !strings.HasPrefix(got, `<ul id="u" style="color: rgb(34, 34, 34);`) || !strings.HasSuffix(got, `"><li>i</li><li class="k" style="color: rgb(255, 0, 0);">ii</li></ul>`) {
		t.Errorf("list: %s", got)
	}
	if got = copyOf("h"); strings.Count(got, "<") != 2 || !strings.HasSuffix(got, ">vis</span>") {
		t.Errorf("hidden: %s", got)
	}
	// What the page puts there instead, in types of its own too.
	eval(t, z, `addEventListener("copy", e => { e.preventDefault(); e.clipboardData.setData("text/html", "<b>x</b>"); e.clipboardData.setData("text/foo", "é𝄞") })`)
	z.Key(zp.WebKey{Key: 'c', Mods: zp.ModCtrl, Pressed: true})
	c := copied(z)
	if c["text/html"] != htmlMark+"<b>x</b>" || c["text/plain"] != "" {
		t.Errorf("the page's: %q", c)
	}
	if l := unpackCustom([]byte(c[customType])); len(l) != 1 || l[0] != [2]string{"text/foo", "é𝄞"} {
		t.Errorf("its own type: %q", l)
	}
}

// Pastes: the page's event has the clipboard's types, pictures and files,
// and an editor takes formatted text, without what could run.
func TestPasteHTML(t *testing.T) {
	f := filepath.Join(t.TempDir(), "a b.txt")
	if err := os.WriteFile(f, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	z := scripted(t, onePage(`<div id=e contenteditable>XZ</div><div id=p contenteditable=plaintext-only></div><script>
var L = [], kept;
addEventListener("paste", ev => { var d = kept = ev.clipboardData; d.setData("text/plain", "changed");
	L.push([ev.target.id, d.types, d.getData("text/plain"), d.getData("text/html"), [...d.files].map(f => f.name + " " + f.type + " " + f.size)].join("|")) });
e.addEventListener("input", ev => L.push(ev.inputType + " " + ev.data + " " + ev.dataTransfer.getData("text/html")));
</script>`), "https://e.com/")
	paste := func(at, text string, items ...zp.ClipData) string {
		eval(t, z, `L = []; document.getElementById("`+at+`").focus(); getSelection().collapse(`+at+`.firstChild || `+at+`, `+at+`.firstChild ? 1 : 0)`)
		z.Key(zp.WebKey{Key: 'v', Mods: zp.ModCtrl, Pressed: true, Pasting: true, Paste: text, PasteItems: items})
		return eval(t, z, `L.join("\n")`)
	}
	html := func(s string) zp.ClipData { return zp.ClipData{MIME: "text/html", Data: []byte(s)} }
	if got, want := paste("e", "t", html(htmlMark+`<script>x</script><i onclick="q()">w</i><a href="javascript:1">z</a>`)),
		`e|text/plain,text/html|t|<script>x</script><i onclick="q()">w</i><a href="javascript:1">z</a>|`+"\n"+`insertFromPaste null <script>x</script><i onclick="q()">w</i><a href="javascript:1">z</a>`; got != want {
		t.Errorf("html: %s", got)
	}
	if got := eval(t, z, `e.innerHTML`); got != `X<i>w</i><a>z</a>Z` {
		t.Errorf("pasted: %s", got)
	}
	if got := eval(t, z, `kept.types.length + kept.getData("text/plain")`); got != "0" {
		t.Errorf("kept: %s", got)
	}
	paste("p", "plain", html("<b>plain</b>"))
	if got := eval(t, z, `p.innerHTML`); got != `plain` {
		t.Errorf("plaintext-only: %s", got)
	}
	if got := paste("e", "", zp.ClipData{MIME: "image/png", Data: testPNG(t)}); !strings.HasPrefix(got, "e|Files|||image.png image/png ") {
		t.Errorf("picture: %s", got)
	}
	if got := paste("e", "x", zp.ClipData{MIME: "text/uri-list", Data: []byte("file://" + strings.ReplaceAll(f, " ", "%20") + "\r\n")}); got != "e|text/plain,Files|x||a b.txt text/plain 5\ninsertFromPaste null " {
		t.Errorf("files: %s", got)
	}
	if got := clipHTML([]byte("\xff\xfe<\x00b\x00>\x00\xe9\x00")); got != "<b>é" {
		t.Errorf("utf-16: %q", got)
	}
	if got := clipHTML([]byte("<html><body><!--StartFragment--><b>a</b><!--EndFragment--></body></html>")); got != "<b>a</b>" {
		t.Errorf("fragment: %q", got)
	}
}

// navigator.clipboard.write writes HTML, pictures and web custom formats.
func TestClipboardWriteTypes(t *testing.T) {
	z := scripted(t, onePage(`<canvas id=c width=2 height=2></canvas><script>var log = [];
function write(m) { return navigator.clipboard.write([new ClipboardItem(m)]).then(() => log.push("ok"), e => log.push(e.name + ": " + e.message)) }</script>`), "https://e.com/")
	z.userActivated()
	eval(t, z, `write({"text/plain": "t", "text/html": new Blob(["<b onclick=x()>h</b><script>1</scr" + "ipt>"], {type: "text/html"}),
	"image/png": new Promise(k => c.toBlob(k)), "web text/foo": "F"})`)
	waitFor(t, z, "log.length >= 1")
	c := copied(z)
	if got := eval(t, z, "log.join()"); got != "ok" || c["text/plain"] != "t" || c["text/html"] != htmlMark+"<b>h</b>" || !strings.HasPrefix(c["image/png"], "\x89PNG") {
		t.Errorf("%s: %q", got, c)
	}
	eval(t, z, `log = []; write({"image/png": new Blob(["no"], {type: "image/png"})}).then(() => write({"text/foo": "x"}))`)
	waitFor(t, z, "log.length >= 2")
	if got, want := eval(t, z, `log.join("|")`), "DataError: Failed to execute 'write' on 'Clipboard': Failed to decode Blob for clipboard item type image/png.|NotAllowedError: Failed to execute 'write' on 'Clipboard': Type text/foo not supported on write."; got != want {
		t.Errorf("refused: %s", got)
	}
}

// clipFake is a clipboard, and a user who's asked whether pages may read it.
type clipFake struct {
	state string
	asked int
}

func (c *clipFake) Clipboard() (string, bool) { return "words", true }
func (c *clipFake) ClipboardTypes() []string  { return []string{"text/plain", "text/html", "image/png"} }
func (c *clipFake) ClipboardData(mime string) ([]byte, bool) {
	if mime == "text/html" {
		return []byte(htmlMark + `<b onclick="x()">words</b><script>1</script>`), true
	}
	return []byte("PNG"), mime == "image/png"
}
func (c *clipFake) State(origin, name string) string {
	if origin != "https://e.com" || name != "clipboard-read" {
		return "denied"
	}
	return c.state
}
func (c *clipFake) Request(origin string, names []string, answer func(bool)) {
	c.asked++
	c.state = "granted"
	answer(true)
}

// Pages read the clipboard when the user, asked as they press something,
// lets them.
func TestClipboardRead(t *testing.T) {
	c := &clipFake{state: "prompt"}
	z := scripted(t, onePage(`<script>var log = [], C = navigator.clipboard;
function note(p) { return p.then(v => log.push(v), e => log.push(e.name)) }
function state() { return navigator.permissions.query({name: "clipboard-read"}).then(s => s.state) }</script>`), "https://e.com/",
		func(o *ZeroOptions) { o.Clipboard, o.Permissions = c, c })
	eval(t, z, `note(state()).then(() => note(C.readText()))`)
	waitFor(t, z, "log.length >= 2")
	if got := eval(t, z, "log.join()"); got != "prompt,NotAllowedError" || c.asked != 0 {
		t.Errorf("unbidden: %s, asked %d times", got, c.asked)
	}
	z.userActivated()
	eval(t, z, `log = []; note(C.readText()).then(() => note(C.read().then(async l => { var i = l[0], out = [i.types];
	for (var t of i.types) out.push(await (await i.getType(t)).text()); return out.join("|") }))).then(() => note(state()))`)
	waitFor(t, z, "log.length >= 3")
	if got, want := eval(t, z, `log.join("\n")`), "words\ntext/plain,text/html,image/png|words|<b>words</b>|PNG\ngranted"; got != want || c.asked != 1 {
		t.Errorf("read: %s, asked %d times", got, c.asked)
	}
}

// Pasted paragraphs join those they're put in as Chrome's do (each of these
// recorded there; | is the caret).
func TestPasteJoins(t *testing.T) {
	z := scripted(t, onePage(`<div id=e contenteditable></div><script>
function at(h) { e.innerHTML = h; e.focus(); var w = document.createTreeWalker(e, 4), t; while (t = w.nextNode()) { var i = t.data.indexOf("|"); if (i >= 0) { t.data = t.data.replace("|", ""); getSelection().collapse(t, i); if (!t.data) { var p = t.parentNode; t.remove(); getSelection().collapse(p, 0) } } } }
function rd() { var r = getSelection().getRangeAt(0).cloneRange(); r.insertNode(document.createTextNode("|")); return e.innerHTML }</script>`), "https://e.com/")
	for _, c := range [][4]string{
		{"X|<b>Y</b>Z", "<p>a</p><p>b</p>", "", "Xa<br>b|<b>Y</b>Z"},
		{"X|<b>Y</b>Z", "<p>a</p><p>b</p><p>c</p>", "", "Xa<p>b</p>c|<b>Y</b>Z"},
		{"<div>X|Z</div>", "<p>a</p><p>b</p>", "", "<div>Xa</div><div>b|Z</div>"},
		{"<p>X|Z</p>", "<p>a</p><ul><li>i</ul>", "", "<p>Xa</p><ul><li>i|</li></ul><p>Z</p>"},
		{"<p>X|Z</p>", "<p style='color:red'>a</p>", "", `<p>X<span style="color: red;">a|</span>Z</p>`},
		{"<div>|XZ</div>", "<p>a</p><p>b</p>", "", "<p>a</p><div>b|XZ</div>"},
		{"<p>|<br></p>", "<h2>H</h2>", "", "<h2>H|</h2>"},
		{"<div>a</div><div>|<br></div><div>z</div>", "", "l1\nl2", "<div>a</div><div><div>l1</div><div>l2|</div></div><div>z</div>"},
		{"<ul><li>X|Z</li></ul>", "<ul><li>i</li><li>j</li></ul>", "", "<ul><li>X</li><li>i</li><li>j|</li><li>Z</li></ul>"},
		{"<ul><li>X|</li></ul>", "", "l1\nl2", "<ul><li>X</li><li>l1</li><li>l2|</li></ul>"},
		{"<b>X|Z</b>", "<i>q</i>", "", "<b>X</b><i>q|</i><b>Z</b>"},
		{"<b>X|Z</b>", "", "l1\nl2", "<b>Xl1<br>l2|Z</b>"},
		{"X|", "", "a  b", "Xa&nbsp; b|"},
		{"<p>X|Z</p>", "<b style='font-weight:normal'><p>a</p><p>b</p></b>", "", "<p>Xa</p><p>b|Z</p>"},
		{"<div>X|</div>", `<span style="color: rgb(0, 0, 0); font-size: 16px; font-weight: 400; display: inline !important; float: none;">One </span><b style="color: rgb(9, 0, 0); font-size: 16px;">two</b>`, "", `<div>XOne <b style="color: rgb(9, 0, 0);">two|</b></div>`},
	} {
		eval(t, z, "at(`"+c[0]+"`)")
		k := zp.WebKey{Key: 'v', Mods: zp.ModCtrl, Pressed: true, Pasting: true, Paste: c[2]}
		if c[1] != "" {
			k.PasteItems = []zp.ClipData{{MIME: "text/html", Data: []byte(c[1])}}
		}
		z.Key(k)
		if got := eval(t, z, "rd()"); got != c[3] {
			t.Errorf("%s + %s%q: %s, want %s", c[0], c[1], c[2], got, c[3])
		}
		z.Key(zp.WebKey{Key: 'z', Mods: zp.ModCtrl, Pressed: true})
	}
	for _, c := range [][2]string{{"<div>abc</div>", "<div>a<hr>c</div>"}, {"<p>abc</p>", "<p>a</p><hr><p>c</p>"}} {
		if got := eval(t, z, "e.innerHTML = `"+c[0]+"`; var n = e.firstChild.firstChild; getSelection().setBaseAndExtent(n, 1, n, 2); document.execCommand('insertHTML', false, '<hr>'); e.innerHTML"); got != c[1] {
			t.Errorf("over what's selected in %s: %s", c[0], got)
		}
	}
}
