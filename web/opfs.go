package web

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// The origin private file system (navigator.storage.getDirectory): files
// a page keeps for itself, in a directory of its origin's under
// StorageDir, or in memory with none. Every page and worker of an origin
// shares one opfsStore, with its locks. zscript_opfs.js has the handles,
// which are only paths.

// opfsErr is an operation's failure: a DOMException's name and message
// (or a TypeError's).
type opfsErr struct{ name, msg string }

func (e *opfsErr) Error() string { return e.name + ": " + e.msg }

var (
	errOPFSNone = &opfsErr{"NotFoundError", "A requested file or directory could not be found at the time an operation was processed."}
	errOPFSType = &opfsErr{"TypeMismatchError", "The path supplied exists, but was not an entry of requested type."}
	errOPFSBusy = &opfsErr{"NoModificationAllowedError", "An attempt was made to modify an object where modifications are not allowed."}
	errOPFSFull = &opfsErr{"QuotaExceededError", "The operation failed because it would cause the application to exceed its storage quota."}
	errOPFSMod  = &opfsErr{"InvalidModificationError", "The object can not be modified in this way."}
)

// opfsFile is an open file.
type opfsFile interface {
	io.ReaderAt
	io.WriterAt
	io.Closer
	Truncate(size int64) error
	Sync() error
	Size() int64
}

// opfsFS is where a store's files are: paths are names from the root,
// none of them empty, "." or "..", or with a slash.
type opfsFS interface {
	stat(path []string) (dir, ok bool)
	list(path []string) []opfsEntry
	mkdir(path []string) error
	create(path []string) error
	remove(path []string) error // and what's in it
	rename(from, to []string) error
	open(path []string) (opfsFile, time.Time, error)
	usage() int64
}

type opfsEntry struct {
	name string
	dir  bool
}

// ------------------------------------------------------------- in memory --

type memNode struct {
	mu   sync.RWMutex // data's
	kids map[string]*memNode
	data []byte
	mod  time.Time
}

type memFS struct{ root *memNode }

func (m *memFS) at(path []string) *memNode {
	n := m.root
	for _, p := range path {
		if n = n.kids[p]; n == nil {
			return nil
		}
	}
	return n
}

func (m *memFS) stat(path []string) (dir, ok bool) {
	n := m.at(path)
	return n != nil && n.kids != nil, n != nil
}

func (m *memFS) list(path []string) (out []opfsEntry) {
	if n := m.at(path); n != nil {
		for k, x := range n.kids {
			out = append(out, opfsEntry{k, x.kids != nil})
		}
	}
	return out
}

func (m *memFS) put(path []string, n *memNode) error {
	p := m.at(path[:len(path)-1])
	if p == nil || p.kids == nil {
		return errOPFSNone
	}
	p.kids[path[len(path)-1]] = n
	return nil
}

func (m *memFS) mkdir(path []string) error { return m.put(path, &memNode{kids: map[string]*memNode{}}) }
func (m *memFS) create(path []string) error {
	return m.put(path, &memNode{mod: time.Now()})
}

func (m *memFS) remove(path []string) error {
	if len(path) == 0 {
		clear(m.root.kids)
	} else if p := m.at(path[:len(path)-1]); p != nil {
		delete(p.kids, path[len(path)-1])
	}
	return nil
}

func (m *memFS) rename(from, to []string) error {
	n := m.at(from)
	if n == nil {
		return errOPFSNone
	}
	if err := m.put(to, n); err != nil {
		return err
	}
	return m.remove(from)
}

func (m *memFS) open(path []string) (opfsFile, time.Time, error) {
	n := m.at(path)
	if n == nil {
		return nil, time.Time{}, errOPFSNone
	}
	n.mu.RLock()
	defer n.mu.RUnlock()
	return memFile{n}, n.mod, nil
}

func (m *memFS) usage() int64 {
	var sum func(n *memNode) int64
	sum = func(n *memNode) int64 {
		n.mu.RLock()
		t := int64(len(n.data))
		n.mu.RUnlock()
		for _, k := range n.kids {
			t += sum(k)
		}
		return t
	}
	return sum(m.root)
}

