package layout

import (
	"strconv"
	"strings"
	"testing"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
)

// A big flex item measured in full keeps that layout for where it's put
// (fullAt), but not once something in it has been laid out again to
// measure (an outer grid sizing its columns does, deep in the item):
// its lines are then without their text, and kept, they'd be shown so.
// Google's results showed their titles and snippets blank so.
func TestFullLayoutRemeasured(t *testing.T) {
	var many strings.Builder
	for i := range 1200 {
		many.WriteString("<i>" + strconv.Itoa(i) + "</i>")
	}
	doc, err := dom.ParseString(page + `<div style="display:flex"><div id=big>
<div id=col style="display:flex;flex-direction:column-reverse"><span id=t style="display:block">Title text</span><span>site</span></div>
<div>` + many.String() + `</div></div></div>`)
	if err != nil {
		t.Fatal(err)
	}
	st := style.New(css.Env{Width: 800, Height: 600, Scale: 1})
	st.LoadDocument(doc, nil, nil)
	st.Compute(doc)
	root := Build(doc, nil)
	l := &Layout{Text: sys}
	l.Run(root, 800, 600)
	var find func(b *Box, n *dom.Node) *Box
	find = func(b *Box, n *dom.Node) *Box {
		if b.Node == n {
			return b
		}
		for _, c := range b.Children {
			if x := find(c, n); x != nil {
				return x
			}
		}
		return nil
	}
	big, col := find(root, doc.ByID("big")), find(root, doc.ByID("col"))
	if big == nil || col == nil || !l.big(big) {
		t.Fatal("no big item")
	}
	l.heightAt(big, 400, 800, -1)
	if big.fullAt == nil {
		t.Fatal("the big item wasn't laid out in full")
	}
	l.measuring++
	l.heightAt(col, 100, 400, -1)
	l.measuring--
	if big.fullAt != nil {
		t.Error("measuring what's in it kept the big item's full layout as its own")
	}
}
