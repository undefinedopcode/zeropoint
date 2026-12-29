package web

import (
	"strings"
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

// Input methods write in a page's own editors, told of as Chrome's does.
func TestComposing(t *testing.T) {
	z := scripted(t, onePage(`<body><div id=o contenteditable>ab cd</div><div id=c tabindex=0>q</div><div id=p contenteditable>zz</div><script>
var L=[], ec=new EditContext({text:"ab cd",selectionStart:2,selectionEnd:2}); c.editContext=ec;
for (const t of ["beforeinput","input","compositionstart","compositionupdate","compositionend","blur"]) document.addEventListener(t,e=>L.push(t+(e.data===undefined?"":" "+e.data)+(e.inputType?" "+e.inputType+" "+e.isComposing+" "+e.cancelable+" "+e.getTargetRanges().map(r=>r.startOffset+","+r.endOffset):"")+" "+o.innerHTML),true);
for (const t of ["textupdate","textformatupdate","characterboundsupdate","compositionstart","compositionend"]) ec.addEventListener(t,e=>L.push(t.replace("composition","ec")+" "+[e.data,e.text,e.updateRangeStart,e.updateRangeEnd,e.selectionStart,e.rangeStart,e.rangeEnd,e.getTextFormats&&e.getTextFormats().length].join()+" "+ec.text+":"+ec.selectionStart));
function log(){var s=L.join("|");L=[];return s}
</script>`), "https://e.com/")
	step := func(what string, c zp.WebComposition, want ...string) {
		t.Helper()
		z.Compose(c)
		if got := eval(t, z, "log()"); got != strings.Join(want, "|") {
			t.Errorf("%s:\n got %s\nwant %s", what, strings.ReplaceAll(got, "|", "\n     "), strings.Join(want, "\n     "))
		}
	}
	pre := func(s string, at int) zp.WebComposition { return zp.WebComposition{Preedit: s, Cursor: at} }
	eval(t, z, `o.focus();getSelection().collapse(o.firstChild,2);log()`)
	step("start", pre("に", 3), "compositionstart  ab cd", "compositionupdate に ab cd", "beforeinput に insertCompositionText true false 2,2 ab cd", "input に insertCompositionText true false  abに cd")
	if in := z.textInput(); !in.On || in.Text != "ab cd" || in.Cursor != 2 {
		t.Errorf("told the input method %+v", in)
	}
	step("more", pre("にほ", 3), "compositionupdate にほ abに cd", "beforeinput にほ insertCompositionText true false 2,3 abに cd", "input にほ insertCompositionText true false  abにほ cd")
	if got := eval(t, z, `getSelection().anchorOffset`); got != "3" {
		t.Errorf("caret at %s", got)
	}
	step("commit", zp.WebComposition{Commit: "日本", Cursor: -1}, "compositionupdate 日本 abにほ cd", "beforeinput 日本 insertCompositionText true false 2,4 abにほ cd", "input 日本 insertCompositionText true false  ab日本 cd", "compositionend 日本 ab日本 cd")
	step("typed", zp.WebComposition{Commit: "é", Cursor: -1}, "beforeinput é insertText false true 4,4 ab日本 cd", "input é insertText false false  ab日本é cd")
	step("corrected", zp.WebComposition{DeleteBefore: len("本é"), Commit: "x", Cursor: -1},
		"beforeinput null deleteContentBackward false true 3,5 ab日本é cd", "input null deleteContentBackward false false  ab日 cd",
		"beforeinput x insertText false true 3,3 ab日 cd", "input x insertText false false  ab日x cd")
	if got := eval(t, z, `document.execCommand("undo");document.execCommand("undo");document.execCommand("undo");document.execCommand("undo");L=[];o.innerHTML`); got != "ab cd" {
		t.Errorf("undone: %q", got)
	}
	// Taken away: it begins again. Losing the focus ends it first.
	z.Compose(pre("ni", 2))
	eval(t, z, `o.textContent="new";log()`)
	step("text replaced", pre("nih", 3), "compositionstart  new", "compositionupdate nih new", "beforeinput nih insertCompositionText true false 0,0 new", "input nih insertCompositionText true false  nihnew")
	if got := eval(t, z, `p.focus();log()`); got != "compositionend nih nihnew|blur nihnew" {
		t.Errorf("blurred: %s", got)
	}
	if in := z.textInput(); in.Ended != 1 {
		t.Errorf("ended %d", in.Ended)
	}
	eval(t, z, `c.focus();log()`)
	step("context", pre("に", 0), "ecstart に,,,,,,, ab cd:2", "textupdate ,に,2,2,2,,, abに cd:2", "textformatupdate ,,,,,,,1 abに cd:2", "characterboundsupdate ,,,,,2,3, abに cd:2")
	if in := z.textInput(); in.Text != "ab cd" || in.Cursor != 2 {
		t.Errorf("told the input method %+v", in)
	}
	step("context, more", pre("にほ", 6), "textupdate ,にほ,2,3,4,,, abにほ cd:4", "textformatupdate ,,,,,,,1 abにほ cd:4", "characterboundsupdate ,,,,,2,4, abにほ cd:4")
	if got := eval(t, z, `o.focus();log()`); got != "blur nihnew|textformatupdate ,,,,,,,0 abにほ cd:4|ecend にほ,,,,,,, abにほ cd:4" {
		t.Errorf("context blurred: %s", got)
	}
}
