package web

import "testing"

// What HTML's old attributes and Chrome's own style sheet give elements
// (as recorded from Chrome): a table's borders and its cells', an
// <iframe>'s margins, a <picture>'s sizes, headings in sections.
func TestHTMLDefaults(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://d.test/": `<!doctype html><style>
@namespace url(urn:other);
i { color: rgb(1, 2, 3); }
.k { color: rgb(4, 5, 6); }
*|u { color: rgb(7, 8, 9); }
</style><body><div id=m></div>`}}, "https://d.test/")
	got := eval(t, z, `var m = document.getElementById('m'), out = [];
		var cs = function (e) { return getComputedStyle(e); };
		var b = function (e) { var s = cs(e); return ['Top', 'Right', 'Bottom', 'Left'].map(function (k) { return parseInt(s['border' + k + 'Width']) + s['border' + k + 'Style'][0]; }).join(''); };
		var table = function (a) { m.innerHTML = '<table ' + a + '><colgroup><col></colgroup><tbody><tr><td>x</td></tr></tbody></table>';
			var t = m.firstChild; out.push([a, b(t), cs(t).borderCollapse[0], b(t.querySelector('colgroup')), b(t.querySelector('tbody')), b(t.querySelector('td'))].join(' ')); return t; };
		table('border'); table('rules=all'); table('rules=rows'); table('rules=groups'); table('border=2 bordercolor=red'); table('frame=above border=2');
		var t = table(''); t.setAttribute('cellpadding', '7px'); out.push(cs(t.querySelector('td')).padding);
		t.appendChild(document.createElement('form')); out.push(cs(t.lastChild).display);
		m.innerHTML = '<article><h1>x</h1></article>'; out.push(cs(m.querySelector('h1')).fontSize);
		m.innerHTML = '<font face="serif, A b">x</font>'; out.push(cs(m.firstChild).fontFamily);
		m.innerHTML = '<picture><source srcset="data:,x" width=30 height="40%"><img width=7></picture>';
		var img = m.querySelector('img'); out.push(cs(img).width); m.querySelector('source').setAttribute('width', 31); out.push(cs(img).width);
		m.innerHTML = '<iframe marginwidth=3></iframe>'; var f = m.firstChild, fb = f.contentDocument.body;
		out.push(cs(fb).marginLeft + ' ' + cs(fb).marginTop); f.setAttribute('marginheight', 5); out.push(cs(fb).marginTop);
		m.innerHTML = '<i>x</i><b class=k>x</b><u>x</u>'; var o = document.createElementNS('urn:other', 'i'); m.appendChild(o);
		out.push([].map.call(m.children, function (e) { return cs(e).color.replace(/[^\d,]/g, ''); }).join(' '));
		out.push(document.getElementById(''));
		out.join('\n')`)
	want := `border 1o1o1o1o s 0n0n0n0n 0n0n0n0n 1i1i1i1i
rules=all 0h0h0h0h c 0n0n0n0n 0n0n0n0n 1s1s1s1s
rules=rows 0h0h0h0h c 0n0n0n0n 0n0n0n0n 1s0n1s0n
rules=groups 0h0h0h0h c 0n1s0n1s 1s0n1s0n 0n0n0n0n
border=2 bordercolor=red 2s2s2s2s s 0n0n0n0n 0n0n0n0n 1s1s1s1s
frame=above border=2 1s0h0h0h s 0n0n0n0n 0n0n0n0n 1i1i1i1i
 0n0n0n0n s 0n0n0n0n 0n0n0n0n 0n0n0n0n
7px
none
32px
serif, "A b"
30px
31px
3px 8px
5px
0,0,0 0,0,0 7,8,9 1,2,3
`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// Anchors in vertical flows: the sides anchor() names are the page's,
// wherever the box and its anchors are.
func TestVerticalAnchors(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://v.test/": `<!doctype html><style>
body { margin: 0 } .c { position: relative; width: 600px; height: 400px }
.a { position: absolute; width: 100px; height: 50px } .p { left: 100px; top: 60px; anchor-name: --p } .q { left: 500px; top: 300px; anchor-name: --q }
.t { position: absolute; left: anchor(--p right); top: anchor(--p bottom); right: anchor(--q left); bottom: anchor(--q top) }
</style><div class=c id=c><div class="a p"></div><div class="a q"></div><div class=t id=t></div></div>`}}, "https://v.test/")
	got := eval(t, z, `['horizontal-tb', 'vertical-rl', 'vertical-lr', 'sideways-lr'].map(function (w) {
		c.style.writingMode = w; var r = t.getBoundingClientRect(), s = getComputedStyle(t);
		return [r.left, r.top, r.right, r.bottom, s.left, s.top].join(); }).join(' | ')`)
	one := "200,110,500,300,200px,110px"
	if want := one + " | " + one + " | " + one + " | " + one; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// A showing popover whose attribute changes hides as hidePopover does; a
// button's target given by a script has to be in its tree; and values
// Chrome refuses are refused.
func TestPopoverTypesAndValues(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://p.test/": `<!doctype html><button id=b>b</button><div id=p popover>p</div><div id=s><template shadowrootmode=open>y</template></div>`}}, "https://p.test/")
	got := eval(t, z, `var out = [], ev = [];
		p.addEventListener('beforetoggle', function (e) { ev.push(e.newState); });
		p.showPopover(); p.popover = 'manual'; out.push(ev.join(), p.matches(':popover-open'));
		p.showPopover(); p.popover = undefined; out.push(ev.join(), p.hasAttribute('popover'));
		var d = document.createElement('div'); b.popoverTargetElement = d; out.push(b.popoverTargetElement); document.body.append(d); out.push(b.popoverTargetElement === d);
		var set = function (k, v) { b.style.cssText = ''; b.style.setProperty(k, v); return b.style.getPropertyValue(k); };
		out.push(set('appearance', 'bogus'), set('appearance', 'textfield'), set('grid-area', '1 / span'), set('grid-row-start', 'span 2 a'), set('grid-row-start', '0'));
		out.push(set('font', '12px/1.5 inherit'), set('font', 'normal bold italic 12px/1.5 Ab, serif'), set('font-family', 'default'), set('-ms-appearance', 'none'));
		var w = document.createElement('div'); w.setHTMLUnsafe('<div><template shadowrootmode=open>x</template></div>');
		var h = w.firstChild, r = h.shadowRoot; out.push(r === h.attachShadow({mode: 'open'}), r.childNodes.length);
		out.push(s.shadowRoot === s.attachShadow({mode: 'open'}));
		try { h.attachShadow({mode: 'open'}); } catch (e) { out.push(e.name); }
		out.join('\n')`)
	want := `open,closed
false
open,closed,open,closed
false

true

textfield

span 2 a


italic bold 12px / 1.5 Ab, serif


true
0
true
NotSupportedError`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