type memFile struct{ n *memNode }

func (f memFile) ReadAt(p []byte, off int64) (int, error) {
	f.n.mu.RLock()
	defer f.n.mu.RUnlock()
	if off >= int64(len(f.n.data)) {
		return 0, io.EOF
	}
	k := copy(p, f.n.data[off:])
	if k < len(p) {
		return k, io.EOF
	}
	return k, nil
}

func (f memFile) WriteAt(p []byte, off int64) (int, error) {
	f.n.mu.Lock()
	defer f.n.mu.Unlock()
	if len(p) > 0 && off+int64(len(p)) > int64(len(f.n.data)) {
		f.n.data = resized(f.n.data, off+int64(len(p)))
	}
	f.n.mod = time.Now()
	return copy(f.n.data[min(off, int64(len(f.n.data))):], p), nil
}

func (f memFile) Truncate(size int64) error {
	f.n.mu.Lock()
	defer f.n.mu.Unlock()
	f.n.data, f.n.mod = resized(f.n.data, size), time.Now()
	return nil
}

func (f memFile) Sync() error  { return nil }
func (f memFile) Close() error { return nil }
func (f memFile) Size() int64 {
	f.n.mu.RLock()
	defer f.n.mu.RUnlock()
	return int64(len(f.n.data))
}

// resized is b, size long: cut, or with zeros after it.
func resized(b []byte, size int64) []byte {
	n := int(size)
	if n <= len(b) {
		clear(b[n:])
		return b[:n]
	}
	return append(b, make([]byte, n-len(b))...)
}

// --------------------------------------------------------------- on disk --

// diskFS keeps files under dir, by their names, escaped where a file
// system wouldn't have them (or would take them for another).
type diskFS struct {
	dir string
	key string // its origin's storage key
}

// mark notes whose files they are, beside them (StoredSites).
func (d *diskFS) mark() {
	if _, err := os.Stat(d.dir + originFile); err != nil && d.key != "" {
		os.WriteFile(d.dir+originFile, []byte(d.key), 0o600)
	}
}

// diskName is a name's on disk: %XX for all but plain characters, so
// that names differing in case stay apart where the disk ignores it.
func diskName(s string) string {
	const hexes = "0123456789abcdef"
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' && i > 0 && i < len(s)-1 {
			sb.WriteByte(c)
		} else {
			sb.WriteByte('%')
			sb.WriteByte(hexes[c>>4])
			sb.WriteByte(hexes[c&15])
		}
	}
	if sb.Len() <= 200 {
		return sb.String()
	}
	// Too long for a file's: the name's kept beside it (longName).
	sum := sha256.Sum256([]byte(s))
	return "%long-" + hex.EncodeToString(sum[:])
}

func diskUnname(s string) (string, bool) {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			sb.WriteByte(s[i])
			continue
		}
		if i+2 >= len(s) {
			return "", false
		}
		b, err := hex.DecodeString(s[i+1 : i+3])
		if err != nil {
			return "", false
		}
		sb.WriteByte(b[0])
		i += 2
	}
	return sb.String(), true
}

// longName is where a long name's kept, for the entry at p.
func longName(p string) string { return p + ".name" }

func (d *diskFS) path(path []string) string {
	p := d.dir
	for _, n := range path {
		p = filepath.Join(p, diskName(n))
	}
	return p
}

// named keeps the name of the entry at path, if it's a long one.
func (d *diskFS) named(path []string) {
	if p := d.path(path); strings.HasPrefix(filepath.Base(p), "%long-") {
		os.WriteFile(longName(p), []byte(path[len(path)-1]), 0o600)
	}
}

func (d *diskFS) stat(path []string) (dir, ok bool) {
	st, err := os.Stat(d.path(path))
	if err != nil {
		return len(path) == 0, len(path) == 0
	}
	return st.IsDir(), true
}

