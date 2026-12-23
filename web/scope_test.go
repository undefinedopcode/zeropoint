package web

import "testing"

// @property, @scope, @layer, @starting-style and revert-rule, and a
// style with an @import put in by a script. (Chrome's answers.)
func TestScopeAndProperty(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{
		"https://e.com/": `<!doctype html><style id=main>
@property --len { syntax: "<length>"; inherits: false; initial-value: 3px }
@property --bad { syntax: "<length>"; inherits: false }
@layer low, high;
@layer high { #l { width: 10px } }
@layer low { #l { width: 20px } }
@scope (.card) to (.slot) { p { height: 5px } :scope { height: 50px } }
@scope (.outer) { p { width: 1px } } @scope (.inner) { p { width: 2px } }
#t { --len: calc(1em + 2px); font-size: 10px; width: var(--len) }
#s { transition: height 100s steps(2, start); height: 40px } @starting-style { #s { height: 20px } }
#r { color: red } #r { color: blue; color: revert-rule }
</style>
<div id=l>l</div><div class=card id=card><p id=p1>1</p><div class=slot><p id=p2>2</p></div></div>
<div class=inner><div class=outer><div class=inner><p id=p3>3</p></div></div></div>
<div id=t><i id=u>4</i></div><div id=s>5</div><div id=r>6</div><script>
var g = function (n, p) { return getComputedStyle(document.getElementById(n)).getPropertyValue(p); };
var out = [g('l', 'width'), g('p1', 'height'), g('p2', 'height') === '5px', g('card', 'height'), g('p3', 'width'),
  g('t', '--len'), g('t', 'width'), g('u', '--len'), g('t', '--bad') + '.', g('r', 'color')];
try { CSS.registerProperty({ name: '--n', syntax: '<number>', inherits: true, initialValue: 'x' }); } catch (e) { out.push(e.name); }
CSS.registerProperty({ name: '--n', syntax: '<number>', inherits: true, initialValue: '7' }); out.push(g('u', '--n'));
var r = main.sheet.cssRules; out.push(r[0].constructor.name, r[0].syntax, r[5].constructor.name, r[5].start, r[5].end);
var end = '', st = document.createElement('style'); st.textContent = '@import "imp.css";';
st.onload = function () { out.push(g('l', 'height')); end = out.join('|'); }; document.head.append(st);
</script>
`,
		"https://e.com/imp.css": "#l { height: 33px }",
	}}, "https://e.com/")
	want := `10px|5px|false|50px|2px|12px|12px|3px|.|rgb(255, 0, 0)|SyntaxError|7|CSSPropertyRule|<length>|CSSScopeRule|.outer||33px`
	if got := till(t, z, "end"); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
