package web

import "testing"

// A NodeIterator's reference moves off a node being removed (the DOM's
// pre-removing steps): Google's streamed-fragment renderer walks a
// document it's writing with one, moving each element out as it goes,
// which looped forever when the reference stayed on the moved node. A
// script's document reads "complete" unless it's open for writing.
func TestNodeIteratorRemoval(t *testing.T) {
	z := scripted(t, &site{pages: map[string]string{"https://i.test/": `<!doctype html><div id=host></div>`}}, "https://i.test/")
	got := eval(t, z, `var out = [];
var d = document.implementation.createHTMLDocument(''); out.push(d.readyState); d.open(); out.push(d.readyState);
var it = document.createNodeIterator(d, 133), seen = [], host = document.getElementById('host'), guard = 0;
function pump() { var n; while ((n = it.nextNode()) && guard++ < 100) { seen.push(n.nodeType === 1 ? n.tagName : '#' + n.data); if (n.tagName === 'SPAN') { it.previousNode(); host.appendChild(n); } } }
d.write('<span>1</span>'); pump(); d.write('<span>2</span><i>x'); pump(); d.write('</i><span>3</span>'); pump(); d.close(); pump();
out.push(d.readyState, seen.join(','), host.innerHTML);
var r = document.createElement('div'); r.innerHTML = '<a></a><b></b><c></c>';
var i2 = document.createNodeIterator(r, 1); i2.nextNode(); i2.nextNode(); r.removeChild(r.children[1]);
out.push(i2.referenceNode.nodeName + ' ' + i2.pointerBeforeReferenceNode + ' ' + i2.nextNode().nodeName);
var i3 = document.createNodeIterator(r, 1); i3.nextNode(); i3.nextNode(); i3.previousNode(); r.removeChild(r.firstChild);
out.push(i3.referenceNode.nodeName + ' ' + i3.pointerBeforeReferenceNode);
out.join(' | ')`)
	want := `complete | loading | complete | HTML,HEAD,BODY,SPAN,SPAN,I,#x,SPAN | <span>1</span><span>2</span><span>3</span> | A false C | C true`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
