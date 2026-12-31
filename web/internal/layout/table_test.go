package layout

import "testing"

const cell = `td{padding:0;border:0;height:10px}table{border-spacing:0}`

func TestTableAutoWidths(t *testing.T) {
	// Fixed widths stay; a percentage takes its share; the rest share
	// what's left by their max-content.
	checkBoxes(t, `<style>`+cell+`</style><table style="width:400px"><tr><td id="a" style="width:100px"></td><td id="b" style="width:25%"></td><td id="c"><div style="width:50px"></div></td><td id="d"><div style="width:150px"></div></td></tr></table>`, 800,
		[]box{{"a", 0, 0, 100, 10}, {"b", 100, 0, 100, 10}, {"c", 200, 0, 50, 10}, {"d", 250, 0, 150, 10}})
	// A shrink-to-fit table is as wide as its content.
	checkBoxes(t, `<style>`+cell+`</style><table id="t"><tr><td id="a"><div style="width:30px"></div></td><td><div style="width:40px"></div></td></tr></table>`, 800,
		[]box{{"t", 0, 0, 70, 10}, {"a", 0, 0, 30, 10}})
}

func TestTableSpans(t *testing.T) {
	checkBoxes(t, `<style>`+cell+`</style><table><tr><td id="r" rowspan="2"><div style="width:20px;height:50px"></div></td><td id="x"><div style="width:30px"></div></td></tr><tr><td id="y"></td></tr>
<tr><td id="c" colspan="2"><div style="width:100px"></div></td></tr></table>`, 800,
		// The colspan's excess is spread by the columns' widths.
		[]box{{"r", 0, 0, 40, 50}, {"x", 40, 0, 60, 25}, {"y", 40, 25, 60, 25}, {"c", 0, 50, 100, 10}})
}

func TestTableFixedLayout(t *testing.T) {
	// Columns come from <col> and the first row; later rows' content
	// doesn't widen them.
	checkBoxes(t, `<style>`+cell+`</style><table style="table-layout:fixed;width:300px"><col style="width:50px"><tr><td id="a"></td><td id="b" style="width:100px"></td><td id="c"></td></tr>
<tr><td id="d"><div style="width:200px"></div></td><td></td><td></td></tr></table>`, 800,
		[]box{{"a", 0, 0, 50, 10}, {"b", 50, 0, 100, 10}, {"c", 150, 0, 150, 10}, {"d", 0, 10, 50, 10}})
}

func TestTableCaptionAndGroups(t *testing.T) {
	// The caption is above the grid; thead comes first and tfoot last
	// whatever their source order.
	checkBoxes(t, `<style>`+cell+`caption{height:15px}</style><table id="t" style="width:100px"><caption id="cap"></caption><tfoot><tr><td id="f"></td></tr></tfoot><tbody><tr><td id="b"></td></tr></tbody><thead><tr><td id="h"></td></tr></thead></table>`, 800,
		[]box{{"t", 0, 0, 100, 45}, {"cap", 0, 0, 100, 15}, {"h", 0, 15, 100, 10}, {"b", 0, 25, 100, 10}, {"f", 0, 35, 100, 10}})
}

func TestTableSpacingAndCollapse(t *testing.T) {
	checkBoxes(t, `<style>td{padding:0;height:10px;width:20px}</style><table id="t" style="border-spacing:10px 4px;border:1px solid"><tr><td id="a" style="border:0"></td><td id="b" style="border:0"></td></tr></table>`, 800,
		[]box{{"t", 0, 0, 72, 20}, {"a", 11, 5, 20, 10}, {"b", 41, 5, 20, 10}})
	// Collapsed: the wider border wins, half of it in each cell.
	checkBoxes(t, `<style>td{padding:0;height:10px;width:20px;border:2px solid}</style><table id="t" style="border-collapse:collapse;border:4px solid"><tr><td id="a"></td><td id="b" style="border-left-width:6px"></td></tr></table>`, 800,
		// (Chrome's boxes: the 6px edge is shared 3 and 3, and the
		// cells are 10px of content with 1px and 3px of border each side.)
		[]box{{"t", 0, 0, 54, 18}, {"a", 2, 2, 25, 14}, {"b", 27, 2, 25, 14}})
}

func TestTableAnonymousAndVerticalAlign(t *testing.T) {
	// display:table-cell without a table gets one; cells align in rows.
	checkBoxes(t, `<style>td{padding:0}</style><div><span id="a" style="display:table-cell;width:30px;height:40px"></span><span id="b" style="display:table-cell;vertical-align:middle;width:10px"><span id="in" style="display:block;height:10px"></span></span></div>`, 800,
		[]box{{"a", 0, 0, 30, 40}, {"b", 30, 0, 10, 40}, {"in", 30, 15, 10, 10}})
}

// A fixed-layout table of a percentage width is as wide as it's let be
// (Blink's): a flex item, a float, an inline-block holding one fills what
// it's given (Google's live sports scores: a flex item 5px wide, its
// tiles piled up). Widths are Chrome's.
func TestTableFixedPercentFills(t *testing.T) {
	tbl := `<table id="t" style="width:100%;table-layout:fixed;border-spacing:0"><tr><td style="padding:0;width:50%">x</td><td style="padding:0;width:50%">y</td></tr></table>`
	for _, c := range []struct{ name, src string }{
		{"flex item", `<div style="display:flex;width:650px"><div id="i">` + tbl + `</div></div>`},
		{"float", `<div style="width:650px"><div id="i" style="float:left">` + tbl + `</div></div>`},
		{"inline-block", `<div style="width:650px"><div id="i" style="display:inline-block">` + tbl + `</div></div>`},
	} {
		p, doc := lay(t, `<!doctype html><body style="margin:0">`+c.src, 800)
		if r := rect(t, p, doc, "i"); r[2] != 650 {
			t.Errorf("%s: %v wide, want 650", c.name, r[2])
		}
		if r := rect(t, p, doc, "t"); r[2] != 650 {
			t.Errorf("%s: table %v wide, want 650", c.name, r[2])
		}
	}
}

