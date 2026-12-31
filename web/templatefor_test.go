package web

import "testing"

// TestTemplateFor: <template for> as Chrome 159 has it (its answers).
func TestTemplateFor(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><head><?marker name="h"></head><body>
<p id=live>0<?start name="a">old<i>er</i><?end>9</p><template for="a">x<script>var seen = live.textContent;</script><b>y</b></template>
<template for="h"><meta id=late></template><div id=box></div>`), "https://e.com/")
	eq := func(js, want string) {
		t.Helper()
		if got := eval(t, z, js); got != want {
			t.Errorf("%s\n got %s\nwant %s", js, got, want)
		}
	}
	eq(`seen + " " + live.innerHTML.replace(/<script.*script>/, "") + " " + late.parentNode.nodeName + " " + document.querySelectorAll("template").length`,
		`0xvar seen = live.textContent;9 0x<b>y</b>9 HEAD 0`)
	z.EvalScript(`function put(h) { var d = document.createElement("div"); d.innerHTML = h; return d.innerHTML; }`)
	for _, c := range [][2]string{
		{`<p><?start name="a">old<?end></p><template for="a">x<template for="a">y</template>z</template>`, `<p>yz</p>`},
		{`<p><?marker name="a"></p><template for="a">x<template for="a">y</template>z</template>`, `<p>xyz</p>`},
		{`<template><?marker name="a"></template><template for="a">x</template>`, `<template><?marker name="a"?></template><template for="a">x</template>`},
		{`<p><?marker name="a"></p><div><template for="a">x</template></div>`, `<p><?marker name="a"?></p><div><template for="a">x</template></div>`},
		{`<p><?start name="a">1<?marker name="q">2<?start>3<?end>4<?end>5</p><template for="a">x</template>`, `<p>x5</p>`},
		{`<p><?marker name="a"></p><template for="a"><table>t<tr><td>1</table></template>`, `<p>t<table><tbody><tr><td>1</td></tr></tbody></table></p>`},
		{`<p><?marker name="a" junk></p><template for="a">x</template>`, `<p><?marker name="a" junk?></p><template for="a">x</template>`},
		{`<p><?marker name="a"></p><template for="a" shadowrootmode="open">x</template>`, `<p>x</p>`},
		{`<svg><foreignObject><template><tr><td>q</td></tr></template></foreignObject></svg><i>after</i>`, `<svg><foreignObject><template><tr><td>q</td></tr></template></foreignObject></svg><i>after</i>`},
	} {
		eq(`put(`+"`"+c[0]+"`"+`)`, c[1])
	}
	// What's there is left alone by markup put in, but not by what's streamed.
	eq(`box.innerHTML = '<p>0<?start name="s">old<?end>9</p>'; box.insertAdjacentHTML("beforeend", '<template for="s">n</template>');
		var was = box.innerHTML; box.lastChild.remove(); was`, `<p>0<?start name="s"?>old<?end ?>9</p><template for="s">n</template>`)
	z.EvalScript(`var said = ""; (async function () {
		var w = box.streamAppendHTMLUnsafe().getWriter(), log = [];
		await w.write('<template for="s">x'); log.push(box.innerHTML);
		var p = document.createTreeWalker(box, NodeFilter.SHOW_PROCESSING_INSTRUCTION); p.nextNode(); document.body.append(p.nextNode());
		await w.write("<i>y</i>"); log.push(box.innerHTML);
		await w.write("</template>"); log.push(box.innerHTML, document.body.lastChild.nodeType);
		await w.close(); said = log.join(" / ");
	})()`)
	if got := till(t, z, `said`); got != `<p>0<?start name="s"?>x<?end ?>9</p> / <p>0<?start name="s"?>x9<i>y</i></p> / <p>0x9<i>y</i></p> / 1` {
		t.Error(got)
	}
	eq(`var pi = document.createProcessingInstruction("m", 'a = "1&lt;2" b="3" ><c'); pi.getAttributeNames() + " " + pi.getAttribute("a")`, `a,b 1<2`)
	eq(`var tp = document.createElement("template"); tp.htmlFor = "q"; tp.outerHTML`, `<template for="q"></template>`)
}
