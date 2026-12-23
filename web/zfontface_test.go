package web

import (
	"strings"
	"testing"
	"time"

	"github.com/undefinedopcode/zeropoint/internal/text"
)

// fontPage is a page with fonts to load.
func fontPage(t *testing.T, html string) *Zero {
	return scripted(t, &site{pages: map[string]string{"https://e.com/": "<!doctype html>" + html,
		"https://e.com/roboto.woff2": fixture(t, "roboto.woff2"), "https://e.com/inter.woff2": fixture(t, "inter-vf.woff2"),
		"https://e.com/bad.woff2": "no font"}}, "https://e.com/")
}

// till waits for the page's js to give something.
func till(t *testing.T, z *Zero, js string) string {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		z.Settle(testText, 800, 600, 50*time.Millisecond)
		if got := eval(t, z, js); got != "" {
			return got
		}
	}
	t.Fatalf("%s: nothing came", js)
	return ""
}

// document.fonts lists the sheets' faces and those scripts add, says when
// they load, and is ready once the page has those it takes. (As Chrome
// has it.)
func TestFontFaceSet(t *testing.T) {
	z := fontPage(t, `<style>@font-face { font-family: A; src: url(roboto.woff2) }
@font-face { font-family: B; src: url(bad.woff2); font-weight: bold; unicode-range: U+41-5a }
@font-face { font-family: C; src: url(roboto.woff2) }
#x { font: 20px A }</style><p id=x>text</p><p style="font: bold 20px B">Text</p><script>
var log = [], f = document.fonts, end = '';
['loading', 'loadingdone', 'loadingerror'].forEach(function (t) { f.addEventListener(t, function (e) { log.push(t + e.fontfaces.length + f.status); }); });
var r0 = f.ready;
log.push(f.size, String(f), [].concat(...[...f].map(function (x) { return [x.family, x.weight, x.unicodeRange]; })).join(' '));
log.push(f.check('12px nope'), f.check('12px B'), f.check('bold 12px B', 'abc'), f.check('bold 12px B', 'ABC'), f.delete([...f][0]), f.size);
r0.then(function (v) { log.push('ready', v === f, f.status, [...f].map(function (x) { return x.status; }).join(' '), f.check('12px A'), r0 === f.ready); end = 'end'; });</script>`)
	till(t, z, "end")
	want := "3|[object FontFaceSet]|A normal U+0-10FFFF B bold U+41-5A C normal U+0-10FFFF|" +
		"true|true|true|false|false|3|loading0loading|loadingdone1loaded|loadingerror1loaded|ready|true|loaded|loaded error unloaded|true|true"
	if got := eval(t, z, `log.join('|')`); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	// Text put in later loads the font it takes; so does a sheet put in.
	eval(t, z, `end = ''; var w0, n = document.createElement('span'); n.textContent = 'later'; n.style.fontFamily = 'C'; document.body.append(n); w0 = n.offsetWidth;
var s = document.createElement('style'); s.textContent = '@font-face { font-family: D; src: url(inter.woff2) }'; document.head.append(s);
var m = document.createElement('span'); m.textContent = 'later'; m.style.fontFamily = 'D'; document.body.append(m); var v0 = m.offsetWidth;
f.ready.then(function () { end = [f.size, r0 === f.ready, n.offsetWidth !== w0, m.offsetWidth !== v0, f.check('9px C'), f.check('9px D')].join(); }); 0`)
	if got := till(t, z, "end"); got != "4,false,true,true,true,true" {
		t.Errorf("later: %s", got)
	}
	if got := eval(t, z, `var d = [...f][3]; s.remove(); [f.size, f.has(d), m.offsetWidth === v0].join()`); got != "3,false,true" {
		t.Errorf("the sheet gone: %s", got)
	}
}

