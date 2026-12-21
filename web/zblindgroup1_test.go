package web

import "testing"

// APIs the blind feature test found missing, with what Chrome gives:
// document.all ([[IsHTMLDDA]]), AbortSignal.any, checkVisibility,
// getHTML and declarative shadow roots, popovers.
func TestBlindGroup1(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://b.test/": `<!doctype html>
<div id=x></div><form name=f></form>
<div id=dsd><template shadowrootmode=open shadowrootserializable><span>s</span></template></div>
<a id=nohost><template shadowrootmode=open><i></i></template></a>
<details id=dt><summary>s</summary><div>c</div></details>
<div id=m></div>`}}, "https://b.test/")
	cases := []struct{ name, src, want string }{
		{"document.all", `var a = document.all; [typeof a, a == null, a === undefined, !a, a.length > 3, a.x.id, a('x').id, a.f.tagName,
			Object.prototype.toString.call(a), (function () { try { new document.all(); return 'made'; } catch (e) { return e.name; } })()].join()`,
			"undefined,true,false,true,true,x,x,FORM,[object HTMLAllCollection],TypeError"},
		{"AbortSignal.any", `var a = new AbortController(), b = new AbortController(), s = AbortSignal.any([a.signal, b.signal]), n = 0;
			s.onabort = function () { n++; }; b.abort('why'); var t = AbortSignal.any([s]); [s.aborted, s.reason, n, a.signal.aborted, t.aborted].join()`,
			"true,why,1,false,true"},
		{"checkVisibility", `var m = document.getElementById('m'); m.innerHTML = '<div style="display:none"><i></i></div><div style="visibility:hidden"></div><div style="opacity:0"></div><div>v</div>';
			var c = m.children; [c[0].firstChild.checkVisibility(), c[1].checkVisibility(), c[1].checkVisibility({visibilityProperty: true}),
			c[2].checkVisibility({opacityProperty: true}), c[3].checkVisibility(), document.getElementById('dt').lastChild.checkVisibility(),
			document.createElement('p').checkVisibility()].join()`,
			"false,true,false,false,true,false,false"},
		{"getHTML", `var h = document.createElement('div'); h.innerHTML = '<p>x</p>'; h.attachShadow({mode: 'open', serializable: true}).innerHTML = '<b>s</b>';
			var h2 = document.createElement('div'); h2.attachShadow({mode: 'open', clonable: true}).innerHTML = '<i></i>'; h.append(h2);
			[h.getHTML({serializableShadowRoots: true}), h.getHTML(), h.getHTML({shadowRoots: [h2.shadowRoot]}), h2.cloneNode().shadowRoot.innerHTML].join(' | ')`,
			`<template shadowrootmode="open" shadowrootserializable=""><b>s</b></template><p>x</p><div></div> | <p>x</p><div></div> | <p>x</p><div><template shadowrootmode="open" shadowrootclonable=""><i></i></template></div> | <i></i>`},
		{"declarative", `var d = document.getElementById('dsd'), m = document.getElementById('m');
			m.setHTMLUnsafe('<div><template shadowrootmode="open" shadowrootclonable><i>x</i></template>l</div><b><template shadowrootmode="open"></template></b>');
			var doc = Document.parseHTMLUnsafe('<div id=h><template shadowrootmode="closed"><i></i></template></div>');
			[d.shadowRoot.serializable, d.shadowRoot.innerHTML, document.getElementById('nohost').shadowRoot, m.firstChild.shadowRoot.clonable,
			m.firstChild.innerHTML, m.lastChild.shadowRoot, m.lastChild.children.length, doc.getElementById('h').childNodes.length,
			(function () { var e = document.createElement('div'); e.setAttribute('title', 'a<b>'); return e.outerHTML; })()].join()`,
			`true,<span>s</span>,,true,l,,1,0,<div title="a&lt;b&gt;"></div>`},
		{"popover", `var m = document.getElementById('m'); m.innerHTML = '<div popover id=p1>a<div popover id=p2>b</div></div><div popover>c</div><button popovertarget=p1>t</button>';
			var p1 = m.children[0], p2 = p1.lastChild, p3 = m.children[1], btn = m.children[2], log = [];
			p1.addEventListener('beforetoggle', function (e) { log.push(e.oldState + '>' + e.newState); });
			p1.showPopover(); p2.showPopover(); var r = [p1.popover, p1.matches(':popover-open'), p2.matches(':popover-open'), getComputedStyle(p1).position];
			p3.showPopover(); r.push(p1.matches(':popover-open'), p2.matches(':popover-open'), log.join('|'));
			p3.hidePopover(); btn.click(); r.push(p1.matches(':popover-open'), btn.popoverTargetElement === p1, btn.popoverTargetAction);
			btn.click(); r.push(p1.matches(':popover-open'), p1.togglePopover(true));
			p1.remove(); r.push(p1.matches(':popover-open'), getComputedStyle(p3).display);
			try { document.createElement('div').showPopover(); } catch (e) { r.push(e.name); }
			r.join()`,
			"auto,true,true,fixed,false,false,closed>open|open>closed,true,true,toggle,false,true,false,none,NotSupportedError"},
	}
	for _, c := range cases {
		if got := eval(t, z, c.src); got != c.want {
			t.Errorf("%s:\ngot  %s\nwant %s", c.name, got, c.want)
		}
	}
}
