package web

import (
	"strings"
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

// execCommand edits the focused text field, as Chrome does (recorded):
// an input event but no beforeinput, its own undo, and what's typed one
// after the other undone together.
func TestFieldCommands(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://x.test/": `<input id=i value=abcd><textarea id=a>abcd</textarea><input id=p type=password value=abcd>
<input id=r readonly value=abcd><script>
var log = [], doc = document;
for (const e of ["beforeinput", "input"]) addEventListener(e, x => log.push(x.type[0] + ":" + x.inputType + ":" + x.data));
function on(f, a, b) { f.focus(); f.setSelectionRange(a, b); }
function run(f, c, v) { log = []; var r = doc.queryCommandEnabled(c) + "," + doc.execCommand(c, false, v); return r + " " + f.value + " " + f.selectionStart + "-" + f.selectionEnd + " " + log.join("|"); }
</script>`}}, "https://x.test/", func(*ZeroOptions) {})
	for _, c := range [][2]string{
		{`on(i, 1, 3); run(i, "inserttext", "1")`, `true,true a1d 2-2 i:insertText:1`},
		{`run(i, "inserttext", "2")`, `true,true a12d 3-3 i:insertText:2`},
		{`run(i, "delete")`, `true,true a1d 2-2 i:deleteContentBackward:null`},
		{`run(i, "undo")`, `true,true a12d 3-3 i:historyUndo:null`},
		{`run(i, "undo")`, `true,true abcd 1-3 i:historyUndo:null`},
		{`run(i, "redo")`, `true,true a12d 3-3 i:historyRedo:null`},
		{`i.value = "new"; run(i, "undo")`, `false,false new 3-3 `},
		{`run(i, "delete"); var v = i.value; i.value = ""; i.value = v; run(i, "undo")`, `false,false ne 2-2 `},
		{`i.value = "new"; i.maxLength = 5; run(i, "inserttext", "abcdef")`, `true,true newab 5-5 i:insertText:ab`},
		{`run(i, "bold")`, `false,false newab 5-5 `},
		{`run(i, "insertparagraph")`, `true,true newab 5-5 `},
		{`i.maxLength = 50; i.value = "x😀"; run(i, "delete")`, `true,true x 1-1 i:deleteContentBackward:null`},
		{`on(a, 1, 3); run(a, "inserthtml", "<b>in</b>")`, `true,true aind 3-3 i::null`},
		{`run(a, "insertparagraph").replace("\n", "/")`, `true,true ain/d 4-4 i:insertParagraph:null`},
		{`run(a, "selectall").replace("\n", "/")`, `true,true ain/d 0-5 `},
		{`on(r, 1, 3); run(r, "delete")`, `false,false abcd 1-3 `},
		{`Object.defineProperty(i, "value", {get() { return "page's" }, set() { log.push("page's setter") }}); i.focus(); i.select(); run(i, "delete")`,
			`true,true page's 0-0 i:deleteContentBackward:null`},
		// (nothing pressed: no copying)
		{`on(a, 0, 2); run(a, "copy").replace("\n", "/")`, `false,false ain/d 0-2 `},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s\n got %q\nwant %q", c[0], got, c[1])
		}
	}
}