// A FontFace a script makes draws text once it's loaded and in the set.
func TestFontFaceMade(t *testing.T) {
	z := fontPage(t, `<span id=a style="font: 40px Mine, monospace">Hello</span><script>
var end = '', w0 = a.offsetWidth, w1, f = new FontFace('Mine', 'url(roboto.woff2)', { weight: '200 800', style: 'oblique 10deg 20deg', width: '75%', unicodeRange: 'u+41-7a, U+30' });
var had = [f.family, f.weight, f.style, f.stretch, f.unicodeRange, f.status].join('|');
f.load().then(function (x) {
  var o = [x === f, f.status, a.offsetWidth === w0]; document.fonts.add(f); w1 = a.offsetWidth; o.push(w1 !== w0);
  f.family = 'Other'; o.push(a.offsetWidth === w0); f.family = 'Mine'; o.push(a.offsetWidth === w1);
  document.fonts.delete(f); o.push(a.offsetWidth === w0, document.fonts.size);
  return fetch('roboto.woff2').then(function (r) { return r.arrayBuffer(); }).then(function (b) {
    var g = new FontFace('Mine', b); o.push(g.status); document.fonts.add(g); o.push(a.offsetWidth === w1);
    end = o.join();
  });
}).catch(function (e) { end = String(e); });</script>`)
	if got := till(t, z, "end"); got != "true,loaded,true,true,true,true,true,0,loaded,true" {
		t.Errorf("got %s", got)
	}
	if got, want := eval(t, z, "had"), "Mine|200 800|oblique 10deg 20deg|75%|U+41-7A, U+30|unloaded"; got != want {
		t.Errorf("descriptors: %s, want %s", got, want)
	}
	// What isn't one is an error, given when it's loaded.
	eval(t, z, `end = ''; var errs = []; Promise.all([['Q r', 'nonsense'], ['q', 'url(x)', { weight: 'bogus' }], ['q', new ArrayBuffer(3)], ['q', 'url(bad.woff2)'], ['q', 'local(none)']].map(function (a) {
  var x = new FontFace(a[0], a[1], a[2]), was = x.status; return x.load().catch(function (e) { return x.family + ' ' + was + ' ' + x.status + ' ' + e.name + ': ' + e.message; });
})).then(function (l) { try { f.weight = 'bogus'; } catch (e) { l.push(e.name + ': ' + e.message + f.weight); }
['bogus', '12px inherit', '12px var(--x)', '12px A,'].forEach(function (s) { try { document.fonts.check(s); } catch (e) { l.push(e.name); } });
return document.fonts.load('bogus').catch(function (e) { l.push(e.message); end = l.join('\\n'); }); }); 0`)
	want := strings.Join([]string{`"Q r" error error SyntaxError: The source provided ('nonsense') could not be parsed as a value list.`,
		`q error error SyntaxError: Failed to set 'bogus' as a property value.`, `q error error SyntaxError: Invalid font data in ArrayBuffer.`,
		`q unloaded error NetworkError: A network error occurred.`, `q unloaded error NetworkError: A network error occurred.`,
		`SyntaxError: Failed to set the 'weight' property on 'FontFace': Failed to set 'bogus' as a property value.200 800`,
		"SyntaxError", "SyntaxError", "SyntaxError", "SyntaxError", "Could not resolve 'bogus' as a font."}, `\n`)
	if got := till(t, z, "end"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A DOMException goes through structured clone, and to a worker's owner.
func TestCloneDOMException(t *testing.T) {
	z := fontPage(t, `<script>var end = '', c = structuredClone({e: new DOMException('no such', 'NotFoundError')}).e;
var w = new Worker(URL.createObjectURL(new Blob(["fonts.load('bogus').catch(function (e) { postMessage(e); })"])));
w.onmessage = function (m) { var d = m.data; end = [c instanceof DOMException, c.name, c.message, c.code, d instanceof DOMException, d.name, d.message].join('|'); };</script>`)
	if got, want := till(t, z, "end"), "true|NotFoundError|no such|8|true|SyntaxError|Could not resolve 'bogus' as a font."; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// local() is an installed font, by its full name or its PostScript one
// (how pages find which fonts there are).
func TestFontFaceLocal(t *testing.T) {
	name := ""
	for _, n := range []string{"DejaVu Sans", "Arial", "Noto Sans Regular", "Helvetica"} {
		if text.LocalFont(n) != nil {
			name = n
			break
		}
	}
	if name == "" {
		t.Skip("none of the fonts looked for is installed")
	}
	z := scripted(t, onePage(`<!doctype html><body><script>
var log = [];
Promise.allSettled(["`+name+`", "No Such Font"].map(function (n) {
  return new FontFace(n, 'local("' + n + '")').load();
})).then(function (r) { log = r.map(function (x) { return x.value ? x.value.status : x.reason.name; }); });
</script>`), "https://e.com/")
	if got, want := till(t, z, "log.join()"), "loaded,NetworkError"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
