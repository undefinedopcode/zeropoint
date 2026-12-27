package web

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// jsAwait runs an async body in the page, and gives what it returned, or
// its error. Its vars are the page's.
func jsAwait(t *testing.T, z *Zero, body string) string {
	t.Helper()
	eval(t, z, `var log = [], got = undefined; (async () => {`+strings.ReplaceAll(body, "var ", "")+`})().then(v => got = "" + v, e => got = e.name + ": " + e.message)`)
	waitJS(t, z, `got !== undefined`)
	return eval(t, z, `got`)
}

func TestFilePickers(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", dir)
	a := writeFile(t, filepath.Join(dir, "a.txt"), "hello")
	secret := writeFile(t, filepath.Join(dir, "secret.txt"), "secret")
	tree := filepath.Join(dir, "tree")
	writeFile(t, filepath.Join(tree, "x.txt"), "x")
	writeFile(t, filepath.Join(tree, "sub", "y.txt"), "y")
	os.Symlink(secret, filepath.Join(tree, "out.txt"))
	os.Symlink("sub", filepath.Join(tree, "in"))
	os.Chmod(filepath.Join(tree, "x.txt"), 0o640)

	var asked []FileAsk
	var answers [][]string // to choices
	allow := true          // to questions
	choose := func(_ context.Context, q FileAsk) []string {
		asked = append(asked, q)
		if q.Path != "" {
			if allow {
				return []string{q.Path}
			}
			return nil
		}
		r := answers[0]
		answers = answers[1:]
		return r
	}
	z := scripted(t, onePage(`<p>x</p><script>var log=[]</script>`), "https://e.com/", func(o *ZeroOptions) { o.ChooseFiles = choose })
	do := func(want, body string) {
		t.Helper()
		if got := jsAwait(t, z, body); got != want {
			t.Errorf("%s\n = %q\nwant %q", body, got, want)
		}
	}

	do("SecurityError: Failed to execute 'showOpenFilePicker' on 'Window': Must be handling a user gesture to show a file picker.", `await showOpenFilePicker()`)
	do("TypeError: Failed to execute 'showOpenFilePicker' on 'Window': Extension 'a' must start with '.'.", `await showOpenFilePicker({types: [{accept: {"text/plain": "a"}}]})`)
	do("TypeError: Failed to execute 'showDirectoryPicker' on 'Window': Failed to read the 'mode' property from 'DirectoryPickerOptions': The provided value 'x' is not a valid enum value of type FileSystemPermissionMode.", `await showDirectoryPicker({mode: "x"})`)

	// One to read, then to write: asked the first time.
	z.userActivated()
	answers = [][]string{{a}}
	do("a.txt,file,hello,granted,prompt", `var [f] = await showOpenFilePicker({types: [{description: "Text", accept: {"text/plain": [".txt", ".md"]}}], excludeAcceptAllOption: true});
		return [f.name, f.kind, await (await f.getFile()).text(), await f.queryPermission(), await f.queryPermission({mode: "readwrite"})]`)
	if want := (FileAsk{Page: "https://e.com", OnlyKinds: true, Kinds: []FileKind{{Name: "Text", Types: []string{".txt", ".md"}}}}); len(asked) != 1 || !reflect.DeepEqual(asked[0], want) {
		t.Errorf("asked %+v", asked)
	}
	do("NotAllowedError: The request is not allowed by the user agent or the platform in the current context.", `await f.createWritable()`)
	do("SecurityError: Failed to execute 'requestPermission' on 'FileSystemHandle': User activation is required to request permissions.", `await f.requestPermission({mode: "readwrite"})`)
	z.userActivated()
	allow = false
	do("denied", `return f.requestPermission({mode: "readwrite"})`)
	allow = true
	do("hello, there", `var w = await f.createWritable({keepExistingData: true}); await w.seek(5); await w.write(", there"); await w.close(); return (await f.getFile()).text()`)
	if got := readFile(t, a); got != "hello, there" {
		t.Errorf("wrote %q", got)
	}
	if q := asked[len(asked)-1]; !reflect.DeepEqual(q, FileAsk{Page: "https://e.com", Path: a, Write: true}) {
		t.Errorf("asked %+v", q)
	}
	do("NotAllowedError: The request is not allowed by the user agent or the platform in the current context.", `await f.move("secret.txt")`)
	if got := readFile(t, secret); got != "secret" {
		t.Errorf("moved over: %q", got)
	}

	// Cancelled; and used up.
	z.userActivated()
	answers = [][]string{nil}
	do("AbortError: Failed to execute 'showSaveFilePicker' on 'Window': The user aborted a request.", `await showSaveFilePicker()`)
	do("SecurityError: Failed to execute 'showSaveFilePicker' on 'Window': Must be handling a user gesture to show a file picker.", `await showSaveFilePicker()`)

	// A new one.
	z.userActivated()
	out := filepath.Join(dir, "new.txt")
	answers = [][]string{{out}}
	do("granted", `var s = await showSaveFilePicker({suggestedName: "../.x/new.txt", startIn: f}); var w = await s.createWritable(); await w.write("new"); await w.close(); return s.queryPermission({mode: "readwrite"})`)
	if got := readFile(t, out); got != "new" {
		t.Errorf("saved %q", got)
	}
	if q := asked[len(asked)-1]; q.Name != "_.x_new.txt" || q.Start != dir || !q.Save {
		t.Errorf("asked %+v", q)
	}

	// A folder: links out of it aren't there.
	z.userActivated()
	home, _ := os.UserHomeDir()
	answers = [][]string{{home}, {"/etc"}, {tree}}
	n := len(asked)
	do("in:directory,sub:directory,x.txt:file", `var d = await showDirectoryPicker(); var l = []; for await (const [k, v] of d) l.push(k + ":" + v.kind); return l.sort()`)
	if len(asked) != n+3 || !asked[n+1].Refused || !asked[n+2].Refused {
		t.Errorf("not asked again: %+v", asked[n:])
	}
	do("NotFoundError: A requested file or directory could not be found at the time an operation was processed.", `await d.getFileHandle("out.txt")`)
	do("sub,y.txt/y/true/false", `var y = await (await d.getDirectoryHandle("sub")).getFileHandle("y.txt"); return [await d.resolve(y), await (await y.getFile()).text(), await y.isSameEntry(await (await d.getDirectoryHandle("sub")).getFileHandle("y.txt")), await y.isSameEntry(f)].join("/")`)
	z.userActivated() // (the picker used it up)
	do("z", `var n = await d.getFileHandle("z.txt", {create: true}); var w = await n.createWritable(); await w.write("z"); await w.close(); return (await n.getFile()).text()`)
	do("ok", `var x = await d.getFileHandle("x.txt"); var w = await x.createWritable(); await w.write("X"); await w.close(); await n.move(await d.getDirectoryHandle("sub"), "zz.txt"); return "ok"`)
	if st, _ := os.Stat(filepath.Join(tree, "x.txt")); st.Mode().Perm() != 0o640 {
		t.Errorf("mode %v", st.Mode())
	}
	if readFile(t, filepath.Join(tree, "x.txt")) != "X" || readFile(t, filepath.Join(tree, "sub", "zz.txt")) != "z" {
		t.Error("not written")
	}
	do("InvalidModificationError: The object can not be modified in this way.", `await d.removeEntry("sub")`)
	do("InvalidModificationError: The object can not be modified in this way.", `await d.remove({recursive: true})`)
	do("in,x.txt", `await d.removeEntry("sub", {recursive: true}); var l = []; for await (const k of d.keys()) l.push(k); return ["in", ...l]`)
	if es, _ := filepath.Glob(filepath.Join(tree, "*.crswap")); es != nil {
		t.Errorf("left %v", es)
	}

	// Kept, and asked again by a page with no grants.
	do("a.txt,true", `var db = await new Promise(r => { var q = indexedDB.open("h"); q.onupgradeneeded = () => q.result.createObjectStore("s"); q.onsuccess = () => r(q.result) });
		db.transaction("s", "readwrite").objectStore("s").put(f, 1);
		var g = await new Promise(r => { var q = db.transaction("s").objectStore("s").get(1); q.onsuccess = () => r(q.result) });
		return [g.name, await g.isSameEntry(f)]`)
	fs := z.js.local().fs
	fs.mu.Lock()
	clear(fs.grants)
	fs.mu.Unlock()
	do("prompt", `return g.queryPermission()`)
	do("NotAllowedError: The request is not allowed by the user agent or the platform in the current context.", `await g.getFile()`)
	do("NotAllowedError: The request is not allowed by the user agent or the platform in the current context.", `for await (const k of d.keys()); `)
	z.userActivated()
	do("granted,prompt,hello, there", `return [await g.requestPermission(), await g.queryPermission({mode: "readwrite"}), await (await g.getFile()).text()]`)

	// The origin's own files are apart.
	do("ok", `var root = await navigator.storage.getDirectory(); var o = await root.getFileHandle("o", {create: true}); try { await o.move(d) } catch (e) { return "ok" }`)
}

func TestKeptFrom(t *testing.T) {
	home := t.TempDir()
	home, _ = filepath.EvalSymlinks(home)
	t.Setenv("HOME", home)
	for _, c := range []struct {
		p         string
		dir, want bool
	}{
		{"/", true, true}, {"/etc/passwd", false, true}, {"/etcetera", true, false}, {home, true, true}, {filepath.Dir(home), true, true},
		{home + "/.ssh/id", false, true}, {home + "/.bashrc", false, true}, {home + "/a.txt", false, false}, {home + "/Documents", true, true},
		{home + "/Documents/a", true, false}, {home + "/projects", true, false}, {home + "/own/x", false, true}, {home + "/own", true, true},
	} {
		if got := keptFrom(c.p, c.dir, home+"/own"); got != c.want {
			t.Errorf("%s (%v): %v", strings.Replace(c.p, home, "~", 1), c.dir, got)
		}
	}
	if _, ok := localPath([]string{localMark, "a", "..", "b"}); ok {
		t.Error("..")
	}
	if p, ok := localPath(localParts("/a/b")); !ok || p != "/a/b" {
		t.Error(p)
	}
	if !slices.Equal(localParts("/a/b"), []string{localMark, "a", "b"}) {
		t.Error("parts")
	}
}
