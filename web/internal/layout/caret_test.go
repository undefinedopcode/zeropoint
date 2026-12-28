package layout

import "testing"

// What's edited has room for a line when there's nothing in it, as long
// as it isn't in something edited itself.
func TestEmptyEditable(t *testing.T) {
	src := page + `<style>div,p,span{font:20px/30px sans-serif;margin:0}</style>
<div id=a contenteditable></div><div id=b contenteditable><p id=c></p></div><div id=d contenteditable style="min-height:10px;padding:5px"></div>
<div id=e contenteditable style="height:7px"></div><div id=f contenteditable style="display:flex"></div><div id=g contenteditable><span></span></div>
<div id=h contenteditable=false></div><div id=i contenteditable><div style="position:absolute">x</div></div><div id=j contenteditable> </div>
<div id=k contenteditable=plaintext-only><!--x--></div>`
	p, doc := lay(t, src, 600)
	for id, want := range map[string]float32{"a": 30, "b": 0, "c": 0, "d": 40, "e": 7, "f": 30, "g": 30, "h": 0, "i": 30, "j": 30, "k": 30} {
		if h := p.BoxOf(doc.ByID(id)).H; h != want {
			t.Errorf("%s is %v high; want %v", id, h, want)
		}
	}
}
