package web

import (
	_ "embed"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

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
	if got := eval(t, z, `log[0]`); got != "text/plain,text/uri-list https://x.org/ https://x.org/" {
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

//go:embed testdata/drop/drag.html
var dragPage string

//go:embed testdata/drop/drag-chrome.txt
var dragChrome string

// What Chrome 159 fired for the same presses and moves, dragging what's
// in a page. (Its drop has a dragover just before it, by DevTools; what's
// dragged from an image has its file too, which ours hasn't.)
func TestDragsAsChrome(t *testing.T) {
	z := scripted(t, onePage(dragPage), "https://e.com/")
	Y := map[string]float32{"s": 20, "a": 60, "b": 100, "t": 140, "l": 180, "i": 220, "c": 260, "x": 300, "n": 340, "p": 380}
	want := map[string][]string{}
	for _, s := range strings.Split(dragChrome, "== ")[1:] {
		name, rest, _ := strings.Cut(s, "\n")
		want[name] = strings.Split(strings.TrimSpace(rest), "\n")
	}
	// What's compared: the events of drags whole, but for the HTML's size;
	// the pointer's and the mouse's; not how many moves there are.
	now := time.Now()
	htmlN := regexp.MustCompile(` html=\d+`)
	keep := func(ls []string) string {
		var out []string
		came, ended := false, false
		for _, l := range ls {
			if ended = ended || strings.HasPrefix(l, "dragend"); ended && strings.HasPrefix(l, "pointer") {
				continue // (it leaves the source a second time, now and then)
			}
			if strings.HasPrefix(l, "selectstart") || strings.HasPrefix(l, "pointerleave@#document") {
				continue
			}
			if !came { // (leaving where the last one ended)
				if came = strings.HasPrefix(l, "pointermove"); !came {
					continue
				}
			}
			l = htmlN.ReplaceAllString(l, "")
			l = strings.ReplaceAll(l, ",Files", "")
			l = strings.ReplaceAll(l, "files=1", "files=0")
			l = strings.TrimSuffix(l, " same")
			out = append(out, l)
		}
		return strings.Join(out, "\n")
	}
	for _, c := range []struct{ name, src, to, pre string }{
		{"to accept", "s", "a", ""},
		{"to accept, move", "s", "a", "ea='move';de='move'"}, {"copy only, move", "s", "a", "ea='copy';de='move'"},
		{"copyMove", "s", "a", "ea='copyMove'"}, {"linkMove", "s", "a", "ea='linkMove'"},
		{"to textarea", "s", "t", ""}, {"to editable", "s", "c", ""},
		{"link", "l", "a", ""}, {"image", "i", "a", ""}, {"nothing set", "n", "a", ""}, {"prevented", "p", "a", ""},
		{"selection", "x", "a", "getSelection().selectAllChildren(x)"},
		{"selection to editable", "x", "c", "getSelection().selectAllChildren(x)"},
	} {
		send := func(a zp.WebPointerAction, x, y float32, held bool) {
			z.Pointer(zp.WebPointer{Action: a, Button: zp.ButtonLeft, X: x, Y: y, Held: held, Time: now})
			now = now.Add(time.Second)
		}
		eval(t, z, "ea=de='';"+c.pre+";L.length=0;last=null;1")
		z.Settle(testText, 800, 600, 0)
		y, to := Y[c.src], Y[c.to]
		send(zp.WebMove, 10, y, false)
		send(zp.WebPress, 10, y, false)
		send(zp.WebMove, 12, y, true)
		send(zp.WebMove, 15, y, true)
		z.Settle(testText, 800, 600, 0)
		send(zp.WebMove, 30, to, true)
		if c.name == "prevented" { // (no drag: each move's the page's)
			send(zp.WebMove, 31, to, true)
		}
		send(zp.WebRelease, 31, to, false)
		send(zp.WebMove, 32, to, false)
		z.Settle(testText, 800, 600, 0)
		g, w := keep(strings.Split(eval(t, z, `L.join("\n")`), "\n")), keep(want[c.name])
		if g != w {
			t.Errorf("%s:\n got\n%s\nwant\n%s", c.name, g, w)
		}
	}
}

// More of dragging: what it's cancelled by, an editor's own text moved, a
// field in a frame, the picture.
func TestDrags(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><style>body>*{display:block;height:40px;margin:0;border:0;width:300px;overflow:hidden}</style><body style="margin:0">
<div id=s draggable=true>source</div><div id=a>accept</div><div id=c contenteditable>one two three</div>
<iframe id=f srcdoc="<body style=margin:0><div id=in draggable=true style=height:40px>in</div>"></iframe><div id=x>plain</div>
<script>var log=[];for(const k of ["dragstart","dragend","drop","dragleave","click"])document.addEventListener(k,e=>log.push(k+"@"+e.target.id+" "+(e.dataTransfer?e.dataTransfer.dropEffect:"")));
a.ondragover=e=>e.preventDefault(); a.addEventListener("drop",e=>log.push(e.dataTransfer.getData("x/y")));
s.ondragstart=e=>e.dataTransfer.setData("X/Y","v");
f.onload=()=>{f.contentDocument.addEventListener("dragstart",e=>{e.dataTransfer.setData("x/y","from the frame");log.push("in "+e.clientX+","+e.clientY)});
f.contentWindow.addEventListener("dragend",e=>log.push("end "+e.clientX+","+e.clientY+" "+e.dataTransfer.dropEffect))};
</script>`), "https://e.com/")
	now := time.Now()
	send := func(a zp.WebPointerAction, x, y float32, held bool) {
		now = now.Add(200 * time.Millisecond)
		z.Pointer(zp.WebPointer{Action: a, Button: zp.ButtonLeft, X: x, Y: y, Held: held, Time: now})
	}
	drag := func(x, y, x2, y2 float32) {
		eval(t, z, "log=[]")
		send(zp.WebMove, x, y, false)
		send(zp.WebPress, x, y, false)
		send(zp.WebMove, x+5, y, true)
		send(zp.WebMove, x2, y2, true)
	}
	check := func(what, want string) {
		t.Helper()
		z.Settle(testText, 800, 600, 0)
		if got := eval(t, z, `log.join("|")`); got != want {
			t.Errorf("%s:\n got %q\nwant %q", what, got, want)
		}
	}
	eval(t, z, `try{new DragEvent("drop",{dataTransfer:{}});log.push("taken")}catch(e){log.push(e.message)}`)
	check("constructor", "Failed to construct 'DragEvent': Failed to read the 'dataTransfer' property from 'DragEventInit': Failed to convert value to 'DataTransfer'.")
	drag(10, 20, 10, 60)
	z.Key(zp.WebKey{Key: zp.KeyEscape, Pressed: true})
	send(zp.WebRelease, 10, 60, false)
	check("Escape", "dragstart@s none|dragleave@s none|dragleave@a none|dragend@s none")

	eval(t, z, `getSelection().setBaseAndExtent(c.firstChild,0,c.firstChild,4)`)
	z.Settle(testText, 800, 600, 0)
	drag(5, 90, 290, 90)
	send(zp.WebRelease, 290, 90, false)
	if got := eval(t, z, `(c.textContent+"|"+getSelection()).replace(/\u00a0/g," ")`); got != "two threeone |one " {
		t.Errorf("text moved: %q", got)
	}

	drag(20, 130, 10, 60)
	send(zp.WebRelease, 10, 60, false)
	check("out of a frame", "in 20,10|from the frame|drop@a copy|end 10,-60 copy")

	eval(t, z, `(()=>{const d=f.contentDocument,i=d.getElementById("in");i.ondragover=e=>e.preventDefault();i.ondrop=e=>log.push("drop in "+e.dataTransfer.getData("x/y")+" "+e.clientX+","+e.clientY)})()`)
	eval(t, z, "log=[]")
	send(zp.WebMove, 10, 20, false)
	send(zp.WebPress, 10, 20, false)
	send(zp.WebMove, 30, 130, true) // (straight there)
	send(zp.WebRelease, 30, 130, false)
	check("into a frame", "dragstart@s none|drop in v 30,10|dragend@s copy")

	// What a draggable has in it that's pressed for uses of its own; one
	// made draggable, or moved, as it's pressed.
	eval(t, z, `s.innerHTML="<div contenteditable>edit</div>";s.offsetHeight`)
	z.Settle(testText, 800, 600, 0)
	drag(5, 5, 10, 60)
	send(zp.WebRelease, 10, 60, false)
	check("an editor in a draggable", "click@ ")
	eval(t, z, `s.innerHTML="";a.onmousedown=()=>{a.draggable=true;document.body.prepend(a)};s.offsetHeight`)
	z.Settle(testText, 800, 600, 0)
	drag(5, 60, 10, 60)
	z.Key(zp.WebKey{Key: zp.KeyEscape, Pressed: true})
	check("made draggable by the press", "dragstart@a none|dragleave@a none|dragend@a none")
	eval(t, z, `a.onmousedown=null;a.draggable=false;s.after(a);s.offsetHeight`)
	z.Settle(testText, 800, 600, 0)

	// A click on selected text unselects it; a press let go on another
	// element clicks what they're both in.
	eval(t, z, `getSelection().selectAllChildren(x)`)
	z.Settle(testText, 800, 600, 0)
	eval(t, z, "log=[]")
	send(zp.WebPress, 5, 170, false)
	if got := eval(t, z, `""+getSelection()`); got != "plain" {
		t.Errorf("pressed: %q", got)
	}
	send(zp.WebRelease, 5, 170, false)
	if got := eval(t, z, `getSelection()+""`); got != "" {
		t.Errorf("clicked: %q", got)
	}
	check("clicked", "click@x ")
	if got := eval(t, z, `[s,a].map(e=>getComputedStyle(e).userSelect+e.draggable).join()`); got != "nonetrue,autofalse" {
		t.Errorf("styles: %s", got)
	}
}

// An image button's image is waited for by the window's load, and it's told
// of it.
func TestImageButtonLoads(t *testing.T) {
	z := scripted(t, onePage(`<!doctype html><input type=image id=i onload="log.push('i '+i.offsetWidth)" onerror="log.push('error')"><script>var log=[];onload=()=>log.push("window");
i.src="data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7"</script><input type=image src="data:,no" onerror="log.push('no')">`), "https://e.com/")
	waitJS(t, z, `log.includes("window")`)
	if got := eval(t, z, `log.slice().sort().join()`); got != "i 1,no,window" {
		t.Errorf("got %s", got)
	}
	if got := eval(t, z, `log[log.length-1]`); got != "window" {
		t.Errorf("the window's load wasn't last: %s", got)
	}
}
