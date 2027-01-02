package web

import (
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

// A range of a field's value follows what scripts and the user do to it,
// and is where its text is; out of the page, it's of nothing.
func TestOpaqueRange(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>*{margin:0}input,textarea{font:20px/25px monospace;border:0;padding:5px}</style><input id=i value="hello world"><br><textarea id=t cols=20>one
two</textarea><script>var at=r=>r.startOffset+"-"+r.endOffset, box=r=>{var b=r.getBoundingClientRect(),f=i.getBoundingClientRect();return b.width>0&&b.height>0&&b.left>=f.left&&b.right<=f.right}</script>`), "https://e.com/")
	z.relayout()
	for _, c := range [][2]string{
		{`var r=i.createValueRange(6,11); at(r)+r.startContainer+r.collapsed+box(r)`, "6-11undefinedfalsetrue"},
		{`i.setRangeText("XX",0,5); at(r)`, "3-8"},
		{`i.setRangeText("abc",4,5); at(r)+" "+i.value`, "3-10 XX wabcrld"},
		{`var q=t.createValueRange(1,6),a=q.getClientRects(); at(q)+" "+a.length+" "+(a[a.length-1].top>a[0].top)`, "1-6 3 true"},
		{`[()=>i.createValueRange(0,99),()=>{var n=document.createElement("input");n.type="date";n.createValueRange(0,0)},()=>new OpaqueRange].map(f=>{try{f()}catch(e){return e.name}}).join()`, "IndexSizeError,NotSupportedError,TypeError"},
		{`var h=new Highlight(r);CSS.highlights.set("x",h);var b=r.getBoundingClientRect();CSS.highlights.highlightsFromPoint(b.left+2,b.top+5).length+" "+h.has(r)`, "1 true"},
		{`i.setSelectionRange(0,0);i.focus();at(r)`, "3-10"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %s, want %s", c[0], got, c[1])
		}
	}
	z.relayout()
	f := z.fieldAt(z.cur.dom.ByID("i"))
	v := z.form.value(f)
	z.fieldEvent(zp.TextChanged{ID: f.id, Text: "Y" + v.text, Edit: &zp.TextEdit{Was: v.text, Anchor: 0, Caret: 0}})
	for _, c := range [][2]string{
		{`at(r)+" "+i.value`, "4-11 YXX wabcrld"},
		{`i.value="other";at(r)`, "0-0"},
		{`var T=t;r=T.createValueRange(1,3);T.remove();document.body.append(T);at(r)+" "+r.getClientRects().length`, "0-0 0"},
	} {
		if got := eval(t, z, c[0]); got != c[1] {
			t.Errorf("%s: %s, want %s", c[0], got, c[1])
		}
	}
}
