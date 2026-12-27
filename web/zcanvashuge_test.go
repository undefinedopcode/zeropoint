package web

import "testing"

// A canvas or bitmap too large to have has no pixels; the page goes on.
func TestHugeCanvas(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><title>x</title><canvas id=c width=100000000 height=100000000></canvas><script>
		var out = [], x = c.getContext("2d"); x.fillRect(0, 0, 9, 9); x.strokeText("a", 5, 5);
		out.push(c.width, c.toDataURL());
		var small = document.createElement("canvas"), y = small.getContext("2d");
		try { y.drawImage(c, 0, 0); out.push("drawn") } catch (e) { out.push(e.name) }
		small.width = 1e9; y.fillRect(0, 0, 5, 5); small.width = 20; y.fillRect(0, 0, 5, 5);
		out.push(y.getImageData(1, 1, 1, 1).data[3]);
		var bad = p => p.then(b => b.width, e => e.name);
		Promise.all([bad(createImageBitmap(c)), bad(createImageBitmap(small, 0, 0, 1e8, 1e8)), bad(createImageBitmap(small, 0, 0, 1e300, 1)),
			bad(createImageBitmap(small, {resizeWidth: 30000, resizeHeight: 30000})), bad(createImageBitmap(small))])
			.then(r => { document.title = out.concat(r).join() });
	</script>`), "https://e.com/")
	if s := z.Status().Title; s != "100000000,data:,,InvalidStateError,255,InvalidStateError,InvalidStateError,InvalidStateError,InvalidStateError,20" {
		t.Errorf("got %q", s)
	}
}
