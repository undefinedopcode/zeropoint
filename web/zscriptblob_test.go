package web

import (
	"bytes"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Every byte value goes through a Blob, slice, a blob: URL a worker
// fetches, postMessage both ways, and FileReader, unchanged.
func TestBlobBytes(t *testing.T) {
	s := &site{pages: map[string]string{
		"https://e.com/": `<script>
			var log = [];
			var all = new Uint8Array(256);
			for (var i = 0; i < 256; i++) all[i] = i;
			function same(a, b) {
				a = new Uint8Array(a); b = new Uint8Array(b);
				if (a.length !== b.length) return "length " + a.length + " not " + b.length;
				for (var i = 0; i < a.length; i++) if (a[i] !== b[i]) return "byte " + i + ": " + a[i] + " not " + b[i];
				return "same";
			}
			var b = new Blob([all, "é"], {type: "Application/X-Test"});
			log.push("size " + b.size + " type " + b.type);
			b.slice(-2).text().then(function (t) { log.push("tail " + t); });
			b.slice(250, 254).arrayBuffer().then(function (a) { log.push("slice " + Array.from(new Uint8Array(a)).join(".")); });
			b.slice(0, 256).bytes().then(function (a) { log.push("bytes " + same(a, all)); });
			new Response(b.slice(0, 256)).arrayBuffer().then(function (a) { log.push("response " + same(a, all)); });
			b.slice(0, 256).stream().getReader().read().then(function (r) { log.push("stream " + same(r.value, all)); });
			var w = new Worker("w.js");
			w.onmessage = function (e) {
				if (typeof e.data === "string") { log.push(e.data); return; }
				var fr = new FileReader(), ev = [];
				["loadstart", "progress", "load", "loadend"].forEach(function (k) { fr.addEventListener(k, function (x) { ev.push(k + ":" + x.loaded + "/" + x.total); }); });
				fr.onloadend = function () { log.push("worker round trip " + same(fr.result, all) + " " + e.data.type + " events " + ev.join(" ") + " state " + fr.readyState); };
				fr.readAsArrayBuffer(e.data);
				log.push("reading " + fr.readyState);
			};
			w.postMessage({url: URL.createObjectURL(b.slice(0, 256, "x/y")), blob: new Blob([all])});
			var d = new FileReader();
			d.onload = function () { log.push("dataurl " + d.result); };
			d.readAsDataURL(new Blob([new Uint8Array([0, 255, 128])], {type: "x/y"}));
			var bs = new FileReader();
			bs.onload = function () { log.push("binary " + Array.from(bs.result, function (c) { return c.charCodeAt(0); }).join(".")); };
			bs.readAsBinaryString(new Blob([new Uint8Array([0, 255, 128])]));
			var u16 = new FileReader();
			u16.onload = function () { log.push("utf16 " + u16.result); };
			u16.readAsText(new Blob([new Uint8Array([0xff, 0xfe, 0x68, 0, 0xe9, 0])]));
			var l1 = new FileReader();
			l1.onload = function () { log.push("latin1 " + l1.result); };
			l1.readAsText(new Blob([new Uint8Array([0x63, 0x61, 0x66, 0xe9])]), "windows-1252");
			var ab = new FileReader(), abEv = [];
			["abort", "load", "loadend"].forEach(function (k) { ab.addEventListener(k, function () { abEv.push(k); }); });
			ab.readAsText(new Blob(["x"]));
			var busy = "none"; try { ab.readAsText(new Blob(["y"])); } catch (e) { busy = e.name; }
			ab.abort();
			log.push("abort " + abEv.join(",") + " " + ab.readyState + " " + ab.result + " busy " + busy);
		</script>`,
		"https://e.com/w.js": `onmessage = function (e) {
			fetch(e.data.url).then(function (r) { return r.blob(); }).then(function (b) {
				var sync = new FileReaderSync().readAsArrayBuffer(e.data.blob);
				var a = new Uint8Array(sync), ok = a.length === 256;
				for (var i = 0; i < 256; i++) if (a[i] !== i) ok = false;
				postMessage("sync " + ok + " " + (typeof FileReader));
				postMessage(b);
			});
		};`,
	}}
	z := scripted(t, s, "https://e.com/")
	waitJS(t, z, `log.some(function (l) { return l.indexOf("worker round trip") === 0; }) && log.length >= 14`)
	got := eval(t, z, `log.join("\n")`)
	for _, w := range []string{
		"size 258 type application/x-test",
		"tail é",
		"slice 250.251.252.253",
		"bytes same", "response same", "stream same",
		"reading 1",
		"worker round trip same x/y events loadstart:0/256 progress:256/256 load:256/256 loadend:256/256 state 2",
		"sync true function",
		"dataurl data:x/y;base64,AP+A",
		"binary 0.255.128",
		"utf16 hé",
		"latin1 café",
		"abort abort,loadend 2 null busy InvalidStateError",
	} {
		if !strings.Contains(got, w) {
			t.Errorf("no %q in\n%s", w, got)
		}
	}
	if v := eval(t, z, `typeof FileReaderSync`); v != "undefined" {
		t.Errorf("a window has FileReaderSync: %s", v)
	}
}

// A FormData's file goes up as its bytes; XHR's and fetch's blobs are
// the response's bytes.
func TestBlobUploadAndDownload(t *testing.T) {
	var got []byte
	var ctype string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			io.WriteString(w, `<!doctype html><title>b</title>`)
		case "/up":
			got, _ = io.ReadAll(r.Body)
			ctype = r.Header.Get("Content-Type")
			io.WriteString(w, "ok")
		case "/bin":
			w.Header().Set("Content-Type", "application/octet-stream")
			b := make([]byte, 256)
			for i := range b {
				b[i] = byte(i)
			}
			w.Write(b)
		}
	}))
	defer srv.Close()
	z := NewZero(ZeroOptions{Fetcher: &NetFetcher{}, Scripts: true})
	z.Load(srv.URL + "/")
	if !z.WaitLoaded(5e9) {
		t.Fatal("not loaded")
	}
	z.Settle(testText, 800, 600, 1e9)
	t.Cleanup(z.closeScripts)
	eval(t, z, `var log = [];
		var all = new Uint8Array(256); for (var i = 0; i < 256; i++) all[i] = i;
		var f = new FormData();
		f.append("name", "line1\nline2");
		f.append("file", new Blob([all], {type: "x/bin"}), "all.bin");
		fetch("/up", {method: "POST", body: f}).then(function (r) { return r.text(); }).then(function (t) { log.push("up " + t); });
		fetch("/bin").then(function (r) { return r.blob(); }).then(function (b) { return b.arrayBuffer(); }).then(function (a) {
			var u = new Uint8Array(a), ok = u.length === 256; for (var i = 0; i < 256; i++) if (u[i] !== i) ok = false; log.push("fetch blob " + ok); });
		var x = new XMLHttpRequest(); x.open("GET", "/bin"); x.responseType = "blob";
		x.onload = function () { x.response.arrayBuffer().then(function (a) {
			var u = new Uint8Array(a), ok = u.length === 256; for (var i = 0; i < 256; i++) if (u[i] !== i) ok = false; log.push("xhr blob " + ok + " " + x.response.type); }); };
		x.send();`)
	waitJS(t, z, `log.length >= 3`)
	if v := eval(t, z, `log.sort().join(",")`); v != "fetch blob true,up ok,xhr blob true application/octet-stream" {
		t.Errorf("got %s", v)
	}
	_, params, err := mime.ParseMediaType(ctype)
	if err != nil {
		t.Fatalf("content type %q: %v", ctype, err)
	}
	mr := multipart.NewReader(bytes.NewReader(got), params["boundary"])
	form, err := mr.ReadForm(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	if v := form.Value["name"]; len(v) != 1 || v[0] != "line1\r\nline2" {
		t.Errorf("name: %q", v)
	}
	fh := form.File["file"]
	if len(fh) != 1 || fh[0].Filename != "all.bin" || fh[0].Header.Get("Content-Type") != "x/bin" {
		t.Fatalf("file: %+v", fh)
	}
	fr, _ := fh[0].Open()
	data, _ := io.ReadAll(fr)
	for i, b := range data {
		if int(b) != i {
			t.Fatalf("uploaded byte %d is %d (%d bytes)", i, b, len(data))
		}
	}
	if len(data) != 256 {
		t.Errorf("uploaded %d bytes", len(data))
	}
}