func (d *diskFS) list(path []string) (out []opfsEntry) {
	at := d.path(path)
	es, _ := os.ReadDir(at)
	for _, e := range es {
		n := e.Name()
		if strings.HasPrefix(n, "%long-") {
			if strings.HasSuffix(n, ".name") {
				continue
			}
			b, err := os.ReadFile(longName(filepath.Join(at, n)))
			if err != nil {
				continue
			}
			out = append(out, opfsEntry{string(b), e.IsDir()})
		} else if s, ok := diskUnname(n); ok {
			out = append(out, opfsEntry{s, e.IsDir()})
		}
	}
	return out
}

func (d *diskFS) mkdir(path []string) error {
	d.named(path)
	err := os.MkdirAll(d.path(path), 0o700)
	d.mark()
	return err
}

func (d *diskFS) create(path []string) error {
	if err := os.MkdirAll(d.path(path[:len(path)-1]), 0o700); err != nil {
		return err
	}
	d.mark()
	d.named(path)
	f, err := os.OpenFile(d.path(path), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	return f.Close()
}

func (d *diskFS) remove(path []string) error {
	p := d.path(path)
	if len(path) > 0 {
		os.Remove(longName(p))
	}
	return os.RemoveAll(p)
}

func (d *diskFS) rename(from, to []string) error {
	d.named(to)
	err := os.Rename(d.path(from), d.path(to))
	if err == nil {
		os.Remove(longName(d.path(from)))
	}
	return err
}

func (d *diskFS) open(path []string) (opfsFile, time.Time, error) {
	f, err := os.OpenFile(d.path(path), os.O_RDWR, 0)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = errOPFSNone
		}
		return nil, time.Time{}, err
	}
	mod := time.Now()
	if st, err := f.Stat(); err == nil {
		mod = st.ModTime()
	}
	return diskFile{f}, mod, nil
}

func (d *diskFS) usage() (n int64) {
	filepath.WalkDir(d.dir, func(_ string, e os.DirEntry, err error) error {
		if err == nil && e.Type().IsRegular() {
			if st, err := e.Info(); err == nil {
				n += st.Size()
			}
		}
		return nil
	})
	return n
}

type diskFile struct{ *os.File }

func (f diskFile) Size() int64 {
	st, err := f.Stat()
	if err != nil {
		return 0
	}
	return st.Size()
}

// -------------------------------------------------------------- the store --

// opfsLock is who has a file open: one kind at a time.
type opfsLock struct {
	kind string
	n    int
}

type opfsStore struct {
	mu    sync.Mutex
	fs    opfsFS
	quota int64
	used  int64 // since it was opened: what's grown, on what was there
	locks map[string]*opfsLock
}

var opfsReg = struct {
	sync.Mutex
	stores map[string]*opfsStore
}{stores: map[string]*opfsStore{}}

// opfsOf is the store of an origin's: key is its storage key, dir where
// storage is kept (inMemory: for the process's life, or till it's
// forgotten).
func opfsOf(dir, key string) *opfsStore {
	opfsReg.Lock()
	defer opfsReg.Unlock()
	id := dir + "\x00" + key
	s := opfsReg.stores[id]
	if s == nil {
		s = &opfsStore{locks: map[string]*opfsLock{}, quota: int64(originQuota(dir))}
		if inMemory(dir) {
			s.fs = &memFS{&memNode{kids: map[string]*memNode{}}}
			s.quota = min(s.quota, 1<<30) // (it's in memory)
		} else {
			sum := sha256.Sum256([]byte(key))
			s.fs = &diskFS{filepath.Join(dir, "opfs", hex.EncodeToString(sum[:16])), key}
		}
		s.used = s.fs.usage()
		opfsReg.stores[id] = s
	}
	return s
}

func opfsUsage(dir, key string) float64 {
	if key == "" {
		return 0
	}
	s := opfsOf(dir, key)
	s.mu.Lock()
	defer s.mu.Unlock()
	return float64(s.used)
}

// room takes n more bytes of the quota, if there are.
func (s *opfsStore) room(n int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n > 0 && s.used+n > s.quota {
		return false
	}
	s.used = max(0, s.used+n)
	return true
}

func lockKey(path []string) string { return strings.Join(path, "/") }

