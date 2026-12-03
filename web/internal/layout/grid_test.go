package layout

import "testing"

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
