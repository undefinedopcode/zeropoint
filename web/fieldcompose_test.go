package web

import (
	"testing"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
)

// What an input method composes in a form's field, told of as Chrome does.
func TestFieldComposing(t *testing.T) {
	for _, c := range []struct {
		name, js string
		steps    []any // zp.WebComposition, or a script
		want     string
		text     string // what the control's given
	}{
		{"in place of what's selected", "q.setSelectionRange(1, 3)", []any{zp.WebComposition{Preedit: "k", Cursor: 1}, zp.WebComposition{Preedit: "ka", Cursor: 1}, zp.WebComposition{Commit: "か"}},
			`compositionstart "bc" abcd:1,3~compositionupdate "k" abcd:1,3~beforeinput "k" C abcd:1,3~input "k" C akd:2,2~` +
				`compositionupdate "ka" akd:1,2~beforeinput "ka" C akd:1,2~input "ka" C akad:2,2~` +
				`compositionupdate "か" akad:1,3~beforeinput "か" C akad:1,3~textInput "か" akad:1,3~input "か" C aかd:2,2~compositionend "か" aかd:2,2`, "aかd"},
		{"given up", "q.setSelectionRange(1, 1)", []any{zp.WebComposition{Preedit: "k", Cursor: 1}, "L = []", zp.WebComposition{Cursor: -1}, "L.splice(2, 1)"},
			`compositionupdate "" akbcd:1,2~beforeinput "" C akbcd:1,2~input null C abcd:1,1~compositionend "" abcd:1,1`, "abcd"},
		{"put out by the page", "q.setSelectionRange(1, 1)", []any{zp.WebComposition{Preedit: "k", Cursor: 1}, "L = []; q.value = 'zz'", zp.WebComposition{Preedit: "ka", Cursor: 2}, zp.WebComposition{Commit: "か"}},
			`compositionstart "" zz:2,2~compositionupdate "ka" zz:2,2~beforeinput "ka" C zz:2,2~input "ka" C zzka:4,4~` +
				`compositionupdate "か" zzka:2,4~beforeinput "か" C zzka:2,4~textInput "か" zzka:2,4~input "か" C zzか:3,3~compositionend "か" zzか:3,3`, "zzか"},
		{"left", "q.setSelectionRange(1, 1)", []any{zp.WebComposition{Preedit: "k", Cursor: 1}, "L = []; t.focus()"},
			`compositionend "k" akbcd:2,2~change akbcd:2,2~blur akbcd:2,2`, "akbcd"},
		{"no more than maxlength", "q.value = 'a'; q.maxLength = 2; q.setSelectionRange(1, 1)", []any{zp.WebComposition{Preedit: "kyo", Cursor: 3}, "L = []", zp.WebComposition{Commit: "kyo"}},
			`compositionupdate "kyo" akyo:1,4~beforeinput "kyo" C akyo:1,4~textInput "k" akyo:1,4~input "k" C ak:2,2~compositionend "kyo" ak:2,2`, "ak"},
		{"refused", "q.setSelectionRange(0, 0); q.addEventListener('textInput', e => e.preventDefault())", []any{zp.WebComposition{Preedit: "k", Cursor: 1}, "L = []", zp.WebComposition{Commit: "ka"}},
			`compositionupdate "ka" kabcd:0,1~beforeinput "ka" C kabcd:0,1~textInput "ka" kabcd:0,1~compositionend "ka" kabcd:1,1`, "kabcd"},
	} {
		z := scripted(t, onePage(`<!doctype html><body><input id=q value=abcd><textarea id=t></textarea><script>var L = [];
for (const t of ["beforeinput", "textInput", "input", "blur", "change", "compositionstart", "compositionupdate", "compositionend"]) q.addEventListener(t, e =>
  L.push(t + (e.data === undefined ? "" : " " + JSON.stringify(e.data)) + (e.isComposing ? " C" : "") + " " + q.value + ":" + q.selectionStart + "," + q.selectionEnd), true);</script>`), "https://e.com/")
		z.Settle(testText, 800, 600, 50*time.Millisecond)
		eval(t, z, "q.focus();"+c.js)
		f := z.fieldAt(z.focusEl)
		v := z.form.value(f)
		for _, s := range c.steps {
			if js, ok := s.(string); ok {
				eval(t, z, js)
				continue
			}
			// What the control does.
			by := s.(zp.WebComposition)
			was := []rune(v.typed())
			_, x, y := z.scriptsOn().fieldState(f.n)
			if cp := v.comp; v.composing() {
				x, y = cp.at, cp.at
			}
			in := by.Commit
			if limit := f.limit(); limit != nil {
				in = limit(string(was[:x]), in, string(was[y:]))
			}
			now := string(was[:x]) + in + string(was[y:])
			at := x + len([]rune(in))
			z.ControlEvent(zp.SelectionChanged{ID: f.id, Anchor: at, Caret: at, Edition: v.sels})
			z.ControlEvent(zp.TextChanged{ID: f.id, Text: now, Edit: &zp.TextEdit{Was: string(was), Anchor: x, Caret: y, Compose: &by}})
		}
		if got := eval(t, z, `L.join("~")`); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
		if got := v.typed(); got != c.text {
			t.Errorf("%s: the control has %q, not %q", c.name, got, c.text)
		}
	}
}
