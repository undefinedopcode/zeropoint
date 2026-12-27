package web

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"math/rand/v2"
	"mime"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"golang.org/x/net/html/atom"
)

// The user's files, as they choose them for a page: <input type=file>.
// The app shows the dialog (ZeroOptions.ChooseFiles; package
// web/filepick has the desktop's). What's chosen isn't read until the
// page does: a File of the user's is where its bytes are (localFile),
// and pieces of it (slice) are read a piece at a time.

// FileAsk is what a page asks the user to choose; or, with a Path, whether
// it may have that again, to read, or to write (the answer's Path if so,
// nothing if not).
type FileAsk struct {
	Page      string // the page's origin ("https://example.com")
	Multiple  bool   // any number of files
	Folder    bool   // a folder
	Save      bool   // where to save a file
	Kinds     []FileKind
	OnlyKinds bool   // no choice of "all files"
	Name      string // the name suggested for a file to save
	Start     string // the folder to start in ("": wherever)
	// Refused says the last choice was of what no page is to have (the
	// system's, a home folder whole, programs' settings and keys): it's
	// asked again.
	Refused bool
	Path    string
	Write   bool // (with Path)
}

// FileKind is a kind of file a page takes: MIME types ("image/*",
// "text/plain") and extensions (".txt").
type FileKind struct {
	Name  string
	Types []string
}

// localFile is a file of the user's a page was given, as it was then:
// changed since, it can't be read, as browsers have it.
type localFile struct {
	path string
	info fs.FileInfo
}

// maxRead is the most of a file read at once.
const maxRead = 1<<31 - 1

func openLocal(p string) *localFile {
	info, err := os.Stat(p)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	return &localFile{path: p, info: info}
}

// read is n bytes at at, or false if it can't be, or has changed.
func (l *localFile) read(at, n int64) ([]byte, bool) {
	if at < 0 || n < 0 || n > maxRead || at+n > l.info.Size() {
		return nil, false
	}
	f, err := os.Open(l.path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	now, err := f.Stat()
	if err != nil || !os.SameFile(now, l.info) || now.Size() != l.info.Size() || !now.ModTime().Equal(l.info.ModTime()) {
		return nil, false
	}
	b := make([]byte, n)
	if _, err := f.ReadAt(b, at); err != nil && err != io.EOF {
		return nil, false
	}
	return b, true
}

// chosenFile is a file chosen for an input: its name, and its path in the
// folder chosen, if one was.
type chosenFile struct {
	*localFile
	name, rel, ctype string
}

// fileType is a file's type by its name.
func fileType(name string) string {
	t, _ := mediaType(mime.TypeByExtension(strings.ToLower(path.Ext(name))))
	return t
}

func newChosen(l *localFile, rel string) chosenFile {
	name := strings.ToValidUTF8(filepath.Base(l.path), "�")
	if l.info.IsDir() {
		return chosenFile{localFile: l, name: name}
	}
	return chosenFile{localFile: l, name: name, rel: strings.ToValidUTF8(rel, "�"), ctype: fileType(name)}
}

// gather is the files paths are, or, of a folder, those in it (links
// aren't followed).
func gather(ctx context.Context, paths []string, folder bool) []chosenFile {
	var out []chosenFile
	for _, p := range paths {
		if !folder {
			if l := openLocal(p); l != nil {
				out = append(out, newChosen(l, ""))
			}
			continue
		}
		filepath.WalkDir(p, func(q string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return fs.SkipAll
			}
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			rel, _ := filepath.Rel(filepath.Dir(p), q)
			out = append(out, newChosen(&localFile{path: q, info: info}, filepath.ToSlash(rel)))
			return nil
		})
	}
	return out
}

// isFileInput says whether n is an <input type=file>.
func isFileInput(n *dom.Node) bool {
	return n != nil && n.Is(atom.Input) && n.Namespace == "" && inputType(n) == "file"
}

// acceptKinds is an accept attribute's.
func acceptKinds(s string) []FileKind {
	var k FileKind
	for _, t := range strings.Split(s, ",") {
		t = strings.ToLower(strings.TrimSpace(t))
		if strings.HasPrefix(t, ".") && len(t) > 1 || strings.Count(t, "/") == 1 && !strings.ContainsAny(t, " ;") {
			k.Types = append(k.Types, t)
		}
	}
	if k.Types == nil {
		return nil
	}
	return []FileKind{k}
}

// chooseFiles has the user choose files for n, an <input type=file>.
func (z *Zero) chooseFiles(n *dom.Node) {
	top := z.top()
	if top.chooseFn == nil || n.HasAttr("disabled") {
		return
	}
	if !z.activated() {
		if e := z.scriptsOn(); e != nil {
			e.log("warn", "File chooser dialog can only be shown with a user activation.")
		}
		return
	}
	folder := n.HasAttr("webkitdirectory")
	ask := FileAsk{Page: z.docOrigin(), Multiple: n.HasAttr("multiple") && !folder, Folder: folder}
	if !folder {
		ask.Kinds = acceptKinds(n.Attr("accept"))
	}
	z.askFiles(ask, func(ctx context.Context, paths []string) func() {
		files := gather(ctx, paths, folder)
		return func() { z.filesChosen(n, files, len(paths) == 0) }
	})
}

