package layout

import (
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// width is how wide the text in id's box is.
func textWidth(p *Page, doc *dom.Document, id string) (w float32) {
	for _, ln := range p.BoxOf(doc.ByID(id)).Lines {
		for _, f := range ln.Frags {
			if f.Kind == FragText {
				w += f.W
			}
		}
	}
	return w
}

// Text beside other text in its font kerns with it across elements, unless
// there's an edge between; and a ligature across them is the first's.
func TestShapedAcross(t *testing.T) {
	src := page + `<style>div{font:40px "Liberation Serif","Times New Roman",serif}b{font-weight:inherit}</style>
<div id=one>AVA</div><div id=plain>A<b>V</b>A</div><div id=nest>A<b style="color:red"><i style="font-style:normal">V</i></b>A</div>
<div id=float>A<b style="float:left"></b>VA</div>
<div id=apart style="font-kerning:none">AVA</div><div id=pad>A<b style="padding:0 1px">V</b>A</div><div id=up>A<b style="vertical-align:1px">V</b>A</div>
<div id=wbr>A<wbr>V<wbr>A</div><div id=spaced style="letter-spacing:1px">AVA</div><div id=some>A<b style="letter-spacing:1px">V</b>A</div>`
	p, doc := lay(t, src, 600)
	one, apart := textWidth(p, doc, "one"), textWidth(p, doc, "apart")
	if one >= apart {
		t.Skip("the font doesn't kern")
	}
	for id, want := range map[string]float32{"plain": one, "nest": one, "pad": apart, "up": apart, "wbr": apart, "spaced": one + 3, "some": apart + 1} {
		if w := textWidth(p, doc, id); w < want-0.1 || w > want+0.1 {
			t.Errorf("%s: %v wide; want %v", id, w, want)
		}
	}
	for id, want := range map[string]bool{"plain": true, "pad": true} {
		if n := 0; want {
			for _, f := range p.BoxOf(doc.ByID(id)).Lines[0].Frags {
				n += len(f.Glyphs)
			}
			if n != 3 {
				t.Errorf("%s: %d glyphs; want 3", id, n)
			}
		}
	}
}

// Letters that join do across elements, whatever the edges, but not past
// what's isolated.
func TestJoinedAcross(t *testing.T) {
	src := page + `<style>div{font:40px "Noto Naskh Arabic","Noto Sans Arabic","DejaVu Sans",serif;direction:rtl}</style>
<div id=one>ععع</div><div id=alone>ع ع ع</div><div id=plain>ع<b style="font-weight:inherit">ع</b>ع</div>
<div id=pad>ع<b style="font-weight:inherit;margin:0 3px">ع</b>ع</div><div id=wbr>ع<wbr>ع<wbr>ع</div><div id=isol>ع<bdi>ع</bdi>ع</div>`
	p, doc := lay(t, src, 600)
	glyphs := func(id string) (out []uint32) {
		for _, f := range p.BoxOf(doc.ByID(id)).Lines[0].Frags {
			for _, g := range f.Glyphs {
				if g.Advance() > 0 && f.Text != " " {
					out = append(out, uint32(g.ID))
				}
			}
		}
		return out
	}
	set := func(ids []uint32) map[uint32]bool {
		m := map[uint32]bool{}
		for _, i := range ids {
			m[i] = true
		}
		return m
	}
	one := set(glyphs("one"))
	if len(one) < 3 {
		t.Skip("no font with Arabic")
	}
	for _, id := range []string{"plain", "pad", "wbr"} {
		if got := set(glyphs(id)); len(got) != 3 {
			t.Errorf("%s: %d forms; want 3 (%v)", id, len(got), got)
		}
	}
	if got := set(glyphs("isol")); len(got) != 1 {
		t.Errorf("isolated: %d forms; want 1", len(got))
	}
}
