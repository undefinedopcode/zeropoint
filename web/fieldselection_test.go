package web

import (
	"testing"
	"time"
)

// The page's selection goes to a text field with the focus: before it in
// the document, with what's selected in it for its text, as Chrome has it.
func TestFieldSelection(t *testing.T) {
	const page = `<!doctype html><body><p id=p>some words here</p><div id=d><i>x</i><input id=q value="hello there"><button id=b>b</button><textarea id=t>area text</textarea><input id=c type=checkbox><span id=e contenteditable>edit</span></div><div id=h></div><script>
h.attachShadow({mode:'open'}).innerHTML='<input id=si value=shady>';var si=h.shadowRoot.querySelector('input');
function n(x){return x?(x.id||x.nodeName):x}
function s(){var g=getSelection();return g.type+' '+n(g.anchorNode)+','+g.anchorOffset+'-'+n(g.focusNode)+','+g.focusOffset+' '+g.rangeCount+' "'+g+'" '+g.isCollapsed}
function sel(){getSelection().setBaseAndExtent(p.firstChild,2,p.firstChild,7)}</script>`
	const words = `Range #text,2-#text,7 1 "me wo" false`
	for _, c := range []struct{ js, want string }{
		{"q.focus()", `Caret d,1-d,1 1 "" true`},
		{"sel(); q.focus()", `Caret d,1-d,1 1 "" true`},
		{"sel(); q.focus(); q.setSelectionRange(1,3)", `Range d,1-d,1 1 "el" true`},
		{"sel(); q.focus(); q.setSelectionRange(1,3); q.blur()", `Range d,1-d,1 1 "el" true`},
		{"sel(); b.focus(); c.focus()", words},
		{"sel(); t.focus(); b.focus()", `Caret d,3-d,3 1 "" true`},
		{"sel(); q.setSelectionRange(1,3)", words},
		{"sel(); q.setSelectionRange(1,3); q.focus()", `Range d,1-d,1 1 "el" true`},
		{"sel(); q.select()", `Range d,1-d,1 1 "hello there" true`},
		{"sel(); si.focus()", `Caret BODY,2-BODY,2 1 "" true`},
		{"q.focus(); sel()", words},
		{"q.focus(); getSelection().removeAllRanges()", `None null,0-null,0 0 "" true`},
		{"sel(); e.focus()", `Caret #text,0-#text,0 1 "" true`},
	} {
		z := scripted(t, onePage(page), "https://e.com/")
		z.Settle(testText, 800, 600, 20*time.Millisecond)
		if got := eval(t, z, c.js+"; s()"); got != c.want {
			t.Errorf("%s: %s, want %s", c.js, got, c.want)
		}
		z.Settle(testText, 800, 600, 30*time.Millisecond)
		if got := eval(t, z, "s()"); got != c.want {
			t.Errorf("%s, later: %s, want %s", c.js, got, c.want)
		}
	}
}

// Fields in shadow trees have the document told of their selections.
func TestShadowFieldSelectionChange(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><body><input id=q value=light><div id=h></div><script>var L=[];h.attachShadow({mode:'open'}).innerHTML='<input value=shady>';var si=h.shadowRoot.firstChild;
for(const [w,x] of [['q',q],['si',si],['doc',document]])x.addEventListener('selectionchange',e=>L.push(w+' '+(e.target===x)+e.bubbles))</script>`), "https://e.com/")
	for _, c := range [][2]string{
		{"si.setSelectionRange(1,2)", "doc truefalse"},
		{"si.focus(); si.setSelectionRange(1,3)", "doc truefalse"},
		{"q.focus(); q.select()", "q truetrue,doc falsetrue"},
	} {
		eval(t, z, c[0])
		z.Settle(testText, 800, 600, 50*time.Millisecond)
		if got := eval(t, z, "L.splice(0).join()"); got != c[1] {
			t.Errorf("%s: %s, want %s", c[0], got, c[1])
		}
	}
}