// askFiles has the app ask the user for files, then done, off the page's
// goroutine, make of them what the page is to do about it, on it. It
// reports whether it asked: one dialog at a time.
func (z *Zero) askFiles(ask FileAsk, done func(context.Context, []string) func()) bool {
	top, d := z.top(), z.cur
	if top.chooseFn == nil || top.choosing != nil || d == nil {
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	mine := &choosing{cancel: cancel, z: z}
	top.choosing = mine
	fn := top.chooseFn
	go func() {
		then := done(ctx, fn(ctx, ask))
		cancel()
		z.postFiles(d, func() {
			if top.choosing == mine {
				top.choosing = nil
			}
			if z.cur == d {
				then()
			}
		})
	}()
	return true
}

// choosing is a dialog open for z.
type choosing struct {
	cancel context.CancelFunc
	z      *Zero
}

// stopChoosing closes a dialog open for z's page (it's going).
func (z *Zero) stopChoosing() {
	if top := z.top(); top.choosing != nil && (top.choosing.z == z || top == z) {
		top.choosing.cancel()
		top.choosing = nil
	}
}

// postFiles runs f on the page's goroutine: a task of its scripts', or,
// if it has none, before it's next laid out.
func (z *Zero) postFiles(d *zeroDoc, f func()) {
	z.mu.Lock()
	z.filesIn = append(z.filesIn, f)
	z.mu.Unlock()
	z.wakeForWork()
}

// takeFiles runs what postFiles left.
func (z *Zero) takeFiles() {
	z.mu.Lock()
	in := z.filesIn
	z.filesIn = nil
	z.mu.Unlock()
	for _, f := range in {
		if e := z.scriptsOn(); e != nil {
			e.post(f)
		} else {
			f()
		}
	}
}

// filesChosen gives n the files chosen for it, and tells the page: input
// and change, or cancel if it's as it was.
func (z *Zero) filesChosen(n *dom.Node, files []chosenFile, cancelled bool) {
	d, e := z.cur, z.scriptsOn()
	if !isFileInput(n) {
		return
	}
	same := cancelled || slices.EqualFunc(files, d.chosen[n], func(a, b chosenFile) bool {
		return b.localFile != nil && a.path == b.path && a.info.ModTime().Equal(b.info.ModTime()) && a.info.Size() == b.info.Size()
	})
	if same {
		if e != nil {
			e.uiEvent(n, "Event", "cancel", true, false, nil)
		}
		return
	}
	z.filesDropped(n, files)
}

// filesDropped is filesChosen for files dropped on n.
func (z *Zero) filesDropped(n *dom.Node, files []chosenFile) {
	d, e := z.cur, z.scriptsOn()
	z.setChosen(d, n, files)
	if e == nil {
		return
	}
	e.fileHook("choose", e.wrap(n), e.fileEntries(files))
	validityChanged(n)
	e.uiEvent(n, "Event", "input", true, false, nil)
	e.uiEvent(n, "Event", "change", true, false, nil)
}

// setChosen has n, of d, show files.
func (z *Zero) setChosen(d *zeroDoc, n *dom.Node, files []chosenFile) {
	if len(files) == 0 {
		delete(d.chosen, n)
	} else {
		if d.chosen == nil {
			d.chosen = map[*dom.Node][]chosenFile{}
		}
		d.chosen[n] = files
	}
	if z.form != nil && z.form.byNode[n] != nil {
		z.form.gen++
		z.restyled()
	}
}

// clearFiles takes n's files from it (its form's reset, its type
// changed).
func (z *Zero) clearFiles(d *zeroDoc, n *dom.Node) {
	if len(d.chosen[n]) == 0 {
		return
	}
	z.setChosen(d, n, nil)
	if e := z.scriptsOn(); e != nil {
		e.fileHook("clear", e.wrap(n))
	}
}

// chosenLabel is what a file input shows.
func chosenLabel(files []chosenFile, f *zfield) string {
	switch len(files) {
	case 0:
		if f.n.HasAttr("webkitdirectory") {
			return "No folder chosen"
		}
		return "No file chosen"
	case 1:
		return files[0].name
	}
	return strconv.Itoa(len(files)) + " files"
}

// ------------------------------------------------------------ scripts --

func (e *scriptEnv) setupFiles(host *js.Object) {
	vm := e.vm
	e.setupDrops(host)
	host.SetOperation("fileHooks", 1, func(c js.Call) js.Value {
		e.fileHooks = c.Arg(0).Object()
		return js.Undefined
	})
	// fileBytes(id, at, n): a piece of a file of the user's.
	host.SetOperation("fileBytes", 3, func(c js.Call) js.Value {
		if l := e.agent.files[int(c.Arg(0).ToInteger())]; l != nil {
			if b, ok := l.read(c.Arg(1).ToInteger(), c.Arg(2).ToInteger()); ok {
				return vm.NewArrayBuffer(b).Value()
			}
		}
		panic(e.domErr("NotReadableError", "The requested file could not be read, typically due to permission problems that have occurred after a reference to a file was acquired."))
	})
	// filesSet(input, names): a script gave input files, or (none) took
	// them away.
	host.SetOperation("filesSet", 2, func(c js.Call) js.Value {
		n := e.nodeOf(c.Arg(0))
		if n == nil {
			return js.Undefined
		}
		var files []chosenFile
		if l := c.Arg(1).Object(); l != nil {
			for i := range l.Len() {
				files = append(files, chosenFile{name: l.GetIndex(i).String()})
			}
		}
		if x := e.envOf(n); x != nil && x.d != nil {
			x.z.setChosen(x.d, n, files)
			validityChanged(n)
		}
		return js.Undefined
	})
}

// fileHook calls the prelude's hook name.
func (e *scriptEnv) fileHook(name string, args ...js.Value) js.Value {
	if e.fileHooks == nil {
		return js.Undefined
	}
	return e.call(e.fileHooks.Get(name), js.Undefined, args...)
}

// fileEntries are files for the prelude to make Files of: [id, name,
// size, type, modified, path in the folder, whether it's a folder] each.
func (e *scriptEnv) fileEntries(files []chosenFile) js.Value {
	vm := e.vm
	out := make([]js.Value, len(files))
	for i, f := range files {
		out[i] = vm.NewArray(vm.ToValue(e.localID(f.localFile)), vm.ToValue(f.name), vm.ToValue(f.info.Size()), vm.ToValue(f.ctype),
			vm.ToValue(f.info.ModTime().UnixMilli()), vm.ToValue(f.rel), js.Bool(f.info.IsDir())).Value()
	}
	return vm.NewArray(out...).Value()
}

// localID is l's number, as scripts' Files have it.
func (e *scriptEnv) localID(l *localFile) int {
	a := e.agent
	if a.files == nil {
		a.files = map[int]*localFile{}
	}
	a.fileSeq++
	a.files[a.fileSeq] = l
	return a.fileSeq
}

// ---------------------------------------------------------- submission --

// formEntry is an entry of a form's data: a string, or a file.
type formEntry struct {
	name, value string // (a file's name)
	file        bool
	ctype       string
	data        []byte
}

// formEntries is form's data as its page's scripts have it (a formdata
// event, custom elements, files they made); false if there are no scripts
// to say, or form.submit() in a formdata event (nothing's sent then:
// ok, with nil).
func (e *scriptEnv) formEntries(form, submitter *dom.Node, bodies bool) ([]formEntry, bool) {
	if e == nil || e.fileHooks == nil {
		return nil, false
	}
	by := js.Null
	if submitter != nil {
		by = e.wrap(submitter)
	}
	v := e.fileHook("entries", e.wrap(form), by, js.Bool(bodies))
	l := v.Object()
	if l == nil {
		return nil, v.IsNull() // (undefined: it threw)
	}
	out := make([]formEntry, 0, l.Len())
	for i := range l.Len() {
		p := l.GetIndex(i).Object()
		x := formEntry{name: toCRLF(p.GetIndex(0).String()), value: p.GetIndex(1).String()}
		if p.Len() > 2 {
			x.file, x.ctype, x.data = true, p.GetIndex(2).String(), bufferBytes(p.GetIndex(3))
		} else {
			x.value = toCRLF(x.value)
		}
		out = append(out, x)
	}
	return out, true
}

// toCRLF is s, its line ends all CR LF.
func toCRLF(s string) string { return strings.ReplaceAll(crlf(s), "\n", "\r\n") }

var partEscape = strings.NewReplacer("\"", "%22", "\r", "%0D", "\n", "%0A")

// multipartBody is entries as multipart/form-data, as browsers write it.
func multipartBody(entries []formEntry, enc func(string) string) (body []byte, ctype string) {
	const letters = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	bd := []byte("----WebKitFormBoundary")
	for range 16 {
		bd = append(bd, letters[rand.IntN(len(letters))])
	}
	var b bytes.Buffer
	for _, x := range entries {
		b.WriteString("--" + string(bd) + "\r\nContent-Disposition: form-data; name=\"" + partEscape.Replace(enc(x.name)) + "\"")
		if !x.file {
			b.WriteString("\r\n\r\n" + enc(x.value) + "\r\n")
			continue
		}
		t := x.ctype
		if t == "" {
			t = "application/octet-stream"
		}
		b.WriteString("; filename=\"" + partEscape.Replace(enc(x.value)) + "\"\r\nContent-Type: " + t + "\r\n\r\n")
		b.Write(x.data)
		b.WriteString("\r\n")
	}
	b.WriteString("--" + string(bd) + "--\r\n")
	return b.Bytes(), "multipart/form-data; boundary=" + string(bd)
}
