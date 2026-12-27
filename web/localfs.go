package web

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/undefinedopcode/zeropoint/web/internal/js"
)

// The user's files, as pages read and write them by the file pickers
// (showOpenFilePicker, showSaveFilePicker, showDirectoryPicker). Their
// handles are the origin private file system's (zscript_opfs.js), with
// paths of the user's: localMark, then the names from the root. Such a
// path is worth nothing by itself: a page does to it what its origin has
// been granted (localStore), which is what the user chose, to read, and
// to write once they've said so. Handles are kept in IndexedDB; grants
// go when the origin's last page does.

// localMark begins a path of the user's. (No page can name a file so.)
const localMark = "\x00"

var errLocalDenied = &opfsErr{"NotAllowedError", "The request is not allowed by the user agent or the platform in the current context."}

// localPath is the file parts name, if they're a path of the user's.
func localPath(parts []string) (string, bool) {
	if len(parts) < 2 || parts[0] != localMark {
		return "", false
	}
	for _, p := range parts[1:] {
		if p == "" || p == "." || p == ".." || strings.ContainsAny(p, "/\x00") {
			return "", false
		}
	}
	return "/" + strings.Join(parts[1:], "/"), true
}

func localParts(p string) []string {
	return append([]string{localMark}, strings.Split(strings.TrimPrefix(p, "/"), "/")...)
}

// localGrant is what an origin may do with a file, or with a folder and
// what's in it. (Reading, always.)
type localGrant struct{ dir, write bool }

// localStore is an origin's grants, and its files' locks.
type localStore struct {
	*opfsStore
	fs *localFS
	// under fs.mu:
	users int               // its pages and workers
	last  map[string]string // the folder last chosen from, by the picker's id
}

// localFS is an opfsFS of the user's files, by its grants. Folders are
// opened as os.Roots: no link in one leads out of it.
type localFS struct {
	mu     sync.Mutex
	grants map[string]localGrant
}

var localReg = struct {
	sync.Mutex
	stores map[string]*localStore
}{stores: map[string]*localStore{}}

// localLinger is how long grants outlast their origin's last page: it
// may be going to another.
const localLinger = 5 * time.Second

// local is the grants of e's origin (nil: it's opaque).
func (e *scriptEnv) local() *localStore {
	if e.localFiles != nil {
		return e.localFiles
	}
	key, opaque := e.idbOrigin()
	if opaque {
		return nil
	}
	localReg.Lock()
	defer localReg.Unlock()
	s := localReg.stores[key]
	if s == nil {
		f := &localFS{grants: map[string]localGrant{}}
		s = &localStore{opfsStore: &opfsStore{fs: f, quota: 1 << 60, locks: map[string]*opfsLock{}}, fs: f, last: map[string]string{}}
		localReg.stores[key] = s
	}
	s.fs.mu.Lock()
	s.users++
	s.fs.mu.Unlock()
	context.AfterFunc(e.ctx, func() {
		s.fs.mu.Lock()
		s.users--
		s.fs.mu.Unlock()
		time.AfterFunc(localLinger, func() {
			localReg.Lock()
			defer localReg.Unlock()
			s.fs.mu.Lock()
			defer s.fs.mu.Unlock()
			if s.users == 0 && localReg.stores[key] == s {
				delete(localReg.stores, key)
				clear(s.fs.grants)
			}
		})
	})
	e.localFiles = s
	return s
}

// localMay is why e's page can't read (write: write) path, or nil.
func (e *scriptEnv) localMay(path []string, write bool) error {
	p, ok := localPath(path)
	if !ok {
		return errOPFSNone
	}
	if _, _, ok := e.local().fs.may(p, write); !ok {
		return errLocalDenied
	}
	return nil
}

// grant lets the origin have p.
func (f *localFS) grant(p string, dir, write bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	g := f.grants[p]
	f.grants[p] = localGrant{dir: dir, write: write || g.write && g.dir == dir}
}