// take locks a file as kind: "readwrite" is one's alone, others are
// shared with their like. What's locked isn't removed or moved, nor
// what it's in.
func (s *opfsStore) take(path []string, kind string) bool {
	k := lockKey(path)
	l := s.locks[k]
	if l == nil {
		s.locks[k] = &opfsLock{kind, 1}
		return true
	}
	if l.kind != kind || kind == "readwrite" {
		return false
	}
	l.n++
	return true
}

func (s *opfsStore) release(path []string) {
	k := lockKey(path)
	if l := s.locks[k]; l != nil {
		if l.n--; l.n <= 0 {
			delete(s.locks, k)
		}
	}
}

// busy says whether something at path or under it is open.
func (s *opfsStore) busy(path []string) bool {
	k := lockKey(path)
	for l := range s.locks {
		if l == k || k == "" || strings.HasPrefix(l, k+"/") {
			return true
		}
	}
	return false
}

// get is getFileHandle and getDirectoryHandle: the entry's there after,
// of the kind asked for.
func (s *opfsStore) get(path []string, dir, create bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(path) > 0 {
		if d, ok := s.fs.stat(path[:len(path)-1]); !ok || !d {
			return errOPFSNone
		}
	}
	d, ok := s.fs.stat(path)
	switch {
	case ok && d != dir:
		return errOPFSType
	case ok:
		return nil
	case !create:
		return errOPFSNone
	case dir:
		return s.fs.mkdir(path)
	}
	return s.fs.create(path)
}

func (s *opfsStore) list(path []string) ([]opfsEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d, ok := s.fs.stat(path); !ok || !d {
		return nil, errOPFSNone
	}
	l := s.fs.list(path)
	slices.SortFunc(l, func(a, b opfsEntry) int { return cmp.Compare(a.name, b.name) })
	return l, nil
}

func (s *opfsStore) remove(path []string, recursive bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy(path) {
		return errOPFSBusy
	}
	d, ok := s.fs.stat(path)
	if !ok {
		return errOPFSNone
	}
	// (the root's emptied, and stays)
	if d && !recursive && len(path) > 0 && len(s.fs.list(path)) > 0 {
		return errOPFSMod
	}
	if err := s.fs.remove(path); err != nil {
		return err
	}
	s.used = s.fs.usage()
	return nil
}

// move renames a file, over what's there.
func (s *opfsStore) move(from, to []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.busy(from) {
		return errOPFSBusy
	}
	if d, ok := s.fs.stat(from); !ok || d {
		return errOPFSNone
	}
	if d, ok := s.fs.stat(to[:len(to)-1]); !ok || !d {
		return errOPFSNone
	}
	if lockKey(from) == lockKey(to) {
		return nil
	}
	if d, ok := s.fs.stat(to); ok && d {
		return errOPFSMod
	}
	if s.busy(to) {
		return errOPFSBusy
	}
	if err := s.fs.rename(from, to); err != nil {
		return err
	}
	s.used = s.fs.usage()
	return nil
}

// read is a file's bytes and when it last changed.
func (s *opfsStore) read(path []string) ([]byte, time.Time, error) {
	s.mu.Lock()
	if d, ok := s.fs.stat(path); !ok || d {
		s.mu.Unlock()
		return nil, time.Time{}, errOPFSNone
	}
	f, mod, err := s.fs.open(path)
	s.mu.Unlock()
	if err != nil {
		return nil, mod, err
	}
	defer f.Close()
	b := make([]byte, f.Size())
	n, err := f.ReadAt(b, 0)
	if err == io.EOF {
		err = nil
	}
	return b[:n], mod, err
}

// opfsOpen is a file a script has open: a writable stream's, writing to
// data till it's closed, or an access handle's, straight to file.
type opfsOpen struct {
	s      *opfsStore
	path   []string
	stream bool
	mode   string
	data   []byte
	file   opfsFile
	once   sync.Once
	stop   func() bool
}

