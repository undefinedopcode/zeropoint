package layout

import "testing"

// Insets that cross leave no room, at the start one's edge (the end one's
// right to left); what's aligned or has margins goes by that.
func TestInsetsCross(t *testing.T) {
	const c = `<div style="position:relative;width:20px;height:20px;`
	checkBoxes(t, `<!doctype html><body style="margin:0">`+
		c+`"><i id=a style="position:absolute;inset:18px;margin:-10px"></i></div>`+
		c+`direction:rtl"><i id=b style="position:absolute;inset:18px;margin:-10px"></i></div>`+
		c+`"><i id=c style="position:absolute;inset:15px;width:10px;height:10px;place-self:unsafe center"></i></div>`+
		c+`direction:rtl"><i id=d style="position:absolute;inset:15px;width:10px;height:10px;place-self:unsafe center"></i></div>`+
		c+`"><i id=e style="position:absolute;inset:18px;margin:auto;width:12px;height:12px"></i></div>`+
		`<div id=f style="width:max-content;text-indent:20px"><i style="position:absolute">xxx</i></div>`, 300, []box{
		{"a", 8, 8, 20, 20}, {"b", -8, 28, 20, 20}, {"c", 10, 50, 10, 10}, {"d", 0, 70, 10, 10}, {"e", 18, 92, 12, 12}, {"f", 0, 100, 0, 0},
	})
}

// An inline box over lines of vertical-lr holds what's placed in it from its
// first line, on the left.
func TestInlineBlockLR(t *testing.T) {
	p, doc := lay(t, `<!doctype html><body style="margin:0"><div style="writing-mode:vertical-lr;position:relative;font:20px/30px monospace;width:200px;height:100px"><span style="position:relative;border:10px solid">AA<i id=m style="position:absolute;top:0;left:0;width:5px;height:5px"></i>AA BBBB CCCC</span></div>`, 300)
	if r, ok := p.RectOf(doc.ByID("m")); !ok || r[0] != 2 {
		t.Errorf("at %v; want it on the first line", r)
	}
}