// Blobs and files made and read, as Chrome 159 does.
func TestBlobRules(t *testing.T) {
	z := scripted(t, onePage(`<script>
var b = new Blob(["abcdef"]), R = {};
function T(f) { try { return f() } catch (e) { return e.name + ": " + e.message } }
function read(bytes, enc) { return new Promise(k => { var f = new FileReader(); f.onload = () => k(f.result); enc ? f.readAsText(new Blob([new Uint8Array(bytes)]), enc) : f.readAsText(new Blob([new Uint8Array(bytes)])) }) }
var gone = new ArrayBuffer(4), view = new Uint8Array(gone); structuredClone(gone, { transfer: [gone] });
(async () => {
	R.native = JSON.stringify(await new Blob(["\r\n\r", new Blob(["\r"]), "\n"], { endings: "native" }).text());
	R.plain = JSON.stringify(await new Blob(["\r\n\r"]).text());
	R.sjis = await read([0x83, 0x65], "shift_jis");
	R.latin = await read([0x80, 0xe9], "latin1");
	R.badlabel = await read([0xc3, 0xa9], "nonsense");
	R.bom = await read([0xfe, 0xff, 0, 65], "utf-8");
	var fd = new FormData(); fd.append("a\nb", "x"); fd.append("f", new File(["q"], "n\na"));
	R.form = JSON.stringify((await new Response(fd).text()).match(/name="[^"]*"/g));
	R.done = 1;
})();
var f = new FileReader(), ev = []; ["abort", "loadend"].forEach(n => f["on" + n] = e => ev.push(n + e.lengthComputable)); f.readAsText(b); f.abort();
R.abort = [f.readyState, f.result, f.error.name, f.error.message, ev].join();
</script>`), "https://e.com/")
	waitEval(t, z, `R.done ? "1" : ""`)
	for src, want := range map[string]string{
		`R.native`:   `"\n\n\r\n"`,
		`R.plain`:    `"\r\n\r"`,
		`R.sjis`:     "テ",
		`R.latin`:    "€é",
		`R.badlabel`: "é",
		`R.bom`:      "A",
		`R.form`:     `["name=\"a%0D%0Ab\"","name=\"f\"","name=\"n%0Aa\""]`,
		`R.abort`:    "2,,AbortError,An ongoing operation was aborted, typically with a call to abort().,abortfalse,loadendfalse",
		`[.5, 1.5, 2.5, 3.5, -1.5, NaN, -Infinity].map(v => b.slice(v).size).join()`: "6,4,4,2,2,6,6",
		`T(() => new Blob(null))`:                 "TypeError: Failed to construct 'Blob': The provided value cannot be converted to a sequence.",
		`T(() => new File({}, "a"))`:              "TypeError: Failed to construct 'File': The object must have a callable @@iterator property.",
		`T(() => new Blob([], 1))`:                "TypeError: Failed to construct 'Blob': The provided value is not of type 'BlobPropertyBag'.",
		`T(() => new Blob([], { endings: "x" }))`: "TypeError: Failed to construct 'Blob': Failed to read the 'endings' property from 'BlobPropertyBag': The provided value 'x' is not a valid enum value of type EndingType.",
		`new Blob([gone, view, "hello"]).size`:    "5",
		`[1.9, -1.5, "x", Infinity].map(v => new File([], "a", { lastModified: v }).lastModified).join()`: "1,-1,0,0",
		`new File([], "\ud800").name.charCodeAt(0)`:                                                       "65533",
		`Object.getOwnPropertyNames(File.prototype).join()`:                                               "name,lastModified,lastModifiedDate,webkitRelativePath,constructor",
	} {
		if got := eval(t, z, src); got != want {
			t.Errorf("%s: %s, want %s", src, got, want)
		}
	}
}

// A form's fields as FormData, lone surrogates and all.
func TestFormDataOfForm(t *testing.T) {
	z := scripted(t, onePage("<form id=f><input name=a value=1><input type=hidden name=b><textarea name=c>x\ny</textarea></form>"), "https://e.com/")
	if got, want := eval(t, z, `f.b.value = "\ud800z"; JSON.stringify([...new FormData(f)])`), `[["a","1"],["b","�z"],["c","x\ny"]]`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
