package web

import "testing"

// Scripts from markup parsed as a fragment (innerHTML, a template's,
// setHTMLUnsafe) or for a windowless document (DOMParser) never run, even
// moved into the document later; createContextualFragment's and
// document.write's do. Google's async loader parses a reply this way
// and runs copies of its scripts itself: its originals running as well
// left the search sidebar empty.
func TestScriptsAlreadyStarted(t *testing.T) {
	z := NewZero(ZeroOptions{Fetcher: pages(map[string]string{
		"https://e.com/": `<!doctype html><body><script>
var S = function (s) { return '<div>x</div><script>window.' + s + '=(window.' + s + '||0)+1</' + 'script>'; };
var h = document.createElement('div'); document.body.appendChild(h); var r = document.createRange(); r.selectNodeContents(h); h.appendChild(r.createContextualFragment(S('c1')));
var d = document.createElement('div'); d.innerHTML = S('c2'); document.body.appendChild(d);
var tp = document.createElement('template'); tp.innerHTML = S('c3'); document.body.appendChild(tp.content.cloneNode(true));
var doc = new DOMParser().parseFromString(S('c4'), 'text/html'); document.body.appendChild(document.importNode(doc.body.lastChild, true));
doc = new DOMParser().parseFromString(S('c5'), 'text/html'); document.body.appendChild(document.adoptNode(doc.body.lastChild));
d = document.createElement('div'); document.body.appendChild(d); d.insertAdjacentHTML('beforeend', S('c6'));
d = document.createElement('div'); d.setHTMLUnsafe(S('c7')); document.body.appendChild(d);
document.write(S('c8'));
var ran = document.createElement('script'); ran.text = 'window.c9 = (window.c9 || 0) + 1'; document.body.appendChild(ran); document.body.appendChild(ran.cloneNode(true));
</script>`,
	}), Scripts: true})
	t.Cleanup(z.Close)
	z.Load("https://e.com/")
	if !z.WaitLoaded(2e9) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, 2e9)
	if got := eval(t, z, `['c1','c2','c3','c4','c5','c6','c7','c8','c9'].map(function (k) { return k + ':' + (window[k] || 0); }).join(' ')`); got != "c1:1 c2:0 c3:0 c4:0 c5:0 c6:0 c7:0 c8:1 c9:1" {
		t.Errorf("ran: %s", got)
	}
}
