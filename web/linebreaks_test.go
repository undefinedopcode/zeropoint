package web

import (
	"strconv"
	"testing"
)

// Where Chrome breaks text in a box of no width, and what list markers'
// styles come to (recorded).
func TestBreaksAnywhere(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>.x{width:0;font:16px/20px monospace}.a{line-break:anywhere}.b{word-break:break-all}.n{hyphens:none}
li{list-style-position:inside}.o{list-style-position:outside}ol{white-space:normal;text-indent:9px}.none::marker{content:none}.up::marker{text-transform:uppercase}</style>
<ol style="font:16px/20px monospace"><li>x<li class=o>x<li class="o up" style="white-space:pre-wrap">x<li class=none>x</ol><div id=v><style>#v::before{content:var(--v)}</style></div><script>
function at(cls, t) { const d = document.createElement('div'); d.className = 'x ' + cls; d.textContent = t; document.body.append(d);
	const r = new Range, n = d.firstChild; let o = '', y; for (let i = 0; i < t.length; i++) { r.setStart(n, i); r.setEnd(n, i + 1); const T = r.getBoundingClientRect().top; if (i && T != y) o += ' '; y = T; o += t[i]; } return o; }
</script>`), "https://e.com/")
	for _, c := range [][3]string{
		{"a", "a.b,c", "a . b , c"}, {"a", "日。本", "日 。 本"},
		{"b", "a-b", "a - b"}, {"b", "a/b", "a/ b"}, {"b", "$5%", "$5%"}, {"b", `"ab"`, `"a b"`}, {"b", "a_b", "a _ b"},
		{"b", "a…b", "a… b"}, {"b", "it's", "i t's"}, {"b", "1,234.5", "1, 2 3 4. 5"}, {"b", "a\\b", "a \\b"}, {"b", "a—b", "a — b"},
		{"n", "foo\u00adbar", "foo\u00adbar"},
	} {
		if got := eval(t, z, "at("+strconv.Quote(c[0])+","+strconv.Quote(c[1])+")"); got != c[2] {
			t.Errorf("%s %q: %q, want %q", c[0], c[1], got, c[2])
		}
	}
	const markers = `[...document.querySelectorAll('li')].map(l => { const s = getComputedStyle(l, '::marker'); return [s.whiteSpace, s.textIndent, s.textTransform, l.lastChild.nodeType] + '' }).join('; ')`
	if got := eval(t, z, markers); got != "normal,0px,none,3; pre,0px,none,3; pre,0px,uppercase,3; normal,0px,none,3" {
		t.Error(got)
	}
	// A ::before with no text yet gets some with its custom property.
	if got := eval(t, z, `v.offsetHeight + (document.documentElement.style.setProperty('--v', '"x"'), v.offsetHeight > 0 ? ' shown' : ' not')`); got != "0 shown" {
		t.Error(got)
	}
}

// A file input's as tall as its ::file-selector-button (Chrome's sizes).
func TestFileSelectorButton(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>.b::file-selector-button{border:0;padding:8px 16px;margin-right:16px;background:#eef;font:600 14px/16px Arial}
.c::file-selector-button{display:none}.g::file-selector-button{width:200px;height:40px}.a::file-selector-button{background:green}</style>
<input type=file><input type=file class=b><input type=file class=c><input type=file class=g><input type=file class=a>`), "https://e.com/")
	if got := eval(t, z, `[...document.querySelectorAll('input')].map(i => i.offsetHeight) + ''`); got != "21,32,15,40,21" {
		t.Error(got)
	}
	if got := eval(t, z, `const s = getComputedStyle(document.querySelector('.a'), '::file-selector-button'); [s.backgroundColor, s.padding, s.marginRight, s.display] + ''`); got != "rgb(0, 128, 0),1px 6px,4px,inline-block" {
		t.Error(got)
	}
}

// A word broken at a soft hyphen shows one, which counts in the line's
// width; and where a span of break-all may break (Chrome's).
func TestSoftHyphen(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>div{font:20px/20px monospace;width:10ch}b{word-break:break-all;font-weight:400}</style>
<div>Deoxy&shy;ribo&shy;nucleic acid</div><div style="width:9ch">Deoxy&shy;ribo&shy;nucleic</div><div style="hyphenate-character:'=='">Deoxy&shy;ribo&shy;nucleic</div>
<div style="hyphens:none">Deoxy&shy;ribo</div><div><span id=s>Deoxyribo&shy;</span>nucleic</div><div style="width:5ch">aaaaaaaaaa<b>bbbbbbbbb</b>ccc</div>
<div style="width:4em;word-break:keep-all">字字　字字</div><div style="width:min-content;word-break:break-word">abcd</div>`), "https://e.com/")
	const lines = `[...document.querySelectorAll('div')].map(d => { const w = document.createTreeWalker(d, 4), r = new Range; let o = '', y; while (w.nextNode()) { const n = w.currentNode;
	for (let i = 0; i < n.length; i++) { if (n.data[i] <= ' ' || n.data[i] == '\u00ad') continue; r.setStart(n, i); r.setEnd(n, i + 1); const T = r.getBoundingClientRect().top; if (o && T != y) o += '|'; y = T; o += n.data[i] } } return o }).join(' ')`
	want := "Deoxyribo|nucleic|acid Deoxy|ribo|nucleic Deoxy|ribo|nucleic Deoxyribo Deoxyribo|nucleic aaaaaaaaaab|bbbbb|bbb|ccc 字字　|字字 a|b|c|d"
	if got := eval(t, z, lines); got != want {
		t.Errorf("%s\nwant %s", got, want)
	}
	if got := eval(t, z, `Math.round(s.getBoundingClientRect().width / 12)`); got != "10" {
		t.Error("the span with its hyphen is", got, "characters wide")
	}
}