// Fixed-layout percentage columns get what the length columns leave,
// shared in proportion when they'd take more; the table stays as wide as
// it's asked unless the lengths alone are wider. Widths are Chrome's.
func TestTableFixedPercentColumnsFit(t *testing.T) {
	cell := `<style>td{padding:0 1px;height:10px}</style>`
	t6 := `<table id="t" style="width:600px;table-layout:fixed;border-spacing:0"><tr>`
	checkBoxes(t, cell+t6+`<td id="a" style="width:400px"></td><td id="b" style="width:60%"></td></tr></table>`, 800,
		[]box{{"t", 0, 0, 600, 10}, {"a", 0, 0, 402, 10}, {"b", 402, 0, 198, 10}})
	checkBoxes(t, cell+t6+`<td id="a" style="width:70%"></td><td id="b" style="width:60%"></td></tr></table>`, 800,
		[]box{{"t", 0, 0, 600, 10}, {"a", 0, 0, 600 * 422 / 784.0, 10}, {"b", 600 * 422 / 784.0, 0, 600 * 362 / 784.0, 10}})
	checkBoxes(t, `<style>td{padding:0 20px;height:10px}</style>`+t6+`<td id="a" style="width:50%"></td><td id="b" style="width:50%"></td></tr></table>`, 800,
		[]box{{"t", 0, 0, 600, 10}, {"a", 0, 0, 300, 10}, {"b", 300, 0, 300, 10}})
	// (lengths alone wider: the table grows)
	checkBoxes(t, cell+t6+`<td id="a" style="width:400px"></td><td id="b" style="width:400px"></td></tr></table>`, 800,
		[]box{{"t", 0, 0, 804, 10}, {"a", 0, 0, 402, 10}, {"b", 402, 0, 402, 10}})
}

// An auto-layout table's max-content is widened so its percentage
// columns get their percentages (a 50% column wanting 103px wants a
// 206px table) where it's sized to fit (a float, an inline-block, an
// absolute box), but not in a flex or grid item, nor nested in an
// auto-width table's cell. Widths are Chrome's.
func TestTablePercentColumnsWiden(t *testing.T) {
	cells := `<tr><td style="padding:1px;width:50%"><div style="width:101px"></div></td><td style="padding:1px;width:50%"><div style="width:8px"></div></td></tr>`
	sum, wide := float32(2+103+2+10+2), float32(206+6)
	for _, c := range []struct {
		name, open, close string
		want              float32
	}{
		{"float", `<div id="i" style="float:left">`, `</div>`, wide},
		{"inline-block", `<div id="i" style="display:inline-block">`, `</div>`, wide},
		{"absolute", `<div style="position:relative"><div id="i" style="position:absolute">`, `</div></div>`, wide},
		{"flex item", `<div style="display:flex"><div id="i">`, `</div></div>`, sum},
		{"grid item", `<div style="display:grid;grid-template-columns:auto 1fr"><div id="i">`, `</div><div></div></div>`, sum},
		{"in an auto table's cell", `<div id="i" style="float:left"><table style="border-spacing:0"><tr><td style="padding:0">`, `</td></tr></table></div>`, sum},
	} {
		p, doc := lay(t, `<!doctype html><body style="margin:0"><div style="width:650px">`+c.open+`<table style="width:100%">`+cells+`</table>`+c.close+`</div>`, 800)
		if r := rect(t, p, doc, "i"); r[2] != c.want {
			t.Errorf("%s: %v wide, want %v", c.name, r[2], c.want)
		}
	}
}

// A table's never narrower than its captions, whatever width it's given,
// and it's placed as wide as that. Chrome's.
func TestTableAsWideAsCaption(t *testing.T) {
	const cap = `<caption id="c" style="width:40px;height:20px"></caption><tr><td id="d"></td></tr></table>`
	const css = `<style>` + cell + `</style>`
	for _, c := range []struct {
		src  string
		want []box
	}{
		{`<table id="t" style="width:20px">` + cap, []box{{"t", 0, 0, 40, 30}, {"c", 0, 0, 40, 20}, {"d", 0, 20, 40, 10}}},
		{`<table id="t" style="width:20px;margin-left:auto">` + cap, []box{{"t", 460, 0, 40, 30}, {"c", 460, 0, 40, 20}}},
		{`<table id="t" style="width:20px;table-layout:fixed;margin:0 auto">` + cap, []box{{"t", 230, 0, 40, 30}, {"d", 230, 20, 40, 10}}},
		{`<table id="t" style="width:20px;float:right">` + cap, []box{{"t", 460, 0, 40, 30}}},
		{`<div style="display:flex"><table id="t" style="width:20px">` + cap + `<div id="n" style="width:8px;height:5px"></div></div>`, []box{{"t", 0, 0, 40, 30}, {"n", 40, 0, 8, 5}}},
		// (nor than its columns)
		{`<table id="t" style="width:20px;margin-left:auto"><tr><td style="min-width:50px"></td></tr></table>`, []box{{"t", 450, 0, 50, 10}}},
	} {
		checkBoxes(t, css+c.src, 500, c.want)
	}
}
