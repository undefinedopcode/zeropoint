package web

import (
	_ "embed"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	zp "github.com/undefinedopcode/zeropoint"
)

//go:embed testdata/drop/page.html
var dropPage string

//go:embed testdata/drop/chrome.txt
var dropChrome string

func dropFiles(t *testing.T) (dir string, one, many []string) {
	dir, _ = filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", dir)
	a, b := writeFile(t, filepath.Join(dir, "a.txt"), "hello\n"), writeFile(t, filepath.Join(dir, "b.csv"), "x,y\n")
	f := filepath.Join(dir, "folder")
	writeFile(t, filepath.Join(f, "in.txt"), "in")
	writeFile(t, filepath.Join(f, "sub", "deep.md"), "deep")
	return dir, []string{a}, []string{a, b, f}
}

// What Chrome 159 fired for the same drags (by DevTools' own), on the same
// page, in the same order.
func TestDropsAsChrome(t *testing.T) {
	_, one, many := dropFiles(t)
	z := scripted(t, onePage(dropPage), "https://e.com/")
	size := regexp.MustCompile(`folder\|\|\d+`)
	fsName := regexp.MustCompile(`\|file__0:Isolated_[0-9A-F]{32}\b`)
	want := map[string]string{}
	for _, s := range strings.Split(dropChrome, "== ")[1:] {
		name, rest, _ := strings.Cut(s, "\n")
		want[name] = strings.TrimSpace(rest)
	}
	at := func(i int) [2]float32 { return [2]float32{10, float32(20 + 40*i)} }
	A, B, I, M, T, C, K, W := at(0), at(1), at(2), at(3), at(4), at(5), at(6), at(7)
	F, in := [2]float32{10, 340}, [2]float32{10, 60}
	type pts = [][2]float32
	for _, c := range []struct {
		name  string
		files []string
		text  string
		pts   pts
		end   zp.WebDropPhase
		pre   string
	}{
		{"one on accept", one, "", pts{A, A}, zp.WebDropDone, ""},
		{"many on accept", many, "", pts{A}, zp.WebDropDone, ""},
		{"file input", one, "", pts{I}, zp.WebDropDone, ""},
		{"file input, many", many, "", pts{I}, zp.WebDropDone, ""},
		{"multiple", many, "", pts{M}, zp.WebDropDone, ""},
		{"wdir many", many, "", pts{W}, zp.WebDropDone, ""},
		{"file on textarea", one, "", pts{T}, zp.WebDropDone, ""},
		{"text on textarea", nil, "héllo", pts{T}, zp.WebDropDone, ""},
		{"text on editable", nil, "héllo", pts{C}, zp.WebDropDone, ""},
		{"text on accept", nil, "héllo", pts{A}, zp.WebDropDone, ""},
		{"text on plain", nil, "héllo", pts{B}, zp.WebDropDone, ""},
		{"none effect", one, "", pts{K}, zp.WebDropDone, ""},
		{"text on file input", nil, "héllo", pts{I}, zp.WebDropDone, ""},
		{"iframe", one, "", pts{A, F, F, in, F}, zp.WebDropDone, ""},
	} {
		eval(t, z, "L.length=0;last=null;1")
		d := zp.WebDrop{Kind: zp.DropFiles, Files: c.files, Text: c.text}
		if c.text != "" {
			d.Kind = zp.DropText
		}
		for i, p := range c.pts {
			d.X, d.Y = p[0], p[1]
			z.Drop(d, func(bool) {})
			if i == len(c.pts)-1 { // (DevTools has another dragover before the drop)
				z.Drop(d, func(bool) {})
			}
		}
		d.Phase = c.end
		z.Drop(d, func(bool) {})
		z.Settle(testText, 800, 600, 0)
		for strings.Contains(want[c.name], "change@") && !strings.Contains(eval(t, z, "L.join()"), "change@") {
			z.Settle(testText, 800, 600, 1e7)
		}
		var got []string
		for _, l := range strings.Split(eval(t, z, `L.join("\n")`), "\n") {
			if regexp.MustCompile(`^( (files|entries)|\S+@|frame )`).MatchString(l) {
				got = append(got, fsName.ReplaceAllString(size.ReplaceAllString(l, "folder||N"), ""))
			}
		}
		g := strings.TrimSpace(strings.Join(got, "\n"))
		// (Chrome gives a plain file input the folders among what's dropped,
		// as files that can't be read; we leave them out.)
		w := strings.ReplaceAll(want[c.name], "a.txt|,b.csv|,folder|", "a.txt|,b.csv|")
		if g != w {
			t.Errorf("%s:\n got\n%s\nwant\n%s", c.name, g, w)
		}
	}
}

