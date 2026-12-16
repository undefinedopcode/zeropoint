package web

import (
	"strings"
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// Typing into contenteditable: a click puts the caret, keys type,
// delete and break lines, beforeinput may stop them, input tells of
// them, and undo takes them back.
func TestEditingTyping(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body style="margin:0; font: 20px monospace">
<div id=e contenteditable style="width: 400px">hello</div>
<script>
var log = [];
var e = document.getElementById("e");
e.addEventListener("beforeinput", function (ev) { log.push("b:" + ev.inputType + ":" + ev.data); if (ev.data === "!") ev.preventDefault(); });
e.addEventListener("input", function (ev) { log.push("i:" + ev.inputType + ":" + ev.isTrusted); });
document.addEventListener("selectionchange", function () { log.push("sc"); });
</script>`), "https://e.com/")
	if got := eval(t, z, `e.isContentEditable + " " + document.body.isContentEditable + " " + document.designMode`); got != "true false off" {
		t.Fatalf("editability: %s", got)
	}
	// a click after "hel" (12px a character)
	x, y := float32(3*12+2), float32(10)
	z.Pointer(zp.WebPointer{Action: zp.WebMove, X: x, Y: y})
	z.Pointer(zp.WebPointer{Action: zp.WebPress, Button: zp.ButtonLeft, X: x, Y: y})
	z.Pointer(zp.WebPointer{Action: zp.WebRelease, Button: zp.ButtonLeft, X: x, Y: y})
	if got := eval(t, z, `var s = getSelection(); s.type + " " + s.anchorNode.data + " " + s.anchorOffset + " " + (document.activeElement === e)`); got != "Caret hello 3 true" {
		t.Fatalf("after the click: %s", got)
	}
	for _, r := range "XY!" {
		z.Key(zp.WebKey{Key: zp.Key(r), Text: string(r), Pressed: true})
	}
	z.Key(zp.WebKey{Key: zp.KeyBackspace, Pressed: true})
	if got := eval(t, z, `e.innerHTML`); got != "helXlo" {
		t.Fatalf("after typing: %s", got)
	}
	z.Key(zp.WebKey{Key: zp.KeyEnd, Pressed: true})
	z.Key(zp.WebKey{Key: zp.Key('Z'), Text: "Z", Pressed: true})
	z.Key(zp.WebKey{Key: zp.KeyEnter, Pressed: true})
	z.Key(zp.WebKey{Key: zp.Key('w'), Text: "w", Pressed: true})
	// (the editing standard's insertParagraph: the line before the break
	// a paragraph too)
	if got := eval(t, z, `e.innerHTML`); got != "<div>helXloZ</div><div>w</div>" {
		t.Fatalf("after Enter: %s", got)
	}
	z.Key(zp.WebKey{Key: zp.Key('z'), Mods: zp.ModCtrl, Pressed: true})
	z.Key(zp.WebKey{Key: zp.Key('z'), Mods: zp.ModCtrl, Pressed: true})
	if got := eval(t, z, `e.innerHTML`); got != "helXloZ" {
		t.Fatalf("after undoing twice: %s", got)
	}
	got := eval(t, z, `log.filter(function (x) { return x !== "sc"; }).join(",")`)
	want := "b:insertText:X,i:insertText:true,b:insertText:Y,i:insertText:true,b:insertText:!,b:deleteContentBackward:null,i:deleteContentBackward:true"
	if !strings.HasPrefix(got, want) {
		t.Errorf("events:\n%s\nwant a start of\n%s", got, want)
	}
	z.Settle(testText, 800, 600, time.Second) // (selectionchange is a task's)
	if !strings.Contains(eval(t, z, `log.join()`), "sc") {
		t.Error("no selectionchange")
	}
}

// execCommand and the queryCommand methods work on the selection in an
// editing host; designMode makes the document one.
func TestExecCommand(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><p id=p contenteditable>one two</p><p id=q>plain</p>`), "https://e.com/")
	got := eval(t, z, `var p = document.getElementById("p");
var r = document.createRange(); r.setStart(p.firstChild, 4); r.setEnd(p.firstChild, 7);
getSelection().removeAllRanges(); getSelection().addRange(r);
var out = [document.queryCommandSupported("bold"), document.queryCommandEnabled("bold"), document.queryCommandState("bold")];
out.push(document.execCommand("bold"), p.innerHTML, document.queryCommandState("bold"));
out.push(document.execCommand("undo"), p.innerHTML);
getSelection().selectAllChildren(document.getElementById("q"));
out.push(document.queryCommandEnabled("bold"), document.execCommand("bold"));
document.designMode = "on";
getSelection().selectAllChildren(document.getElementById("q"));
out.push(document.designMode, document.execCommand("italic"), document.getElementById("q").innerHTML);
out.join(" ")`)
	want := "true true false true one <b>two</b> true true one two false false on true <i>plain</i>"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