// may is the grant that lets the origin read p (write: or write it).
func (f *localFS) may(p string, write bool) (root string, dir, ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for at := p; ; at = filepath.Dir(at) {
		if g, has := f.grants[at]; has && (at == p || g.dir) && (g.write || !write) {
			return at, g.dir, true
		}
		if at == "/" || at == "." {
			return "", false, false
		}
	}
}

// in does what do does to the file path names, as a name in a root.
func (f *localFS) in(path []string, write bool, do func(r *os.Root, name string) error) error {
	p, ok := localPath(path)
	if !ok {
		return errOPFSNone
	}
	at, dir, ok := f.may(p, write)
	if !ok {
		return errLocalDenied
	}
	if !dir {
		at = filepath.Dir(at)
	}
	r, err := os.OpenRoot(at)
	if err != nil {
		return localErr(err)
	}
	defer r.Close()
	name, err := filepath.Rel(at, p)
	if err != nil {
		return errOPFSNone
	}
	return localErr(do(r, name))
}

// localErr is err as a page is told of it (never where the file is).
func localErr(err error) error {
	var oe *opfsErr
	switch {
	case err == nil || errors.As(err, &oe):
		return err
	case errors.Is(err, fs.ErrNotExist):
		return errOPFSNone
	case errors.Is(err, fs.ErrPermission):
		return errLocalDenied
	}
	return &opfsErr{"InvalidStateError", "An operation that depends on state cached in an interface object was made but the state had changed since it was read from disk."}
}

func (f *localFS) stat(path []string) (dir, ok bool) {
	f.in(path, false, func(r *os.Root, name string) error {
		st, err := r.Stat(name)
		if err == nil {
			dir, ok = st.IsDir(), st.IsDir() || st.Mode().IsRegular()
		}
		return err
	})
	return dir, ok
}

func (f *localFS) list(path []string) (out []opfsEntry) {
	f.in(path, false, func(r *os.Root, name string) error {
		d, err := r.Open(name)
		if err != nil {
			return err
		}
		defer d.Close()
		es, err := d.ReadDir(-1)
		for _, e := range es {
			n := e.Name()
			if !utf8.ValidString(n) || strings.Contains(n, "\\") {
				continue
			}
			dir, file := e.IsDir(), e.Type().IsRegular()
			if e.Type()&fs.ModeSymlink != 0 {
				if st, err := r.Stat(filepath.Join(name, n)); err == nil { // (it leads somewhere in the folder)
					dir, file = st.IsDir(), st.Mode().IsRegular()
				}
			}
			if dir || file {
				out = append(out, opfsEntry{n, dir})
			}
		}
		return err
	})
	return out
}

func (f *localFS) mkdir(path []string) error {
	return f.in(path, true, func(r *os.Root, name string) error { return r.Mkdir(name, 0o777) })
}

func (f *localFS) create(path []string) error {
	return f.in(path, true, func(r *os.Root, name string) error {
		x, err := r.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
		if err != nil {
			return err
		}
		return x.Close()
	})
}

func (f *localFS) remove(path []string) error {
	return f.in(path, true, func(r *os.Root, name string) error {
		if name == "." {
			return errOPFSMod // (not the folder chosen itself)
		}
		return r.RemoveAll(name)
	})
}

func (f *localFS) rename(from, to []string) error {
	q, ok := localPath(to)
	if !ok {
		return errOPFSMod
	}
	if _, _, ok := f.may(q, true); !ok {
		return errLocalDenied
	}
	return f.in(from, true, func(r *os.Root, name string) error {
		dest, err := filepath.Rel(r.Name(), q)
		if err != nil || !filepath.IsLocal(dest) {
			return errOPFSMod // (between folders chosen apart)
		}
		return r.Rename(name, dest)
	})
}