// A dropped file's contents, and a folder's, by each API; a link; what
// the app's told.
func TestDropContents(t *testing.T) {
	_, one, many := dropFiles(t)
	z := scripted(t, onePage(`<!doctype html><body style="margin:0"><div id=a style="height:100px"></div><input type=file webkitdirectory id=w style="display:block;height:40px"><textarea id=t readonly style="display:block;height:40px"></textarea>
<script>var log=[]; a.ondragover=e=>e.preventDefault();
a.ondrop=async e=>{e.preventDefault(); var t=e.dataTransfer; var its=[...t.items];
 log.push(t.types.join()+" "+t.getData("url")+" "+t.getData("text"));
 var es=its.map(i=>i.webkitGetAsEntry()), hs=its.map(i=>i.kind=="file"&&i.getAsFileSystemHandle());
 for (var f of t.files) if (f.type) log.push(f.name+"="+await f.text());
 for (var x of es) if (x) await walk(x);
 for (var h of hs) if (h=await h) log.push(h.kind+" "+h.name+" "+(h.kind=="file"?await (await h.getFile()).text():(await Array.fromAsync(h.keys())).join())+" "+await h.queryPermission({mode:"readwrite"}));
 log.push("done "+t.files.length+its.map(i=>i.getAsFile()+"/"+i.kind))};
async function walk(x){ if(x.isFile) {var f=await new Promise((a,b)=>x.file(a,b)); log.push(x.fullPath+"="+await f.text())}
 else for (var y of await new Promise((a,b)=>x.createReader().readEntries(a,b))) await walk(y)}
</script>`), "https://e.com/")
	drop := func(x, y float32, d zp.WebDrop) (over, took bool) {
		d.X, d.Y = x, y
		z.Drop(d, func(ok bool) { over = ok })
		d.Phase = zp.WebDropDone
		z.Drop(d, func(ok bool) { took = ok })
		return
	}
	if over, took := drop(10, 10, zp.WebDrop{Kind: zp.DropFiles, Files: many}); !over || !took {
		t.Fatal("not taken")
	}
	waitJS(t, z, `(log.at(-1)||"").startsWith("done")`)
	want := "Files  |a.txt=hello\n|b.csv=x,y\n|/a.txt=hello\n|/b.csv=x,y\n|/folder/in.txt=in|/folder/sub/deep.md=deep|file a.txt hello\n prompt|file b.csv x,y\n prompt|directory folder in.txt,sub prompt|done 0null/,null/,null/"
	if got := eval(t, z, `log.join("|")`); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	eval(t, z, "log=[]")
	drop(10, 10, zp.WebDrop{Kind: zp.DropFiles, Files: []string{"https://x.org/"}})
	waitJS(t, z, `(log.at(-1)||"").startsWith("done")`)
	if got := eval(t, z, `log[0]`); got != "text/uri-list,text/plain https://x.org/ https://x.org/" {
		t.Errorf("a link: %q", got)
	}
	// A folder on a folder's input: its files.
	if _, took := drop(10, 110, zp.WebDrop{Kind: zp.DropFiles, Files: many[2:]}); !took {
		t.Fatal("a folder not taken")
	}
	waitJS(t, z, `w.files.length==2`)
	if got := eval(t, z, `[...w.files].map(f=>f.webkitRelativePath).join()+" "+w.webkitEntries.length+w.webkitEntries[0].isDirectory`); got != "folder/in.txt,folder/sub/deep.md 1true" {
		t.Errorf("input: %q", got)
	}
	// Where the page takes nothing, the app's told so.
	if over, took := drop(10, 150, zp.WebDrop{Kind: zp.DropFiles, Files: one}); over || took {
		t.Error("taken by a read-only field")
	}
	if over, took := drop(400, 400, zp.WebDrop{Kind: zp.DropFiles, Files: one}); over || took {
		t.Error("taken by the page")
	}
}