// execCommand("copy") and cut work once the user has pressed something:
// the page's event first, then the clipboard.
func TestCopyCommand(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://x.test/": `<body style="margin:0"><div id=b style="height:100px">press</div><p id=p>some <b>text</b></p>
<input id=i value=abcdef><input id=w type=password value=secret><div id=h contenteditable>edit me</div><script>
var log = [], put = "", sel = getSelection();
for (const e of ["copy", "cut", "beforeinput", "input"]) addEventListener(e, x => { log.push(x.type + "@" + x.target.id); if (put && x.clipboardData) { x.clipboardData.setData("text/plain", put); x.preventDefault(); } });
function run(c) { log = []; return document.queryCommandEnabled(c) + "," + document.execCommand(c) + " " + log.join("|"); }
</script>`}}, "https://x.test/", func(*ZeroOptions) {})
	copied := func() string {
		var out []string
		for _, e := range zupdate(z).Effects {
			if c, ok := e.(zp.WebCopied); ok {
				out = append(out, c.Text)
			}
		}
		return strings.Join(out, "|")
	}
	if got := eval(t, z, `sel.selectAllChildren(p); run("copy")`) + copied(); got != "false,false " {
		t.Errorf("unpressed: %q", got)
	}
	z.Pointer(zp.WebPointer{Action: zp.WebPress, X: 5, Y: 5, Button: zp.ButtonLeft})
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, X: 5, Y: 5, Button: zp.ButtonLeft})
	copied()
	for _, c := range [][3]string{
		{`sel.selectAllChildren(p); run("copy")`, "true,true copy@p", "some text"},
		{`run("cut") + p.textContent`, "false,true cut@psome text", "some text"},
		{`i.focus(); i.setSelectionRange(1, 3); run("copy") + i.value`, "true,true copy@iabcdef", "bc"},
		{`run("cut") + i.value`, "true,true cut@i|input@iadef", "bc"},
		{`w.focus(); w.select(); run("copy")`, "false,true ", ""},
		{`h.focus(); sel.selectAllChildren(h); run("cut") + h.textContent`, "true,true cut@h|input@h", "edit me"},
		{`h.blur(); sel.removeAllRanges(); put = "mine"; run("copy").split("@")[0]`, "false,true copy", "mine"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s\n got %q\nwant %q", c[0], got, c[1])
		}
		if got := copied(); got != c[2] {
			t.Errorf("%s copied %q, not %q", c[0], got, c[2])
		}
	}
}

// Deleting joins lines and writes spaces as Chrome does (recorded).
func TestDeleteJoins(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://x.test/": `<div id=h contenteditable></div><script>
function run(c, html) {
  h.innerHTML = html.replace("[", "<!--a-->").replace("]", "<!--b-->"); h.focus();
  var w = document.createTreeWalker(h, 128), a = w.nextNode(), b = w.nextNode(), r = document.createRange();
  var at = n => { var p = n.previousSibling, x = n.nextSibling, q = n.parentNode; n.remove();
    if (p && p.nodeType == 3) { var l = p.length; if (x && x.nodeType == 3) { p.data += x.data; x.remove(); } return [p, l]; }
    if (x && x.nodeType == 3) return [x, 0];
    return [q, x ? [].indexOf.call(q.childNodes, x) : q.childNodes.length]; };
  if (a.nextSibling === b) { b.remove(); b = null; }
  var e = b ? at(b) : at(a), s = b ? at(a) : e;
  getSelection().setBaseAndExtent(s[0], s[1], e[0], e[1]);
  document.execCommand(c);
  return h.innerHTML.replace(/&nbsp;/g, "~").replace(/\n/g, "/");
}
</script>`}}, "https://x.test/", func(*ZeroOptions) {})
	for _, c := range [][3]string{
		{"delete", "<p>foo</p><p>[]bar</p>", "<p>foobar</p>"},
		{"delete", "<p>foo</p><p>[]bar<br>baz</p>", "<p>foobar</p><p>baz</p>"},
		{"delete", "<ul><li>a</li><li>[]b</li></ul>", "<ul><li>ab</li></ul>"},
		{"delete", "<p>a </p><p>[]b</p>", "<p>ab</p>"},
		{"delete", "a&nbsp;[]&nbsp;&nbsp;&nbsp;b", "a~ ~b"},
		{"delete", "a b[] c", "a~ c"},
		{"delete", "a&nbsp;&nbsp;[]b", "a b"},
		{"forwarddelete", "a[]&nbsp;&nbsp;&nbsp;", "a~~"},
		{"insertlinebreak", `<p style="white-space:pre">abc[]</p>`, `<p style="white-space:pre">abc//</p>`},
		{"insertlinebreak", `<p style="white-space:pre-wrap"><b>a[]</b>bc</p>`, `<p style="white-space:pre-wrap"><b>a/</b>bc</p>`},
		{"insertlinebreak", `<pre>abc[]</pre>`, `<pre>abc<br><br></pre>`},
	} {
		if got := eval(t, z, `(()=>{try{return run("`+c[0]+"\", `"+c[1]+"`)}catch(e){return e.name+e.message+e.stack}})()"); got != c[2] {
			t.Errorf("%s %s\n got %s\nwant %s", c[0], c[1], got, c[2])
		}
	}
	// Ctrl+Backspace takes a word, over the edges of what's in the line.
	eval(t, z, `h.innerHTML = "abc <span>def</span> ghi"; getSelection().collapse(h.firstElementChild.firstChild, 3)`)
	zupdate(z)
	z.Key(zp.WebKey{Key: zp.KeyBackspace, Mods: zp.ModCtrl, Pressed: true})
	if got := eval(t, z, `h.textContent.replace(/\xa0/g, " ")`); got != "abc  ghi" {
		t.Errorf("Ctrl+Backspace left %q", got)
	}
	eval(t, z, `document.execCommand("undo"); 0`)
	if got := eval(t, z, `h.innerHTML + getSelection().isCollapsed`); got != "abc <span>def</span> ghitrue" {
		t.Errorf("undone: %q", got)
	}
}