func (f *localFS) open(path []string) (file opfsFile, mod time.Time, err error) {
	err = f.in(path, false, func(r *os.Root, name string) error {
		x, err := r.Open(name)
		if err != nil {
			return err
		}
		if st, err := x.Stat(); err == nil {
			mod = st.ModTime()
		}
		file = diskFile{x}
		return nil
	})
	return file, mod, err
}

func (f *localFS) usage() int64 { return 0 }

// replace makes data the contents of a file (made, if it isn't there):
// written beside it, then put in its place, so that it's never half
// written.
func (f *localFS) replace(path []string, data []byte) error {
	return f.in(path, true, func(r *os.Root, name string) error {
		mode := fs.FileMode(0o666)
		if st, err := r.Lstat(name); err == nil {
			if !st.Mode().IsRegular() { // a link: what it's to is written
				x, err := r.OpenFile(name, os.O_WRONLY|os.O_TRUNC, 0)
				if err != nil {
					return err
				}
				_, err = x.Write(data)
				return errors.Join(err, x.Close())
			}
			if st.Mode().Perm()&0o200 == 0 {
				return errLocalDenied
			}
			mode = st.Mode().Perm()
		}
		tmp := ""
		var x *os.File
		for i := range 100 {
			var err error
			tmp = name + ".crswap"
			if i > 0 {
				tmp = name + "." + itoa(i) + ".crswap"
			}
			if x, err = r.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode); err == nil {
				break
			} else if !errors.Is(err, fs.ErrExist) {
				return err
			}
		}
		if x == nil {
			return fs.ErrExist
		}
		_, err := bytes.NewReader(data).WriteTo(x)
		err = errors.Join(err, x.Sync(), x.Close())
		if err == nil {
			r.Chmod(tmp, mode) // (as it was, whatever the umask)
			err = r.Rename(tmp, name)
		}
		if err != nil {
			r.Remove(tmp)
		}
		return err
	})
}

// file is the file at path, for a File.
func (f *localFS) file(path []string) (*localFile, error) {
	p, _ := localPath(path)
	var l *localFile
	err := f.in(path, false, func(r *os.Root, name string) error {
		st, err := r.Stat(name)
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() {
			return errOPFSNone
		}
		l = &localFile{path: p, info: st}
		return nil
	})
	return l, err
}

// ---------------------------------------------------- what pages can't have --

// keptFrom says whether p (a folder, if dir) is one no page is to have,
// whatever the user says to: the system's, the folders that hold
// everything, and what programs keep in the user's own (their settings
// and keys, the browser's profile). As browsers do, and a little more.
func keptFrom(p string, dir bool, own string) bool {
	within := func(p, of string) bool { return p == of || strings.HasPrefix(p, strings.TrimSuffix(of, "/")+"/") }
	kept := []string{"/dev", "/sys", "/proc", "/boot", "/etc", "/run/secrets", "/root"}
	if runtime.GOOS == "darwin" {
		kept = append(kept, "/System", "/Library", "/private/etc", "/usr", "/bin", "/sbin")
	}
	if own != "" {
		kept = append(kept, own)
	}
	home, _ := os.UserHomeDir()
	if r, err := filepath.EvalSymlinks(home); err == nil {
		home = r
	}
	if home != "" {
		if rel, err := filepath.Rel(home, p); err == nil && within(p, home) && rel != "." && rel[0] == '.' {
			return true
		}
		if runtime.GOOS == "darwin" {
			kept = append(kept, filepath.Join(home, "Library"))
		}
		if dir && (within(home, p) || slices.Contains([]string{"Desktop", "Documents", "Downloads"}, strings.TrimPrefix(p, home+"/"))) {
			return true
		}
	}
	return p == "/" || slices.ContainsFunc(kept, func(k string) bool {
		// (as it's written, and where it is: macOS's /etc is a link)
		if within(p, k) || dir && within(k, p) {
			return true
		}
		r, err := filepath.EvalSymlinks(k)
		return err == nil && (within(p, r) || dir && within(r, p))
	})
}

