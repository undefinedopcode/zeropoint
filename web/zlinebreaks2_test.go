package web

import (
	_ "embed"
	"strconv"
	"strings"
	"testing"
)

// Where Chrome breaks lines of no width: a language, a line-break and the
// text, with | for each break.
//
//go:embed testdata/linebreaks.txt
var chromeBreaks string

func TestSoftBreaks(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><body><div id=d style="width:0;font:10px/12px sans-serif"></div><script>
function br(lang, lb, s) { d.lang = lang; d.style.lineBreak = lb; d.textContent = s;
 var t = d.firstChild, g = document.createRange(), out = "", last = null;
 for (var i = 0; i < s.length; i++) { g.setStart(t, i); g.setEnd(t, i + 1); var q = g.getClientRects(), y = q.length ? q[0].top : last;
  if (last !== null && y > last + 3) out += "|"; out += s[i]; last = y; }
 return out; }
</script>`), "https://e.com/")
	for l := range strings.Lines(chromeBreaks) {
		l = strings.TrimSuffix(l, "\n")
		p := strings.SplitN(l, " ", 3)
		if got := eval(t, z, "br("+strconv.Quote(p[0])+","+strconv.Quote(p[1])+","+strconv.Quote(strings.ReplaceAll(p[2], "|", ""))+")"); got != p[2] {
			t.Errorf("%s: %s", l, got)
		}
	}
	// ASCII, by Chrome's own table.
	for _, l := range []string{"version |2.|[8]", "a-|b", "a-|1", "a |-1", "a |-|b", "a |-é", "a?|b", "a?!", "/a/b?|c=d&e", "$1.5", "a!|(b", "x|{y", "50%|(a)", "a\\|[b", "f(x)"} {
		want := l
		if l == "x|{y" {
			want = "x{y"
		}
		if got := eval(t, z, "br('en','auto',"+strconv.Quote(strings.ReplaceAll(l, "|", ""))+")"); got != want {
			t.Errorf("%s: %s", want, got)
		}
	}
}

// Lines break where a box that doesn't wrap closes in one that does, and
// new lines by a zero-width space are nothing.
func TestBreaksBetweenBoxes(t *testing.T) {
	z := scripted(t, onePage(`<!DOCTYPE html><style>.n{font:10px/12px monospace;width:0} .n span{white-space:nowrap}</style><body><script>
function put(h, css) { var d = document.createElement("div"); d.className = "n"; d.style.cssText = css; d.innerHTML = h; document.body.append(d); return d; }
function br(h, css) { var d = put(h, css), w = document.createTreeWalker(d, 4), g = document.createRange(), out = "", last = null, t;
 while (t = w.nextNode()) for (var i = 0; i < t.data.length; i++) { g.setStart(t, i); g.setEnd(t, i + 1); var q = g.getClientRects(), y = q.length ? q[0].top : last;
  if (last !== null && y > last + 3) out += "|"; out += t.data[i]; last = y; }
 d.remove(); return out; }
function txt(h) { var d = put(h, ""); getSelection().selectAllChildren(d); var s = d.innerText + "/" + getSelection() + "/" + d.firstChild.data?.length; d.remove(); return s; }
</script>`), "https://e.com/")
	for _, c := range [][2]string{
		{`br("<span>a-</span><span>b</span>", "")`, "a-|b"},
		{`br("<span>字</span>字", "")`, "字|字"},
		{`br("<span>a b</span><span>c d</span>", "")`, "a bc d"},
		{`br("<span>a b</span><span>c d</span>", "overflow-wrap:anywhere")`, "a b|c d"},
		{`br("<span>a b</span><span>c d</span>", "width:34px;overflow-wrap:anywhere")`, "a b|c d"},
		{`br("<span>a </span>b", "overflow-wrap:anywhere")`, "a b"},
		{`br("<span>a</span>b", "word-break:break-all")`, "a|b"},
		{`br("<b style='display:contents;white-space:nowrap'>字</b><span>字</span>", "")`, "字|字"},
		{`br("aa<span> bb</span>", "")`, "aa bb"},
		{`txt("a\u200b\nb")`, "a\u200bb/a\u200bb/4"},
		{`txt("a\u200b b")`, "a\u200b b/a\u200b b/4"},
		{`txt("a<wbr>\nb")`, "ab/ab/1"},
		{`txt("a\n<wbr>b")`, "a b/a b/2"},
		{`(() => { var d = put("a<span style='text-transform:capitalize'>b</span>c", ""), s = d.lastElementChild.innerText; d.remove(); return s; })()`, "b"},
		{`(() => { var d = put("A", "text-transform:math-auto"); getSelection().setBaseAndExtent(d.firstChild, 0, d.firstChild, 1); var s = "" + getSelection(); d.remove(); return s; })()`, "𝐴"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %q, not %q", c[0], got, c[1])
		}
	}
}
