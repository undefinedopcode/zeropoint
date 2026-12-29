package web

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// Typing in an element with an EditContext goes to its text, not the
// document, with Chrome's events (recorded from Chrome 159).
func TestEditContext(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><div id=d>one <b>two</b></div><canvas id=c></canvas><div id=ce contenteditable>edit</div>
<script>
var log = [];
for (const el of [d, c, ce]) {
	el.editContext = new EditContext({text: "hello world", selectionStart: 5, selectionEnd: 5});
	for (const t of ["beforeinput", "input", "paste", "cut"]) el.addEventListener(t, e => log.push(t + (e.inputType ? ":" + e.inputType + ":" + e.data + ":" + e.getTargetRanges().length : "")));
	el.editContext.ontextupdate = e => log.push([e.text, e.updateRangeStart, e.updateRangeEnd, e.selectionStart, e.selectionEnd].join() + "=" + el.editContext.text);
}
</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, 100*time.Millisecond)
	key := func(k zp.Key, text string, mods zp.Mods) {
		z.Key(zp.WebKey{Key: k, Text: text, Mods: mods, Pressed: true, Pasting: k == 'v', Paste: "put"})
		z.Key(zp.WebKey{Key: k, Mods: mods})
	}
	type press struct {
		k    zp.Key
		text string
		mods zp.Mods
		want string
	}
	for _, c := range []struct {
		id  string
		ps  []press
		end string
	}{
		{"d", []press{
			{'a', "a", 0, "beforeinput:insertText:a:1|a,5,5,6,6=helloa world"},
			{zp.KeyBackspace, "", 0, "beforeinput:deleteContentBackward:null:0|,5,6,5,5=hello world"},
			{zp.KeyBackspace, "", zp.ModCtrl, "beforeinput:deleteWordBackward:null:0|,0,5,0,0= world"},
			{zp.KeyDelete, "", 0, "beforeinput:deleteContentForward:null:0|,0,1,0,0=world"},
			{zp.KeyDelete, "", zp.ModCtrl, "beforeinput:deleteWordForward:null:0|,0,5,0,0="},
			{zp.KeyBackspace, "", 0, "beforeinput:deleteContentBackward:null:0"},
			{zp.KeyEnter, "\r", 0, "beforeinput:insertParagraph:null:1"},
			{'b', "", zp.ModCtrl, "beforeinput:formatBold:null:1"},
			{'z', "", zp.ModCtrl, ""},
			{'x', "", zp.ModCtrl, "cut"},
			{'a', "", zp.ModCtrl, ""},
			{'x', "", zp.ModCtrl, "cut|beforeinput:deleteByCut:null:1"},
			{'v', "", zp.ModCtrl, "paste|beforeinput:insertFromPaste:null:1"},
		}, "one two"},
		{"c", []press{
			{'a', "a", 0, "beforeinput:insertText:a:0|a,5,5,6,6=helloa world"},
			{zp.KeyEnter, "\r", 0, "beforeinput:insertLineBreak:null:0"},
			{'x', "", zp.ModCtrl, ""},
		}, ""},
		{"ce", []press{{'a', "a", 0, "beforeinput:insertText:a:1|a,5,5,6,6=helloa world"}}, "edit"},
	} {
		eval(t, z, c.id+`.focus()`)
		for _, p := range c.ps {
			eval(t, z, `log = []; 0`)
			key(p.k, p.text, p.mods)
			if v := eval(t, z, `log.join("|")`); v != p.want {
				t.Errorf("%s: %v %q: %s, want %s", c.id, p.k, p.text, v, p.want)
			}
		}
		if v := eval(t, z, c.id+`.textContent`); v != c.end {
			t.Errorf("%s: the document changed: %q", c.id, v)
		}
	}
	for _, c := range [][2]string{
		{`[d.isContentEditable, c.tabIndex, ce.isContentEditable, d.matches(":read-write")].join()`, "false,-1,true,false"},
		{`x = new EditContext({text: "abcdef", selectionStart: 2, selectionEnd: 3}); x.updateText(5, 2, "Z"); [x.text, x.selectionStart, x.selectionEnd].join()`, "abZf,2,3"},
		{`x.updateSelection(9, 1); [x.selectionStart, x.selectionEnd].join()`, "4,1"},
		{`x.updateCharacterBounds(3, [new DOMRect(1, 2, -3, 4)]); JSON.stringify(x.characterBounds()[0]) + x.characterBoundsRangeStart`, `{"x":1,"y":2,"width":0,"height":4,"top":2,"right":1,"bottom":6,"left":1}3`},
		{`try { document.createElement("input").editContext = x } catch (e) { e.name }`, "NotSupportedError"},
		{`try { d.editContext = c.editContext } catch (e) { e.name }`, "NotSupportedError"},
		{`try { d.editContext = "s" } catch (e) { String(e) }`, "TypeError: Failed to set the 'editContext' property on 'HTMLElement': Failed to convert value to 'EditContext'."},
		{`d.focus(); d.editContext.updateText(0, 9, "a👍🏽é"); d.editContext.updateSelection(5, 5); 0`, "0"},
	} {
		if v := eval(t, z, c[0]); v != c[1] {
			t.Errorf("%s: %s, want %s", c[0], v, c[1])
		}
	}
	key(zp.KeyBackspace, "", 0)
	if v := eval(t, z, `d.editContext.text + [document.queryCommandEnabled("bold"), document.execCommand("insertText", false, "q"), d.textContent]`); v != "aéfalse,false,one two" {
		t.Errorf("a character deleted, commands: %s", v)
	}
	// (one that's in what's editable too has no commands either)
	if v := eval(t, z, `ce.focus(); [document.execCommand("insertText", false, "q"), document.queryCommandEnabled("undo"), document.queryCommandSupported("bold"), ce.textContent].join()`); v != "false,false,true,edit" {
		t.Errorf("commands: %s", v)
	}
	// without it, the keyboard's the document's again
	eval(t, z, `d.editContext = null; log = []; ce.editContext = null; ce.focus(); 0`)
	key('q', "q", 0)
	if v := eval(t, z, `ce.textContent + log`); v != "qeditbeforeinput:insertText:q:1,input:insertText:q:0" {
		t.Errorf("once it's gone: %s", v)
	}
}

