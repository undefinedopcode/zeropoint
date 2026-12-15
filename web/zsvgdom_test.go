package web

import "testing"

// SVG elements' interfaces (by tag), their animated values reflecting
// their attributes, and their geometry: the bounding box, the CTMs and
// a path's length, from the same attributes the picture is drawn from.
func TestSVGDOM(t *testing.T) {
	s := &site{pages: map[string]string{"https://e.test/": `<!doctype html><body style="margin:0"><svg id=s width=200 height=100 viewBox="0 0 400 200">
<filter id=f><feColorMatrix id=cm type=saturate values="0.5"/><feGaussianBlur id=gb stdDeviation="2 3"/></filter>
<g id=g transform="translate(10,20)"><rect id=r x=5 y=6 width=50 height=40 /><circle id=c cx=100 cy=50 r=10 /></g>
<path id=p d="M0 0 L30 40"/><polyline id=pl points="1,2 3,4"/><foreignObject id=fo x=1 y=2 width=30 height=40><div>hi</div></foreignObject></svg>`}}
	z := scripted(t, s, "https://e.test/")
	got := eval(t, z, `var o = [];
o.push(String(s), String(cm), String(fo), cm instanceof SVGFEColorMatrixElement, r instanceof SVGGeometryElement, s instanceof SVGGraphicsElement);
o.push(SVGFEColorMatrixElement.SVG_FECOLORMATRIX_TYPE_SATURATE, cm.type.baseVal, cm.type === cm.type, cm.values.baseVal.numberOfItems, cm.values.baseVal.getItem(0).value, cm.in1.baseVal);
o.push(gb.stdDeviationX.baseVal, gb.stdDeviationY.baseVal, r.x.baseVal.value, r.width.baseVal.valueAsString);
r.width.baseVal.value = 70; o.push(r.getAttribute("width"));
cm.type.baseVal = SVGFEColorMatrixElement.SVG_FECOLORMATRIX_TYPE_HUEROTATE; o.push(cm.getAttribute("type"));
var b = g.getBBox(); o.push([b.x, b.y, b.width, b.height].join(" "));
var m = r.getCTM(); o.push([m.a, m.e, m.f].join(" "));
o.push(p.getTotalLength(), p.getPointAtLength(25).y, s.viewBox.baseVal.width, g.transform.baseVal.getItem(0).type, g.transform.baseVal.getItem(0).matrix.e);
pl.points.appendItem(s.createSVGPoint()); o.push(pl.getAttribute("points"));
o.push(c.r.baseVal.value, r.ownerSVGElement === s, fo.width.baseVal.value, (function () { try { new SVGLength(); return "made"; } catch (e) { return e.name; } })());
JSON.stringify(o)`)
	want := `["[object SVGSVGElement]","[object SVGFEColorMatrixElement]","[object SVGForeignObjectElement]",true,true,true,` +
		`2,2,true,1,0.5,"",2,3,5,"50","70","hueRotate","5 6 105 54","0.5 5 10",50,20,400,2,10,"1,2 3,4 0,0",10,true,30,"TypeError"]`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