// open opens a file as a stream (keep: with what it has) or an access
// handle, in a mode, until it's closed or ctx is done.
func (s *opfsStore) open(ctx context.Context, path []string, stream, keep bool, mode string) (*opfsOpen, error) {
	s.mu.Lock()
	kind := mode
	if stream {
		kind = "stream " + mode
		if mode == "exclusive" {
			kind = "readwrite"
		}
	}
	if !s.take(path, kind) {
		s.mu.Unlock()
		if stream {
			return nil, errOPFSBusy
		}
		return nil, &opfsErr{"NoModificationAllowedError", "Access Handles cannot be created if there is another open Access Handle or Writable stream associated with the same file."}
	}
	if d, ok := s.fs.stat(path); !ok || d {
		s.release(path)
		s.mu.Unlock()
		return nil, errOPFSNone
	}
	o := &opfsOpen{s: s, path: path, stream: stream, mode: mode}
	var err error
	if !stream {
		o.file, _, err = s.fs.open(path)
	}
	s.mu.Unlock()
	if err == nil && stream && keep {
		o.data, _, err = s.read(path)
	}
	if err != nil {
		o.close()
		return nil, err
	}
	o.stop = context.AfterFunc(ctx, o.close)
	return o, nil
}

// hold locks path, whatever's there, till it's closed or ctx is done.
func (s *opfsStore) hold(ctx context.Context, path []string) (*opfsOpen, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.take(path, "readwrite") {
		return nil, errOPFSBusy
	}
	o := &opfsOpen{s: s, path: path}
	o.stop = context.AfterFunc(ctx, o.close)
	return o, nil
}

// close closes it and lets others have the file; a stream's data goes.
func (o *opfsOpen) close() {
	o.once.Do(func() {
		if o.file != nil {
			o.file.Close()
		}
		o.data = nil
		o.s.mu.Lock()
		o.s.release(o.path)
		o.s.mu.Unlock()
		if o.stop != nil {
			o.stop()
		}
	})
}

// commit makes a stream's data the file's, and closes it.
func (o *opfsOpen) commit() error {
	defer o.close()
	o.s.mu.Lock()
	defer o.s.mu.Unlock()
	if f, ok := o.s.fs.(interface{ replace([]string, []byte) error }); ok {
		if d, _ := o.s.fs.stat(o.path); d {
			return errOPFSNone
		}
		return f.replace(o.path, o.data)
	}
	if d, ok := o.s.fs.stat(o.path); !ok || d {
		// (removed meanwhile, or its directory: it's made again if it can)
		if p, ok := o.s.fs.stat(o.path[:len(o.path)-1]); d || !ok || !p {
			return errOPFSNone
		}
		if err := o.s.fs.create(o.path); err != nil {
			return err
		}
	}
	f, _, err := o.s.fs.open(o.path)
	if err != nil {
		return err
	}
	defer f.Close()
	grow := int64(len(o.data)) - f.Size()
	if grow > 0 && o.s.used+grow > o.s.quota {
		return errOPFSFull
	}
	if err := f.Truncate(int64(len(o.data))); err != nil {
		return err
	}
	if _, err := f.WriteAt(o.data, 0); err != nil {
		return err
	}
	o.s.used = max(0, o.s.used+grow)
	return nil
}

// maxStream is the most a stream writes: it's in memory till it's closed.
const maxStream = 4 << 30

func (o *opfsOpen) size() int64 {
	if o.stream {
		return int64(len(o.data))
	}
	return o.file.Size()
}

// write writes b at at, making the file longer if it must.
func (o *opfsOpen) write(b []byte, at int64) error {
	if at < 0 || at > math.MaxInt64-int64(len(b)) {
		return errOPFSFull
	}
	end, size := at+int64(len(b)), o.size()
	if o.stream {
		if end > min(o.s.quota, maxStream) {
			return errOPFSFull
		}
		if end > size {
			o.data = resized(o.data, end)
		}
		copy(o.data[at:], b)
		return nil
	}
	if end > size && !o.s.room(end-size) {
		return errOPFSFull
	}
	_, err := o.file.WriteAt(b, at)
	return err
}

func (o *opfsOpen) truncate(size int64) error {
	old := o.size()
	if size < 0 || size-old > o.s.quota || o.stream && size > maxStream {
		return errOPFSFull
	}
	if o.stream {
		o.data = resized(o.data, size)
		return nil
	}
	if !o.s.room(size - old) {
		return errOPFSFull
	}
	return o.file.Truncate(size)
}
