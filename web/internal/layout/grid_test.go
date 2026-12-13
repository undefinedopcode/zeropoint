package layout

import (
	"fmt"
	"testing"
)

func TestGridTracks(t *testing.T) {
	// 100px, then 1fr and 2fr share what's left of 400 after the gaps.
	checkBoxes(t, `<div style="display:grid;grid-template-columns:100px 1fr 2fr;column-gap:10px;row-gap:5px;width:400px">
<div id="a" style="height:10px"></div><div id="b" style="height:20px"></div><div id="c"></div><div id="d" style="height:5px"></div></div>`, 800,
		[]box{{"a", 0, 0, 100, 10}, {"b", 110, 0, 280.0 / 3, 20}, {"c", 120 + 280.0/3, 0, 560.0 / 3, 20}, {"d", 0, 25, 100, 5}})
}

func TestGridRepeatAndMinmax(t *testing.T) {
	// auto-fill: as many 100px columns as fit in 350 (3); auto-fit
	// collapses the empty ones, so 2 items take 175 each.
	checkBoxes(t, `<div style="display:grid;grid-template-columns:repeat(auto-fill,100px);width:350px"><div id="a" style="height:5px"></div><div id="b"></div><div id="c"></div><div id="d" style="height:5px"></div></div>
<div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(100px,1fr));width:350px"><div id="e" style="height:5px"></div><div id="f"></div></div>`, 800,
		[]box{{"a", 0, 0, 100, 5}, {"c", 200, 0, 100, 5}, {"d", 0, 5, 100, 5}, {"e", 0, 10, 175, 5}, {"f", 175, 10, 175, 5}})
}

func TestGridAreasAndLines(t *testing.T) {
	checkBoxes(t, `<div style="display:grid;grid-template-areas:'head head' 'side main';grid-template-columns:[l] 100px [mid] 200px [r];grid-template-rows:20px 50px">
<div id="m" style="grid-area:main"></div><div id="h" style="grid-area:head"></div><div id="s" style="grid-area:side"></div></div>
<div style="display:grid;grid-template-columns:[l] 100px [mid] 200px [r];grid-auto-rows:10px">
<div id="n" style="grid-column:mid / r"></div><div id="sp" style="grid-column:span 2"></div><div id="neg" style="grid-column:1 / -1;grid-row:3"></div></div>`, 800,
		[]box{{"h", 0, 0, 300, 20}, {"s", 0, 20, 100, 50}, {"m", 100, 20, 200, 50},
			{"n", 100, 70, 200, 10}, {"sp", 0, 80, 300, 10}, {"neg", 0, 90, 300, 10}})
}

func TestGridAutoFlowAndAlignment(t *testing.T) {
	// A spanning item skips ahead; dense packing would fill the hole, row
	// flow doesn't. Items are centred in their areas by justify/align-items.
	checkBoxes(t, `<div style="display:grid;grid-template-columns:repeat(3,100px);grid-auto-rows:20px;justify-items:center;align-items:end">
<div id="a" style="width:10px;height:10px"></div><div id="b" style="grid-column:span 3;width:10px;height:10px"></div><div id="c" style="width:10px;height:10px"></div></div>`, 800,
		[]box{{"a", 45, 10, 10, 10}, {"b", 145, 30, 10, 10}, {"c", 45, 50, 10, 10}})
}

// A grid item aligned to its start (not stretched down its area) whose
// height is all percentage padding (an image's aspect-ratio box) is as
// tall as that padding at its width, as Chrome has it: it was measured
// at its preferred width, nothing, and so had no height (a news site's
// thumbnails showed their top pixel).
func TestGridStartItemPercentPadding(t *testing.T) {
	p, doc := lay(t, page+`<div style="display:grid;width:320px"><div id=a style="align-self:flex-start;overflow:hidden"><div style="height:0;padding-bottom:75%"></div></div></div>
<div style="display:grid;width:320px"><div id=b style="align-self:start"><div style="min-height:1px"><div style="height:0;padding-bottom:75%"></div></div></div></div>
<div style="display:grid;width:320px"><div id=c style="align-self:start"><div style="padding-top:10%"></div></div></div>
<div style="display:grid;grid-template-areas:'image' 'hat';width:320px"><div id=d style="grid-area:image;align-self:flex-start;overflow:hidden;margin-bottom:16px"><a href=#><div style="position:relative;overflow:hidden"><div style="height:0;padding-bottom:75%"></div></div></a></div><div style="grid-area:hat;height:10px"></div></div>`, 800)
	for id, want := range map[string]float32{"a": 240, "b": 240, "c": 32, "d": 240} {
		if r := rect(t, p, doc, id); !near(r[3], want) || !near(r[2], 320) {
			t.Errorf("#%s is %vx%v, want 320x%v", id, r[2], r[3], want)
		}
	}
}

func TestSubgrid(t *testing.T) {
	// Rows of a max-content 1fr grid, spanning it as subgrids of its
	// columns: the widest label (60) sizes the first column for all of
	// them (a results chart's party codes). Not in a grid, a subgrid has
	// no columns of its own: one, its items down it.
	label := func(id string, w int) string {
		return fmt.Sprintf(`<div id="%s"><div style="width:%dpx;height:20px"></div></div>`, id, w)
	}
	row := `<div style="display:grid;grid-template-columns:subgrid;grid-column:1/-1">%s<div id="%s" style="height:20px"></div></div>`
	checkBoxes(t, `<div style="display:grid;grid-template-columns:max-content 1fr;row-gap:4px;width:500px">`+
		fmt.Sprintf(row, label("l1", 40), "b1")+fmt.Sprintf(row, label("l2", 60), "b2")+`</div>
<div style="display:grid;grid-template-columns:subgrid;width:100px"><div id="x" style="height:5px"></div><div id="y" style="height:5px"></div></div>`, 800,
		[]box{{"l1", 0, 0, 60, 20}, {"b1", 60, 0, 440, 20}, {"l2", 0, 24, 60, 20}, {"b2", 60, 24, 440, 20},
			{"x", 0, 44, 100, 5}, {"y", 0, 49, 100, 5}})
}

// An image max-width: 100% in an fr column doesn't hold the column open
// at its own width (its min-content contribution is as if zero): the
// columns share the grid 3:1, and the image shrinks to fit its column.
func TestGridCompressibleImage(t *testing.T) {
	checkBoxes(t, `<div style="display:grid;grid-template-columns:3fr 1fr;width:400px">
<div id="a"><p style="margin:0"><img id="i" width="600" height="100" style="max-width:100%;display:block"></p></div><div id="b" style="height:10px"></div></div>`, 800,
		[]box{{"a", 0, 0, 300, 100}, {"i", 0, 0, 300, 100}, {"b", 300, 0, 100, 10}})
}
