package web

import (
	"testing"
	"time"
)

// waitDone waits for window.done, and gives it.
func waitDone(t *testing.T, z *Zero) string {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); {
		if s := eval(t, z, "String(window.done)"); s != "undefined" {
			return s
		}
		z.Settle(testText, 400, 300, 20*time.Millisecond)
	}
	t.Fatal("never done")
	return ""
}

// TestStreamHTML writes markup into elements in pieces, as Chrome 159 does.
func TestStreamHTML(t *testing.T) {
	z := scripted(t, onePage(`<body><div id=h></div><script>
		window.log = [];
		async function run(name, opts, bits, before) {
			h.innerHTML = '<p id=d><b>old</b></p>';
			let d = h.firstChild;
			if (before) before(d);
			try {
				const w = d[name](opts).getWriter();
				for (const b of bits) { if (typeof b === "function") b(d); else await w.write(b); }
				await w.close();
			} catch (e) { log.push(e.name); }
			return h.innerHTML;
		}
		(async () => {
			const out = {}, two = ['<i>a', 'b</i>&am', 'p;<u', '>c'];
			for (const n of ['streamHTML', 'streamAppendHTML', 'streamPrependHTML', 'streamBeforeHTML', 'streamAfterHTML', 'streamReplaceWithHTML'])
				out[n] = await run(n, undefined, two);
			out.scripts = await run('streamHTMLUnsafe', {runScripts: true}, ['<script>window.ran = 1</scr', 'ipt>x']) + window.ran;
			out.noScripts = await run('streamHTMLUnsafe', undefined, ['<script>window.not = 1<\/script>x']) + window.not;
			out.safe = await run('streamHTML', undefined, ['<script>1<\/script><p onclick=x>y']);
			out.sanitizer = await run('streamHTML', {sanitizer: {removeElements: ['i']}}, ['<i>a</i><u>b</u>']);
			out.lost = await run('streamPrependHTML', undefined, ['a', d => d.querySelector('b').remove(), '<i>b</i>']) + log.splice(0);
			out.bad = await run('streamHTML', {sanitizer: {elements: [], removeElements: []}}, ['a']) + log.splice(0);
			window.done = JSON.stringify(out);
		})();
	</script>`), "https://e.com/")
	want := `{"streamHTML":"<p id=\"d\"><i>ab</i>&amp;<u>c</u></p>",` +
		`"streamAppendHTML":"<p id=\"d\"><b>old</b><i>ab</i>&amp;<u>c</u></p>",` +
		`"streamPrependHTML":"<p id=\"d\"><i>ab</i>&amp;<u>c</u><b>old</b></p>",` +
		`"streamBeforeHTML":"<i>ab</i>&amp;<u>c</u><p id=\"d\"><b>old</b></p>",` +
		`"streamAfterHTML":"<p id=\"d\"><b>old</b></p><i>ab</i>&amp;<u>c</u>",` +
		`"streamReplaceWithHTML":"<i>ab</i>&amp;<u>c</u>",` +
		`"scripts":"<p id=\"d\"><script>window.ran = 1</script>x</p>1",` +
		`"noScripts":"<p id=\"d\"><script>window.not = 1</script>x</p>undefined",` +
		`"safe":"<p id=\"d\"><p>y</p></p>",` +
		`"sanitizer":"<p id=\"d\"><u>b</u></p>",` +
		`"lost":"<p id=\"d\">a</p>HierarchyRequestError",` +
		`"bad":"<p id=\"d\"><b>old</b></p>TypeError"}`
	if got := waitDone(t, z); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// TestStreamHTMLWaits: what's written after a script fetched from elsewhere
// waits for it to run, and closing does (writing doesn't). Half a
// reference is dropped from a stream that's given up on.
func TestStreamHTMLWaits(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/a.js": `window.seen = d.innerHTML`,
		"https://e.com/": `<body><div id=d></div><div id=a></div><script>(async () => {
			const w = d.streamHTMLUnsafe({runScripts: true}).getWriter();
			await w.write('<script src=a.js><\/script><i>after</i>');
			let s = window.seen + '|' + d.lastChild.localName + '|';
			await w.close();
			s += window.seen + '|' + d.lastChild.localName;
			const q = a.streamHTML().getWriter();
			await q.write('<b>x</b>y&am');
			await q.abort();
			window.done = s + '|' + a.innerHTML;
		})()</script>`}}, "https://e.com/")
	if got, want := waitDone(t, z), `undefined|script|<script src="a.js"></script>|i|<b>x</b>y`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// TestTrustedParserOptions: where a page asks for trusted types, markup
// parsed as scripts say needs a policy's word, or the default one's.
func TestTrustedParserOptions(t *testing.T) {
	z := scripted(t, onePage(`<meta http-equiv="Content-Security-Policy" content="require-trusted-types-for 'script'"><body><div id=d></div><script>
		const T = f => { try { return f() } catch (e) { return e.message.replace(/^Failed to execute /, '') } }, r = [];
		const p = trustedTypes.createPolicy('p', {createHTML: s => s, createParserOptions: o => o});
		r.push(T(() => d.streamHTMLUnsafe() + ''));
		r.push(T(() => d.setHTMLUnsafe(p.createHTML('<b>x'), {runScripts: true})));
		d.setHTMLUnsafe('<b>x</b><i>y</i>', p.createParserOptions({sanitizer: {removeElements: ['b']}}));
		r.push(d.innerHTML, String(p.createParserOptions()));
		const seen = [];
		let give = () => ({sanitizer: {removeElements: ['u']}});
		trustedTypes.createPolicy('default', {createParserOptions: (o, kind, sink) => { seen.push(kind + ' ' + sink + ' ' + o.runScripts); return give(o) }});
		d.innerHTML = '<u>x</u>y';
		r.push(d.innerHTML);
		d.append('t'); d.lastChild.beforeHTMLUnsafe('<u>x</u><s>z</s>');
		r.push(d.innerHTML);
		give = () => null;
		r.push(T(() => d.setHTMLUnsafe('x')));
		r.push(seen.join());
		window.done = r.join('\n');
	</script>`), "https://e.com/")
	want := `'streamHTMLUnsafe' on 'Element': This document requires 'TrustedHTMLParserOptions' assignment.
'setHTMLUnsafe' on 'Element': This document requires 'TrustedHTMLParserOptions' assignment.
<i>y</i>
[object TrustedHTMLParserOptions]
y
y<s>z</s>t
'setHTMLUnsafe' on 'Element': The TrustedHTMLParserOptions parser options transform failed and the 'default' policy failed to execute.
TrustedHTMLParserOptions Element innerHTML false,TrustedHTMLParserOptions Node beforeHTMLUnsafe false,TrustedHTMLParserOptions Element setHTMLUnsafe false`
	if got := waitDone(t, z); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
