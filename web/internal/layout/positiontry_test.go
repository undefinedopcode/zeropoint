package layout

import "testing"

// @position-try rules: a fallback's declarations replace the element's
// (over inline style), the first that fits is used, position-try-order
// sorts them by their containing block, and only an anchor in the
// containing block is used.
func TestPositionTry(t *testing.T) {
	const css = `<style>
body{margin:0}
.cb{position:relative;width:190px;height:70px}
.a{anchor-name:--a;margin-left:50px;width:100px;height:30px}
.t{position:absolute;position-try-fallbacks:--left,--below;width:40px;height:15px;margin:5px;left:anchor(--a right);top:anchor(--a top)}
@position-try --left{inset:auto;right:anchor(--a left);top:anchor(--a top)}
@position-try --below{inset:auto;left:anchor(--a left);top:anchor(--a bottom)}
@position-try --wide{inset:auto;right:anchor(--a left)}
@position-try --narrow{inset:auto;left:anchor(--a right)}
</style>`
	p, doc := lay(t, css+`<div class=cb><div class=a></div><div class=t id=t style="left:999px"></div></div>`+
		`<div class=cb><div class=a style="margin-left:5px;width:180px"></div><div class=t id=u></div></div>`+
		`<div class=cb><div class=a></div><div class=t id=v style="left:999px;position-try:most-width --narrow, --wide"></div></div>`, 400)
	if r := rect(t, p, doc, "t"); !near(r[0], 5) {
		t.Errorf("--left: x %v, want 5", r[0])
	}
	if r := rect(t, p, doc, "u"); !near(r[0], 10) || !near(r[1], 70+30+5) {
		t.Errorf("--below: at %v, want (10, 105)", r)
	}
	if r := rect(t, p, doc, "v"); !near(r[0], 5) {
		t.Errorf("most-width: x %v, want --wide's 5", r[0])
	}
}