// realPath is p with its links followed (its folder's, if there's nothing
// there yet).
func realPath(p string) (string, bool) {
	p = filepath.Clean(p)
	if !filepath.IsAbs(p) {
		return "", false
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r, utf8.ValidString(r)
	}
	d, err := filepath.EvalSymlinks(filepath.Dir(p))
	return filepath.Join(d, filepath.Base(p)), err == nil && utf8.ValidString(p)
}

// startFolder is the folder startIn names.
func startFolder(name string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	sub, ok := map[string]string{"desktop": "Desktop", "documents": "Documents", "downloads": "Downloads", "music": "Music", "pictures": "Pictures", "videos": "Videos"}[name]
	if !ok {
		return ""
	}
	p := filepath.Join(home, sub)
	if name == "videos" && runtime.GOOS == "darwin" {
		p = filepath.Join(home, "Movies")
	}
	if st, err := os.Stat(p); err != nil || !st.IsDir() {
		return ""
	}
	return p
}

// ------------------------------------------------------------ scripts --

// setupPickers gives zscript_opfs.js the user's files.
func (e *scriptEnv) setupPickers(host *js.Object) {
	vm := e.vm
	path := func(v js.Value) ([]string, string, bool) {
		l, _ := idbArg(v).([]any)
		parts := make([]string, len(l))
		for i, x := range l {
			parts[i], _ = x.(string)
		}
		p, ok := localPath(parts)
		return parts, p, ok
	}
	fail := func(name, msg string) js.Value {
		o := vm.NewObject()
		o.Set("failed", js.Str(name))
		o.Set("message", js.Str(msg))
		return o.Value()
	}
	// localState(path, write): "granted" or "prompt".
	host.SetOperation("localState", 2, func(c js.Call) js.Value {
		if s := e.local(); s != nil {
			if _, p, ok := path(c.Arg(0)); ok {
				if _, _, ok := s.fs.may(p, c.Arg(1).Truthy()); ok {
					return js.Str("granted")
				}
			}
		}
		return js.Str("prompt")
	})
	// localAsk(path, dir, write, answered): asks the user, and answers
	// "granted" or "denied"; undefined if the page can't ask now.
	host.SetOperation("localAsk", 4, func(c js.Call) js.Value {
		s := e.local()
		_, p, ok := path(c.Arg(0))
		if s == nil || !ok || e.d == nil || !e.z.activated() {
			return js.Undefined
		}
		dir, write, answered := c.Arg(1).Truthy(), c.Arg(2).Truthy(), c.Arg(3)
		own := e.z.storageDir
		asked := e.z.askFiles(FileAsk{Page: e.z.docOrigin(), Path: p, Folder: dir, Write: write}, func(_ context.Context, got []string) func() {
			state := "denied"
			if len(got) > 0 && !keptFrom(p, dir, own) {
				s.fs.grant(p, dir, write)
				state = "granted"
			}
			return func() { e.call(answered, js.Undefined, js.Str(state)) }
		})
		return js.Bool(asked)
	})
	// localFile(path): a file, as host.userFile takes it.
	host.SetOperation("localFile", 1, func(c js.Call) js.Value {
		s := e.local()
		if s == nil {
			return fail(errLocalDenied.name, errLocalDenied.msg)
		}
		parts, _, _ := path(c.Arg(0))
		l, err := s.fs.file(parts)
		if err != nil {
			var oe *opfsErr
			errors.As(err, &oe)
			return fail(oe.name, oe.msg)
		}
		return e.fileEntries([]chosenFile{newChosen(l, "")}).Object().GetIndex(0)
	})
	// pick(what, options, done): a picker: done has the paths, or what
	// failed. It gives what's wrong at once.
	host.SetOperation("pick", 3, func(c js.Call) js.Value {
		what, o, done := c.Arg(0).String(), c.Arg(1).Object(), c.Arg(2)
		s, z := e.local(), e.z
		switch {
		case s == nil:
			return fail("SecurityError", "Sandboxed or opaque origins aren't allowed to show a file picker.")
		case z.host != nil && !z.sameOriginAsTop():
			return fail("SecurityError", "Cross origin sub frames aren't allowed to show a file picker.")
		case !z.activated():
			return fail("SecurityError", "Must be handling a user gesture to show a file picker.")
		case z.top().choosing != nil:
			return fail("NotAllowedError", "File picker already active.")
		}
		str := func(k string) string {
			if v := o.Get(k); !v.IsUndefined() && !v.IsNull() {
				return v.String()
			}
			return ""
		}
		ask := FileAsk{Page: z.docOrigin(), Folder: what == "directory", Save: what == "save", Multiple: o.Get("multiple").Truthy(), OnlyKinds: o.Get("excludeAcceptAllOption").Truthy(), Name: safeName(str("suggestedName"))}
		if l := o.Get("types").Object(); l != nil {
			for i := range l.Len() {
				t := l.GetIndex(i).Object()
				k := FileKind{Name: t.GetIndex(0).String()}
				for j := 1; j < t.Len(); j++ {
					k.Types = append(k.Types, t.GetIndex(j).String())
				}
				ask.Kinds = append(ask.Kinds, k)
			}
		}
		id, write := str("id"), str("mode") == "readwrite"
		s.fs.mu.Lock()
		if ask.Start = s.last[id]; ask.Start == "" || id == "" && !o.Get("startIn").IsUndefined() {
			if _, p, ok := path(o.Get("startIn")); ok {
				if ask.Start = p; !o.Get("startDir").Truthy() {
					ask.Start = filepath.Dir(p)
				}
			} else if w := startFolder(str("startIn")); w != "" {
				ask.Start = w
			}
		}
		s.fs.mu.Unlock()
		own, fn := z.storageDir, z.top().chooseFn
		z.activeUntil = time.Time{} // (it's used up)
		aborted := func() js.Value { return fail("AbortError", "The user aborted a request.") }
		asked := z.askFiles(ask, func(ctx context.Context, got []string) func() {
			var paths []string
			for {
				paths = nil
				for _, p := range got {
					r, ok := realPath(p)
					if !ok || keptFrom(r, ask.Folder, own) {
						break
					}
					paths = append(paths, r)
				}
				if len(paths) == len(got) || ctx.Err() != nil {
					break
				}
				ask.Refused = true
				got = fn(ctx, ask)
			}
			if ask.Folder && write && len(paths) == 1 &&
				len(fn(ctx, FileAsk{Page: ask.Page, Path: paths[0], Folder: true, Write: true})) == 0 {
				paths = nil
			}
			if ask.Save && len(paths) > 0 {
				f, err := os.OpenFile(paths[0], os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o666)
				if err != nil {
					paths = nil
				} else {
					f.Close()
				}
			}
			return func() {
				if len(paths) == 0 {
					e.call(done, js.Undefined, aborted())
					return
				}
				out := make([]js.Value, len(paths))
				for i, p := range paths {
					s.fs.grant(p, ask.Folder, ask.Save || ask.Folder && write)
					out[i] = vm.ToValue(anys(localParts(p)))
				}
				s.fs.mu.Lock()
				s.last[id] = filepath.Dir(paths[0])
				if ask.Folder {
					s.last[id] = paths[0]
				}
				s.fs.mu.Unlock()
				e.call(done, js.Undefined, vm.NewArray(out...).Value())
			}
		})
		if !asked {
			return aborted() // (there's no way to ask)
		}
		return js.Undefined
	})
}

func anys(l []string) []any {
	out := make([]any, len(l))
	for i, s := range l {
		out[i] = s
	}
	return out
}

// safeName is a page's suggested name for a file, made safe: a plain
// name, not hidden.
func safeName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, strings.ToValidUTF8(s, "_"))
	s = strings.TrimLeft(strings.TrimSpace(s), ".")
	if r := []rune(s); len(r) > 200 {
		s = string(r[len(r)-200:])
	}
	return s
}
