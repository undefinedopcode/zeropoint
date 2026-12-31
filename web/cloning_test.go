package web

import (
	"net/http"
	"testing"
)

// What messages carry to a worker and back, and what's gone from here once
// it has, as Chrome has it.
func TestCloning(t *testing.T) {
	z := scripted(t, &site{
		pages: map[string]string{
			"https://e.com/": `<!doctype html><title>x</title>`,
			"https://e.com/w.js": `onmessage = e => { var d = e.data, m = d.m;
				if (m) d.sum = new WebAssembly.Instance(m).exports.f() + " " + (m instanceof WebAssembly.Module);
				postMessage(d, d.buf ? [d.buf] : d.bmp ? [d.bmp] : d.vf ? [d.vf] : []); };`,
		},
		heads: map[string]http.Header{"https://e.com/w.js": {"Content-Type": {"text/javascript"}}},
	}, "https://e.com/")
	z.EvalScript(`var out = "", w = new Worker("w.js");
var via = (d, t) => new Promise(y => { w.onmessage = e => y(e.data); w.postMessage(d, t || []); });
var log = (n, f) => { try { out += n + "=" + f() + "\n"; } catch (e) { out += n + "=" + e.name + ": " + e.message + "\n"; } };
(async () => {
	var buf = new ArrayBuffer(8, { maxByteLength: 64 }), d = await via({ buf, u: new Uint8Array(buf, 2) }, [buf]);
	d.buf.resize(16);
	log("buffer", () => [buf.detached, d.buf.maxByteLength, d.u.length, d.u.buffer === d.buf]);
	var c = document.createElement("canvas"); c.width = 3; c.height = 2;
	var bmp = await createImageBitmap(c); d = await via({ bmp }, [bmp]);
	log("bitmap", () => [bmp.width, d.bmp instanceof ImageBitmap, d.bmp.width, d.bmp.height]);
	log("again", () => structuredClone(1, { transfer: [bmp] }));
	c.getContext("2d").fillRect(0, 0, 3, 2);
	var vf = new VideoFrame(c, { timestamp: 7 }); d = await via({ vf }, [vf]);
	log("frame", () => [vf.codedWidth, d.vf instanceof VideoFrame, d.vf.codedWidth, d.vf.timestamp]);
	log("closed", () => structuredClone(vf));
	d = await via({ m: new WebAssembly.Module(new Uint8Array([0,97,115,109,1,0,0,0,1,5,1,96,0,1,127,3,2,1,0,7,5,1,1,102,0,0,10,6,1,4,0,65,42,11])) });
	log("module", () => d.sum);
	var x = new ArrayBuffer(1), err = new Error("hi");
	log("midway", () => structuredClone({ get a() { structuredClone(x, { transfer: [x] }); } }, { transfer: [x] }));
	x = new ArrayBuffer(1);
	log("throws", () => structuredClone({ get a() { throw err; } }, { transfer: [x] }));
	log("kept", () => x.detached);
	log("twice", () => structuredClone(1, { transfer: [x, x] }));
	log("sheet", () => structuredClone(new CSSStyleSheet()));
	log("plain", () => structuredClone(new (class A { a = 1 })()).a);
	var dt = new DataTransfer(); dt.items.add(new File(["ab"], "f")); 
	log("files", () => { var l = structuredClone(dt.files); return [l instanceof FileList, l.length, l[0].name]; });
	out += "over";
})().catch(e => out += e + "over");`)
	till(t, z, `out.endsWith("over") ? "x" : ""`)
	const of = "DataCloneError: Failed to execute 'structuredClone' on 'Window': "
	const want = `buffer=true,64,14,true
bitmap=0,true,3,2
again=` + of + `ImageBitmap at index 0 is already detached.
frame=0,true,3,7
closed=` + of + `A VideoFrame could not be cloned because it was closed.
module=42 true
midway=` + of + `ArrayBuffer at index 0 is already detached.
throws=Error: hi
kept=false
twice=` + of + `ArrayBuffer at index 1 is a duplicate of an earlier ArrayBuffer.
sheet=` + of + `CSSStyleSheet object could not be cloned.
plain=1
files=true,1,f
over`
	if got := eval(t, z, "out"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
