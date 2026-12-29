package layout

import "testing"

const tcss = `<!DOCTYPE html><style>body{margin:0}table{border-spacing:10px}td{padding:0}i{display:block;width:30px;height:20px}.c{visibility:collapse}</style>`

// Rows and columns with visibility: collapse take no room, nor spacing, as
// Chrome has them.
func TestCollapsedTracks(t *testing.T) {
	checkBoxes(t, tcss+`<table id=t><tr id=a class=c><td><i></i><tr id=b><td><i></i><td><i></i><tr id=c><td><i></i></table>`, 400, []box{
		{"t", 0, 0, 90, 70}, {"a", 10, 10, 70, 0}, {"b", 10, 10, 70, 20}, {"c", 10, 40, 70, 20}})
	checkBoxes(t, tcss+`<table id=t><col><col class=c><col><tr><td id=a><i></i><td id=b><i></i><td id=c><i></i><tr><td colspan=2 id=d><i></i><td><i></i></table>`, 400, []box{
		{"t", 0, 0, 90, 70}, {"a", 10, 10, 30, 20}, {"b", 40, 10, 0, 20}, {"c", 50, 10, 30, 20}, {"d", 10, 40, 30, 20}})
}

// rowspan=0 is to the end of the row group, and takes its place in each row.
func TestRowspanZero(t *testing.T) {
	checkBoxes(t, tcss+`<table><tr><td rowspan=0 id=a><i></i><td><i></i><tr><td id=b><i></i><tr><td id=c><i></i><td id=d><i></i></table>`, 400, []box{
		{"a", 10, 10, 30, 80}, {"b", 50, 40, 30, 20}, {"c", 50, 70, 30, 20}, {"d", 90, 70, 30, 20}})
}

// Columns share what's over as Chrome has them: those that don't say first,
// though there's nothing in them.
func TestColumnsShare(t *testing.T) {
	css := `<!DOCTYPE html><style>body{margin:0}table{border-spacing:0}td{padding:0}</style>`
	checkBoxes(t, css+`<table style="width:200px"><tr><td id=a><td id=b style="width:60%"></table>`, 400, []box{
		{"a", 0, 0, 80, 0}, {"b", 80, 0, 120, 0}})
	checkBoxes(t, css+`<table style="width:200px"><tr><td id=a style="width:30px"><td id=b></table>`, 400, []box{
		{"a", 0, 0, 30, 0}, {"b", 30, 0, 170, 0}})
}

// A positioned table is no wider than what it's placed in, wherever it starts.
func TestAbsoluteTableWidth(t *testing.T) {
	checkBoxes(t, `<!DOCTYPE html><style>body{margin:0}i{display:inline-block;width:40px;height:10px}table{border-spacing:0;position:absolute;left:-100px;line-height:0}td{padding:0}</style>
<div style="position:relative;width:100px;height:100px;margin-left:100px"><table id=t><td><i></i><i></i><i></i></table></div>`, 400, []box{{"t", 0, 0, 100, 20}})
}
