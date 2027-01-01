package web

import (
	"strings"
	"testing"
)

// MathML's boxes: <math> in a line or (display=block) across, an <mspace>
// its width × height+depth (depth below the baseline), mathcolor and how a
// one-letter <mi> is slanted.
func TestMathMLLayout(t *testing.T) {
	s := &site{pages: map[string]string{"https://e.test/": `<!doctype html><body style="margin:0;width:400px">x<math id=m><mi id=i>x</mi><mi id=f>sin</mi><mo>+</mo><mn mathcolor=red id=n>2</mn></math>
<div><math display=block><mspace id=sp height='10px' depth='5px' width='3em'/></math></div>`}}
	z := scripted(t, s, "https://e.test/")
	got := eval(t, z, `var e = document.createElement('div'); e.innerHTML = "<math><mspace height='23px' width='77px'/></math>"; document.body.appendChild(e);
var b = e.firstChild.firstChild.getBoundingClientRect(), c = sp.getBoundingClientRect();
JSON.stringify([b.width, b.height, c.width, c.height, c.x, getComputedStyle(m).display, getComputedStyle(i).textTransform, getComputedStyle(f).display, getComputedStyle(n).color])`)
	if want := `[77,23,48,15,176,"math","math-auto","block math","rgb(255, 0, 0)"]`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// mathPage is a page with formula m in it, its boxes as rects() gives them:
// x, y (from m's), width and height of each element in m.
func mathPage(m string) string {
	return `<!doctype html><style>body { margin: 0; width: 400px } math { font: 20px serif }</style><div id=d>` + m + `</div><script>
function rects(m) {
	var b = m.getBoundingClientRect();
	return [m, ...m.querySelectorAll("*")].map(function (e) { var r = e.getBoundingClientRect(); return [r.x - b.x, r.y - b.y, r.width, r.height].map(Math.round).join(" ") }).join(", ");
}
</script>`
}

// TestMathMLParts: fractions, scripts, limits, multiscripts, padding and
// rows, as Chrome has them (what's in them has no font's measures).
func TestMathMLParts(t *testing.T) {
	sp := func(w, h, d string) string {
		return "<mspace width=" + w + "px height=" + h + "px depth=" + d + "px></mspace>"
	}
	for _, c := range []struct{ name, in, want string }{
		{"row", sp("10", "20", "5") + sp("10", "5", "15"), "0 0 20 35, 0 0 10 25, 10 15 10 20"},
		{"row backwards", "<mrow dir=rtl>" + sp("10", "20", "5") + sp("30", "5", "15") + "</mrow>", "0 0 40 35, 0 0 40 35, 30 0 10 25, 0 15 30 20"},
		{"padding", "<mpadded lspace=5px voffset=10px height=40px depth=3px width=50px>" + sp("10", "20", "0") + "</mpadded>", "0 0 50 43, 0 0 50 43, 5 10 10 20"},
		{"an odd fraction is a row", "<mfrac>" + sp("10", "20", "0") + "</mfrac>", "0 0 12 20, 0 0 12 20, 1 0 10 20"},
		{"prescripts", "<mmultiscripts>" + sp("10", "50", "0") + "<mprescripts></mprescripts>" + sp("20", "1", "0") + sp("30", "1", "0") + "</mmultiscripts>", "0 0 44 54, 0 0 44 54, 34 0 10 50, 34 50 0 0, 14 53 20 1, 4 3 30 1"},
	} {
		z := scripted(t, onePage(mathPage("<math id=m>"+c.in+"</math>")), "https://e.com/")
		if got := eval(t, z, `rects(m)`); got != c.want {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

// TestMathMLStretch: brackets grow with what's between them, and are
// unstretched again when it's gone; limits go beside a sign in a line.
func TestMathMLStretch(t *testing.T) {
	z := scripted(t, onePage(mathPage(`<math id=m><mrow><mo id=o>|</mo><mspace id=s height=10px></mspace><mo>|</mo></mrow>
<munderover id=u><mo>∑</mo><mn id=lo>1</mn><mn id=hi>2</mn></munderover></math>`)), "https://e.com/")
	if got := eval(t, z, `var a = lo.getBoundingClientRect(), b = u.firstChild.getBoundingClientRect(), c = [a.x >= b.right - 1];
m.setAttribute("display", "block"); a = lo.getBoundingClientRect(); b = u.firstChild.getBoundingClientRect(); c.push(a.y >= b.bottom, Math.abs(a.x + a.width / 2 - b.x - b.width / 2) < 1); "" + c`); got != "true,true,true" {
		t.Errorf("limits beside, below, centred: %s", got)
	}
}

// TestMathMLKept: a formula changed by a script is laid out as the same
// formula made afresh.
func TestMathMLKept(t *testing.T) {
	z := scripted(t, onePage(mathPage("")), "https://e.com/")
	got := eval(t, z, `
var seed = 7, out = [];
function rnd(n) { seed = (seed * 48271) % 2147483647; return seed % n; }
function pick(a) { return a[rnd(a.length)]; }
function make(n) {
	var e = document.createElementNS("http://www.w3.org/1998/Math/MathML", n ? pick(["mrow", "mfrac", "msqrt", "mroot", "msub", "msup", "msubsup", "munder", "mover", "munderover", "mmultiscripts", "mpadded", "mstyle"]) : pick(["mi", "mn", "mo", "mo", "mo", "mspace"]));
	if (n) for (var i = rnd(3) + 1; i > 0; i--) e.append(make(rnd(3) ? n - 1 : 0));
	else if (e.localName != "mspace") e.textContent = pick(["(", "|", "→", "∑", "x", "+", "1", "{"]);
	change(e);
	return e;
}
function change(e) {
	var v = pick(["width 30px", "height 40px", "depth 20px", "linethickness 5px", "displaystyle true", "displaystyle false", "scriptlevel 1", "stretchy true", "stretchy false", "form prefix", "minsize 3em", "lspace 1em", "accent true", "dir rtl", "voffset 9px"]).split(" ");
	rnd(3) ? e.setAttribute(v[0], v[1]) : e.removeAttribute(v[0]);
}
for (var i = 0; i < 60; i++) {
	var m = document.createElementNS("http://www.w3.org/1998/Math/MathML", "math");
	d.replaceChildren(m); m.append(make(3), make(3));
	rects(m);
	for (var j = 0; j < 8; j++) {
		var all = m.querySelectorAll("*"), e = all[rnd(all.length)];
		switch (rnd(5)) {
		case 0: if (e.parentNode != m) e.remove(); break;
		case 1: e.before(make(rnd(3))); break;
		default: change(e);
		}
		var was = rects(m), html = m.outerHTML, f = m.cloneNode(true);
		m.replaceWith(f);
		var now = rects(f);
		if (was != now) { out.push(i + "." + j + " " + html + "\n" + was + "\n" + now); break; }
		f.replaceWith(m);
	}
}
out.length + " differ " + out.slice(0, 2).join("\n")`)
	if !strings.HasPrefix(got, "0 differ") {
		t.Error(got)
	}
}

// TestRowsInNoGroup: rows a script puts straight into a table are as if in
// one group, for cells spanning down them; a caption between two parts
// them (Chrome's numbers).
func TestRowsInNoGroup(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body { margin: 0 } td { padding: 0 } table { border-spacing: 0 }</style><table id=t></table>`), "https://e.com/")
	for _, c := range []struct{ rows, want string }{
		{"10,90,3 20,10/20,10/20,10 30,5", "0 0 10 90, 10 0 20 30, 10 30 20 30, 10 60 20 30, 30 60 30 30"},
		{"10,90,0 20,10/20,10/caption/20,10 30,5", "0 0 20 90, 20 0 30 45, 20 45 30 45, 0 90 20 10, 20 90 30 10"},
	} {
		got := eval(t, z, `t.innerHTML = ""; for (const r of "`+c.rows+`".split("/")) {
	if (r == "caption") { t.append(document.createElement(r)); continue; }
	const tr = document.createElement("tr"); t.append(tr);
	for (const c of r.split(" ")) { const [w, h, n] = c.split(","), td = document.createElement("td"); td.innerHTML = "<div style='width:" + w + "px;height:" + h + "px'></div>"; if (n) td.rowSpan = n; tr.append(td); }
}
[...t.querySelectorAll("td")].map(function (e) { const r = e.getBoundingClientRect(); return [r.x, r.y, r.width, r.height].join(" ") }).join(", ")`)
		if got != c.want {
			t.Errorf("%s: got %s, want %s", c.rows, got, c.want)
		}
	}
	// Columns spanned in MathML.
	z = scripted(t, onePage(mathPage(`<math id=m><mtable><mtr><mtd style="padding:0" columnspan=2><mspace width=80px></mspace></mtd><mtd style="padding:0"><mspace width=5px></mspace></mtd></mtr></mtable></math>`)), "https://e.com/")
	if got := eval(t, z, `m.querySelectorAll("mtd")[1].getBoundingClientRect().x`); got != "80" {
		t.Errorf("after a cell spanning two columns: at %s", got)
	}
}