// A beforeinput has what its edit would change, while it's told.
func TestTargetRanges(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><div id=e contenteditable>one two<b>x</b></div>
<script>
var log = [], sels = 0, last;
const at = r => [r.startContainer.data, r.startOffset, r.endContainer.data, r.endOffset].join();
e.onbeforeinput = ev => { last = ev; log.push(ev.inputType + " " + ev.getTargetRanges().map(at)); ev.preventDefault() };
</script>`), "https://e.com/")
	z.Settle(testText, 800, 600, 100*time.Millisecond)
	eval(t, z, `e.focus(); getSelection().collapse(e.firstChild, 7); 0`)
	for _, c := range []struct {
		k    zp.Key
		text string
		mods zp.Mods
		want string
	}{
		{'q', "q", 0, "insertText one two,7,one two,7"},
		{zp.KeyBackspace, "", 0, "deleteContentBackward one two,6,one two,7"},
		{zp.KeyBackspace, "", zp.ModCtrl, "deleteWordBackward one two,4,one two,7"},
	} {
		eval(t, z, `log = []; 0`)
		z.Key(zp.WebKey{Key: c.k, Text: c.text, Mods: c.mods, Pressed: true})
		if v := eval(t, z, `log + "|" + last.getTargetRanges().length + getSelection().anchorOffset + getSelection().isCollapsed`); v != c.want+"|07true" {
			t.Errorf("%s, want %s", v, c.want)
		}
	}
	if v := eval(t, z, `new InputEvent("x", {targetRanges: [new StaticRange({startContainer: e, startOffset: 0, endContainer: e, endOffset: 1})]}).getTargetRanges()[0].endOffset`); v != "1" {
		t.Errorf("a made event's: %s", v)
	}
}
