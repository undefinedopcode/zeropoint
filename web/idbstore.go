package web

// IndexedDB's databases, shared by every runtime in the process (each
// window's, its frames', its workers'): an origin's databases, their
// object stores and indexes, their records (keyed by the order-keeping
// encoding the scripts' side makes of a key, so keys compare as plain
// strings), and their values as structured-clone packets, made again in
// the runtime that reads them. The scripts' side (zscript_idb.js) has
// the API's objects, requests and events; here are what connections and
// transactions there are, which may start when (as the spec schedules
// them), the open and delete requests waiting for each other, and the
// changes a transaction made, put back when it aborts.

import (
	"encoding/json"
	"math"
	"slices"
	"sort"
	"strconv"
	"sync"
)

// idbBackend keeps databases beyond the process: loaded when an origin's
// first used, saved when a transaction commits (or a database is
// deleted). The one there is keeps nothing.
type idbBackend interface {
	load(origin string) map[string]*idbDB
	save(origin string, db *idbDB)
}

type idbMemory struct{}

func (idbMemory) load(string) map[string]*idbDB { return nil }
func (idbMemory) save(string, *idbDB)           {}

var idbReg struct {
	sync.Mutex
	backend idbBackend
	// out are the events for runtimes' scripts, posted once the lock's
	// let go (posting wakes their engines).
	out     []func()
	origins map[string]*idbOrigin
	conns   map[uint64]*idbConn
	txs     map[uint64]*idbTx
	next    uint64
}

type idbOrigin struct {
	key string
	dbs map[string]*idbDB
}

// idbDB is a database, or the name of one that doesn't exist (yet): its
// queue of open and delete requests is kept either way.
type idbDB struct {
	origin  *idbOrigin
	name    string
	version float64
	exists  bool
	stores  map[string]*idbObjStore
	nextID  int
	conns   []*idbConn
	txs     []*idbTx // unfinished, in the order they were made
	queue   []*idbOpenReq
	cur     *idbOpenReq // the request being run
}

type idbObjStore struct {
	id      int
	name    string
	keyPath string // as JSON: null, a string or an array of them
	autoInc bool
	gen     float64 // the key generator's current number
	recs    []idbRec
	indexes map[string]*idbIndex
	// dropped are the indexes an upgrade deleted, kept till it ends:
	// its requests made before the deletion still put to them.
	dropped []*idbIndex
}

type idbRec struct {
	key string
	val *packet
}

type idbIndex struct {
	id      int
	name    string
	keyPath string
	unique  bool
	multi   bool
	ents    []idbEnt // by key, then primary key
}

type idbEnt struct{ key, pk string }

// idbConn is a connection (an IDBDatabase), in env's runtime.
type idbConn struct {
	id           uint64
	db           *idbDB
	env          *scriptEnv
	closePending bool
}

// idbTx modes.
const (
	idbReadOnly = iota
	idbReadWrite
	idbVersionChange
)

type idbTx struct {
	id      uint64
	conn    *idbConn
	mode    int
	scope   map[string]bool
	started bool
	done    bool
	// The changes' undoing: each store as it was before the transaction
	// first changed it, or (an upgrade's) the whole database.
	before   map[*idbObjStore]*idbObjStore
	dbBefore *idbDB
	deleted  []*idbObjStore // the stores an upgrade deleted
}

// idbOpenReq is an open (or delete, del) request waiting its turn.
type idbOpenReq struct {
	env     *scriptEnv
	id      float64 // the request's, in its runtime
	del     bool
	version float64 // asked for (0: none)
	newV    float64
	oldV    float64
	phase   int
	waiting map[*idbConn]bool // versionchange events not yet fired
	tx      *idbTx
}

const (
	idbPhaseVC = iota + 1
	idbPhaseClose
	idbPhaseUpgrade
)

// The range's bounds ("" unbounded; keys are never empty).
type idbRange struct {
	lo, hi         string
	loOpen, hiOpen bool
}

func (r idbRange) has(k string) bool {
	if r.lo != "" && (k < r.lo || r.loOpen && k == r.lo) {
		return false
	}
	if r.hi != "" && (k > r.hi || r.hiOpen && k == r.hi) {
		return false
	}
	return true
}

// idbHit is a record found: its key (an index's, or the primary key),
// primary key and value.
type idbHit struct {
	key, pk string
	val     *packet
}

// Cursor directions.
const (
	idbNext = iota
	idbNextUnique
	idbPrev
	idbPrevUnique
)

// idbUnlock lets go of the databases' lock, then posts the events
// queued under it.
func idbUnlock() {
	out := idbReg.out
	idbReg.out = nil
	idbReg.Unlock()
	for _, f := range out {
		f()
	}
}

// notify queues an event for e's scripts (posted by idbUnlock): kind and
// its arguments, then after (if any) in e's runtime.
func (e *scriptEnv) notify(after func(), kind string, args ...any) {
	idbReg.out = append(idbReg.out, func() { e.idbNotify(after, kind, args...) })
}

func idbOriginFor(key string) *idbOrigin {
	if idbReg.origins == nil {
		idbReg.origins = map[string]*idbOrigin{}
		idbReg.conns = map[uint64]*idbConn{}
		idbReg.txs = map[uint64]*idbTx{}
		if idbReg.backend == nil {
			idbReg.backend = idbMemory{}
		}
	}
	o := idbReg.origins[key]
	if o == nil {
		o = &idbOrigin{key: key, dbs: idbReg.backend.load(key)}
		if o.dbs == nil {
			o.dbs = map[string]*idbDB{}
		}
		for _, db := range o.dbs {
			db.origin = o
		}
		idbReg.origins[key] = o
	}
	return o
}

func (o *idbOrigin) db(name string) *idbDB {
	d := o.dbs[name]
	if d == nil {
		d = &idbDB{origin: o, name: name, stores: map[string]*idbObjStore{}}
		o.dbs[name] = d
	}
	return d
}

func idbNextID() uint64 {
	idbReg.next++
	return idbReg.next
}

// ------------------------------------------------- open and delete --

// idbOpen queues an open request (version 0: none given) or a delete.
func idbOpen(e *scriptEnv, origin, name string, version float64, reqID float64, del bool) {
	idbReg.Lock()
	defer idbUnlock()
	db := idbOriginFor(origin).db(name)
	db.queue = append(db.queue, &idbOpenReq{env: e, id: reqID, del: del, version: version})
	db.pump()
}

// pump runs the queued requests while none is waiting.
func (db *idbDB) pump() {
	for db.cur == nil && len(db.queue) > 0 {
		r := db.queue[0]
		db.queue[0] = nil // (the array mustn't keep its window)
		db.queue = db.queue[1:]
		db.cur = r
		db.begin(r)
	}
}

func (db *idbDB) begin(r *idbOpenReq) {
	r.oldV = db.version
	if r.del {
		if !db.exists {
			r.env.notify(nil, "deleted", r.id, 0.0)
			db.cur = nil
			return
		}
		r.newV = -1
		db.versionChange(r)
		return
	}
	v := r.version
	if v == 0 {
		v = math.Max(db.version, 1)
	}
	if db.exists && v < db.version {
		r.env.notify(nil, "openError", r.id, "VersionError", "The requested version ("+idbNum(v)+") is less than the existing version ("+idbNum(db.version)+").")
		db.cur = nil
		return
	}
	if db.exists && v == db.version {
		c := db.newConn(r.env)
		r.env.notify(nil, "opened", r.id, float64(c.id), db.version, db.schema())
		db.cur = nil
		return
	}
	r.newV = v
	db.versionChange(r)
}

func idbNum(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }

func (db *idbDB) newConn(e *scriptEnv) *idbConn {
	c := &idbConn{id: idbNextID(), db: db, env: e}
	db.conns = append(db.conns, c)
	idbReg.conns[c.id] = c
	return c
}

// versionChange fires versionchange at the database's other open
// connections, then waits for them to close.
func (db *idbDB) versionChange(r *idbOpenReq) {
	r.phase = idbPhaseVC
	r.waiting = map[*idbConn]bool{}
	var newV any = r.newV
	if r.del {
		newV = nil
	}
	for _, c := range db.conns {
		if c.closePending {
			continue
		}
		r.waiting[c] = true
		c.env.notify(func() {
			idbReg.Lock()
			defer idbUnlock()
			delete(r.waiting, c)
			db.advance()
		}, "versionchange", float64(c.id), db.version, newV)
	}
	db.advance()
}

// closed says whether c is closed: close() was called and its
// transactions are over.
func (c *idbConn) closed() bool {
	if !c.closePending {
		return false
	}
	for _, t := range c.db.txs {
		if t.conn == c {
			return false
		}
	}
	return true
}

// advance moves the running request on when what it waits for is done.
func (db *idbDB) advance() {
	// Closed connections are gone (and with them what they hold of their
	// window).
	kept := db.conns[:0]
	for _, c := range db.conns {
		if !c.closed() {
			kept = append(kept, c)
		} else {
			delete(idbReg.conns, c.id)
		}
	}
	for i := len(kept); i < len(db.conns); i++ {
		db.conns[i] = nil
	}
	db.conns = kept
	r := db.cur
	if r == nil {
		return
	}
	var newV any = r.newV
	if r.del {
		newV = nil
	}
	if r.phase == idbPhaseVC {
		if len(r.waiting) > 0 {
			return
		}
		r.phase = idbPhaseClose
		if len(db.conns) > 0 {
			r.env.notify(nil, "blocked", r.id, r.oldV, newV)
		}
	}
	if r.phase != idbPhaseClose || len(db.conns) > 0 {
		return
	}
	if r.del {
		db.exists, db.version, db.stores = false, 0, map[string]*idbObjStore{}
		idbReg.backend.save(db.origin.key, db)
		r.env.notify(nil, "deleted", r.id, r.oldV)
		db.cur = nil
		db.pump()
		return
	}
	r.phase = idbPhaseUpgrade
	before := db.copy()
	db.version, db.exists = r.newV, true
	c := db.newConn(r.env)
	t := &idbTx{id: idbNextID(), conn: c, mode: idbVersionChange, started: true, dbBefore: before}
	idbReg.txs[t.id] = t
	db.txs = append(db.txs, t)
	r.tx = t
	r.env.notify(nil, "upgrade", r.id, float64(c.id), float64(t.id), r.oldV, r.newV, db.schema())
}

// copy is the database's state, for undoing an upgrade.
func (db *idbDB) copy() *idbDB {
	d := &idbDB{version: db.version, exists: db.exists, nextID: db.nextID, stores: map[string]*idbObjStore{}}
	for k, s := range db.stores {
		d.stores[k] = s.copy()
		d.stores[k].id = s.id
	}
	return d
}

func (s *idbObjStore) copy() *idbObjStore {
	c := *s
	c.recs = append([]idbRec(nil), s.recs...)
	c.dropped = nil
	c.indexes = make(map[string]*idbIndex, len(s.indexes))
	for k, ix := range s.indexes {
		x := *ix
		x.ents = append([]idbEnt(nil), ix.ents...)
		c.indexes[k] = &x
	}
	return &c
}

// schema is the database's object stores and indexes, as JSON.
func (db *idbDB) schema() string {
	type ixJ struct {
		ID      int             `json:"id"`
		Name    string          `json:"name"`
		KeyPath json.RawMessage `json:"keyPath"`
		Unique  bool            `json:"unique"`
		Multi   bool            `json:"multiEntry"`
	}
	type stJ struct {
		ID      int             `json:"id"`
		Name    string          `json:"name"`
		KeyPath json.RawMessage `json:"keyPath"`
		AutoInc bool            `json:"autoIncrement"`
		Indexes []ixJ           `json:"indexes"`
	}
	out := []stJ{}
	for _, s := range db.stores {
		st := stJ{ID: s.id, Name: s.name, KeyPath: json.RawMessage(s.keyPath), AutoInc: s.autoInc, Indexes: []ixJ{}}
		for _, ix := range s.indexes {
			st.Indexes = append(st.Indexes, ixJ{ID: ix.id, Name: ix.name, KeyPath: json.RawMessage(ix.keyPath), Unique: ix.unique, Multi: ix.multi})
		}
		out = append(out, st)
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// idbDatabases is the origin's databases: names and versions.
func idbDatabases(origin string) [][2]any {
	idbReg.Lock()
	defer idbUnlock()
	o := idbOriginFor(origin)
	var out [][2]any
	for name, db := range o.dbs {
		v := db.version
		if r := db.cur; r != nil && r.phase == idbPhaseUpgrade {
			v = r.oldV // (an upgrade's version isn't there till it's done)
		}
		if db.exists && v > 0 {
			out = append(out, [2]any{name, v})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0].(string) < out[j][0].(string) })
	return out
}

// idbClose is a connection's close(): pending till its transactions end.
func idbClose(e *scriptEnv, id uint64) {
	idbReg.Lock()
	defer idbUnlock()
	c := idbReg.conns[id]
	if c == nil || c.env != e {
		return
	}
	c.closePending = true
	c.db.advance()
}

// ---------------------------------------------------- transactions --

// idbTxNew makes a transaction on connection id over the stores named.
func idbTxNew(e *scriptEnv, id uint64, mode int, scope []string) uint64 {
	idbReg.Lock()
	defer idbUnlock()
	c := idbReg.conns[id]
	if c == nil || c.env != e {
		return 0
	}
	t := &idbTx{id: idbNextID(), conn: c, mode: mode, scope: map[string]bool{}}
	for _, s := range scope {
		t.scope[s] = true
	}
	idbReg.txs[t.id] = t
	c.db.txs = append(c.db.txs, t)
	c.db.schedule()
	return t.id
}

// schedule starts the transactions that may start: one may once no
// transaction made before it whose scope overlaps its is unfinished,
// unless both only read.
func (db *idbDB) schedule() {
	for i, t := range db.txs {
		if t.started {
			continue
		}
		ok := true
		for _, u := range db.txs[:i] {
			if u.mode == idbVersionChange || (u.mode != idbReadOnly || t.mode != idbReadOnly) && overlaps(u.scope, t.scope) {
				ok = false
				break
			}
		}
		if ok {
			t.started = true
			t.conn.env.notify(nil, "txStart", float64(t.id))
		}
	}
}

func overlaps(a, b map[string]bool) bool {
	for k := range a {
		if b[k] {
			return true
		}
	}
	return false
}

// idbTxEnd commits or aborts a transaction (its changes undone).
func idbTxEnd(e *scriptEnv, id uint64, commit bool) {
	idbReg.Lock()
	defer idbUnlock()
	t := idbReg.txs[id]
	if t == nil || t.conn.env != e {
		return
	}
	t.end(commit)
}

func (t *idbTx) end(commit bool) {
	if t.done {
		return
	}
	t.done = true
	delete(idbReg.txs, t.id)
	db := t.conn.db
	if !commit {
		t.undo()
	}
	for i, u := range db.txs {
		if u == t {
			db.txs = slices.Delete(db.txs, i, i+1) // (clearing the end)
			break
		}
	}
	if commit && (t.before != nil || t.dbBefore != nil) {
		idbReg.backend.save(db.origin.key, db)
	}
	if t.mode == idbVersionChange {
		for _, s := range db.stores {
			s.dropped = nil
		}
		if !commit {
			t.conn.closePending = true
		}
		if r := db.cur; r != nil && r.tx == t {
			db.cur = nil
		}
	}
	db.schedule()
	db.advance()
	db.pump()
}

func (t *idbTx) undo() {
	db := t.conn.db
	if b := t.dbBefore; b != nil {
		// The stores as they were, the same ones (their ids are the
		// scripts' handles').
		byID := map[int]*idbObjStore{}
		for _, s := range db.stores {
			byID[s.id] = s
		}
		for _, s := range t.deleted {
			byID[s.id] = s
		}
		stores := map[string]*idbObjStore{}
		for name, old := range b.stores {
			s := byID[old.id]
			if s == nil {
				s = old
			} else {
				*s = *old
			}
			stores[name] = s
		}
		db.stores, db.version, db.exists, db.nextID = stores, b.version, b.exists, b.nextID
		return
	}
	for s, old := range t.before {
		*s = *old
	}
}

// touch keeps s as it is, before t first changes it.
func (t *idbTx) touch(s *idbObjStore) {
	if t.dbBefore != nil {
		return
	}
	if t.before == nil {
		t.before = map[*idbObjStore]*idbObjStore{}
	}
	if t.before[s] == nil {
		t.before[s] = s.copy()
	}
}

// ------------------------------------------------------- the data --

// idbTxFor is transaction id, if it's e's and running.
func idbTxFor(e *scriptEnv, id uint64) *idbTx {
	t := idbReg.txs[id]
	if t == nil || t.done || t.conn.env != e {
		return nil
	}
	return t
}

// store is the transaction's object store of id (one an upgrade
// deleted, too: requests made before keep to it).
func (t *idbTx) store(id int) *idbObjStore {
	for _, s := range t.conn.db.stores {
		if s.id == id {
			return s
		}
	}
	for _, s := range t.deleted {
		if s.id == id {
			return s
		}
	}
	return nil
}

// index is s's index of id.
func (s *idbObjStore) index(id int) *idbIndex {
	for _, ix := range s.indexes {
		if ix.id == id {
			return ix
		}
	}
	for _, ix := range s.dropped {
		if ix.id == id {
			return ix
		}
	}
	return nil
}

// genKey is the next key of s's generator (false: none's left).
func (t *idbTx) genKey(s *idbObjStore) (float64, bool) {
	if s.gen == 0 {
		s.gen = 1
	}
	if s.gen > 1<<53 {
		return 0, false
	}
	t.touch(s)
	k := s.gen
	s.gen++
	if k == 1<<53 {
		s.gen = idbGenSpent
	}
	return k, true
}

// idbGenSpent is a key generator's number once it's past 2^53 (2^53+1
// isn't a float64).
const idbGenSpent = 1<<53 + 2

// idbKeyNumber is the number a key is, if it's one.
func idbKeyNumber(k string) (float64, bool) {
	if len(k) != 17 || k[0] != '1' {
		return 0, false
	}
	u, err := strconv.ParseUint(k[1:], 16, 64)
	if err != nil {
		return 0, false
	}
	if u&(1<<63) != 0 {
		u &^= 1 << 63
	} else {
		u = ^u
	}
	return math.Float64frombits(u), true
}

func (s *idbObjStore) find(key string) (int, bool) {
	i := sort.Search(len(s.recs), func(i int) bool { return s.recs[i].key >= key })
	return i, i < len(s.recs) && s.recs[i].key == key
}

// value is record pk's value (nil: there's none).
func (s *idbObjStore) value(pk string) *packet {
	if i, ok := s.find(pk); ok {
		return s.recs[i].val
	}
	return nil
}

func (ix *idbIndex) find(key, pk string) (int, bool) {
	i := sort.Search(len(ix.ents), func(i int) bool {
		e := ix.ents[i]
		return e.key > key || e.key == key && e.pk >= pk
	})
	return i, i < len(ix.ents) && ix.ents[i].key == key && ix.ents[i].pk == pk
}

// put stores a record (its index keys given by index name), "" or the
// error's name.
func (t *idbTx) put(s *idbObjStore, key string, val *packet, ixKeys map[int][]string, noOverwrite bool) string {
	i, had := s.find(key)
	if had && noOverwrite {
		return "ConstraintError"
	}
	// Unique indexes first: the record goes in whole or not at all.
	for id, keys := range ixKeys {
		ix := s.index(id)
		if ix == nil || !ix.unique {
			continue
		}
		for _, k := range keys {
			j := sort.Search(len(ix.ents), func(j int) bool { return ix.ents[j].key >= k })
			for ; j < len(ix.ents) && ix.ents[j].key == k; j++ {
				if ix.ents[j].pk != key {
					return "ConstraintError"
				}
			}
		}
	}
	t.touch(s)
	if s.autoInc {
		if n, ok := idbKeyNumber(key); ok && n >= s.gen {
			if n >= 1<<53 {
				s.gen = idbGenSpent
			} else {
				s.gen = math.Floor(n) + 1
			}
		}
	}
	if had {
		s.unindex(key)
		s.recs[i].val = val
	} else {
		s.recs = append(s.recs, idbRec{})
		copy(s.recs[i+1:], s.recs[i:])
		s.recs[i] = idbRec{key: key, val: val}
	}
	for id, keys := range ixKeys {
		if ix := s.index(id); ix != nil {
			for _, k := range keys {
				ix.add(k, key)
			}
		}
	}
	return ""
}

func (ix *idbIndex) add(k, pk string) {
	j, there := ix.find(k, pk)
	if there {
		return
	}
	ix.ents = append(ix.ents, idbEnt{})
	copy(ix.ents[j+1:], ix.ents[j:])
	ix.ents[j] = idbEnt{key: k, pk: pk}
}

// unindex takes record pk out of s's indexes.
func (s *idbObjStore) unindex(pk string) {
	for _, ix := range s.indexes {
		kept := ix.ents[:0]
		for _, e := range ix.ents {
			if e.pk != pk {
				kept = append(kept, e)
			}
		}
		ix.ents = kept
	}
}

// deleteRange deletes s's records in r.
func (t *idbTx) deleteRange(s *idbObjStore, r idbRange) {
	gone := map[string]bool{}
	kept := []idbRec{}
	for _, rec := range s.recs {
		if r.has(rec.key) {
			gone[rec.key] = true
		} else {
			kept = append(kept, rec)
		}
	}
	if len(gone) == 0 {
		return
	}
	t.touch(s)
	s.recs = kept
	for _, ix := range s.indexes {
		ents := []idbEnt{}
		for _, e := range ix.ents {
			if !gone[e.pk] {
				ents = append(ents, e)
			}
		}
		ix.ents = ents
	}
}

func (t *idbTx) clear(s *idbObjStore) {
	t.touch(s)
	s.recs = nil
	for _, ix := range s.indexes {
		ix.ents = nil
	}
}

// idbSource is a store's records, or an index's entries, as (key,
// primary key) pairs in order.
type idbSource struct {
	s  *idbObjStore
	ix *idbIndex
}

func (src idbSource) n() int {
	if src.ix != nil {
		return len(src.ix.ents)
	}
	return len(src.s.recs)
}

func (src idbSource) at(i int) (string, string) {
	if src.ix != nil {
		e := src.ix.ents[i]
		return e.key, e.pk
	}
	k := src.s.recs[i].key
	return k, k
}

func (src idbSource) hit(i int, values bool) idbHit {
	k, pk := src.at(i)
	h := idbHit{key: k, pk: pk}
	if values {
		if src.ix == nil {
			h.val = src.s.recs[i].val
		} else {
			h.val = src.s.value(pk)
		}
	}
	return h
}

// The infinities of primary keys, around every key there is.
const (
	idbLeast = ""
	idbMost  = "\x7f"
)

// first is the first entry at or after (k, pk) (after, if open).
func (src idbSource) first(k, pk string, open bool) int {
	return sort.Search(src.n(), func(i int) bool {
		ek, ep := src.at(i)
		if ek != k {
			return ek > k
		}
		if open {
			return ep > pk
		}
		return ep >= pk
	})
}

// last is the last entry at or before (k, pk) (before, if open); -1
// when there's none.
func (src idbSource) last(k, pk string, open bool) int {
	return sort.Search(src.n(), func(i int) bool {
		ek, ep := src.at(i)
		if ek != k {
			return ek > k
		}
		if open {
			return ep >= pk
		}
		return ep > pk
	}) - 1
}

// idbBound is a position an entry must be past: (key, primary key),
// open or not.
type idbBound struct {
	k, pk string
	open  bool
}

// beyond says whether b is a bound further on than c (going forward:
// larger; back: smaller).
func (b idbBound) beyond(c idbBound, fwd bool) bool {
	if b.k != c.k {
		return b.k > c.k == fwd
	}
	if b.pk != c.pk {
		return b.pk > c.pk == fwd
	}
	return b.open && !c.open
}

// idbIter is a cursor's state as iterating takes it (the spec's
// "iterate a cursor"): the position it's at (none, at first), what
// continue() asked for (key, and primary key), and the step count.
type idbIter struct {
	dir        int
	rng        idbRange
	pos, osPos string // "": not yet anywhere
	key, pk    string // "": none
	count      int
}

// iterate moves a cursor over src; false when it's run out.
func (src idbSource) iterate(it *idbIter) (idbHit, bool) {
	fwd := it.dir == idbNext || it.dir == idbNextUnique
	unique := it.dir == idbNextUnique || it.dir == idbPrevUnique
	pos, osPos, key, pk := it.pos, it.osPos, it.key, it.pk
	var h idbHit
	for n := max(it.count, 1); n > 0; n-- {
		var bs []idbBound
		if fwd {
			if it.rng.lo != "" {
				bs = append(bs, idbBound{it.rng.lo, idbLeast, false})
				if it.rng.loOpen {
					bs[len(bs)-1] = idbBound{it.rng.lo, idbMost, true}
				}
			}
			if key != "" {
				if pk != "" {
					bs = append(bs, idbBound{key, pk, false})
				} else {
					bs = append(bs, idbBound{key, idbLeast, false})
				}
			}
			if pos != "" {
				if src.ix != nil && !unique {
					bs = append(bs, idbBound{pos, osPos, true})
				} else {
					bs = append(bs, idbBound{pos, idbMost, true})
				}
			}
		} else {
			if it.rng.hi != "" {
				bs = append(bs, idbBound{it.rng.hi, idbMost, false})
				if it.rng.hiOpen {
					bs[len(bs)-1] = idbBound{it.rng.hi, idbLeast, true}
				}
			}
			if key != "" {
				if pk != "" {
					bs = append(bs, idbBound{key, pk, false})
				} else {
					bs = append(bs, idbBound{key, idbMost, false})
				}
			}
			if pos != "" {
				if src.ix != nil && !unique {
					bs = append(bs, idbBound{pos, osPos, true})
				} else {
					bs = append(bs, idbBound{pos, idbLeast, true})
				}
			}
		}
		var i int
		if fwd {
			b := idbBound{"", idbLeast, false}
			for _, c := range bs {
				if c.beyond(b, true) {
					b = c
				}
			}
			i = src.first(b.k, b.pk, b.open)
			if i >= src.n() {
				return idbHit{}, false
			}
		} else {
			b := idbBound{idbMost, idbMost, false}
			for _, c := range bs {
				if c.beyond(b, false) {
					b = c
				}
			}
			i = src.last(b.k, b.pk, b.open)
			if i < 0 {
				return idbHit{}, false
			}
		}
		k, _ := src.at(i)
		if !it.rng.has(k) {
			return idbHit{}, false
		}
		if it.dir == idbPrevUnique {
			i = src.first(k, idbLeast, false)
		}
		h = src.hit(i, false)
		pos, osPos, key, pk = h.key, h.pk, "", ""
	}
	return h, true
}

// source is store's records or one of its indexes ("" none).
func (t *idbTx) source(store, index int) (idbSource, bool) {
	s := t.store(store)
	if s == nil {
		return idbSource{}, false
	}
	if index == 0 {
		return idbSource{s: s}, true
	}
	ix := s.index(index)
	if ix == nil {
		return idbSource{}, false
	}
	return idbSource{s: s, ix: ix}, true
}

// scan is the entries in r, in dir's order, up to limit (0: all).
func (src idbSource) scan(r idbRange, dir int, limit int, values bool) []idbHit {
	var out []idbHit
	if dir == idbNext {
		i := 0
		if r.lo != "" {
			if r.loOpen {
				i = src.first(r.lo, idbMost, true)
			} else {
				i = src.first(r.lo, idbLeast, false)
			}
		}
		for ; i < src.n() && (limit == 0 || len(out) < limit); i++ {
			k, _ := src.at(i)
			if !r.has(k) {
				break
			}
			out = append(out, src.hit(i, values))
		}
		return out
	}
	it := &idbIter{dir: dir, rng: r}
	for limit == 0 || len(out) < limit {
		h, ok := src.iterate(it)
		if !ok {
			break
		}
		it.pos, it.osPos = h.key, h.pk
		out = append(out, h)
	}
	if values {
		for i := range out {
			out[i].val = src.s.value(out[i].pk)
		}
	}
	return out
}

// count is how many entries are in r.
func (src idbSource) count(r idbRange) int {
	i, j := 0, src.n()
	if r.lo != "" {
		if r.loOpen {
			i = src.first(r.lo, idbMost, true)
		} else {
			i = src.first(r.lo, idbLeast, false)
		}
	}
	if r.hi != "" {
		if r.hiOpen {
			j = src.last(r.hi, idbLeast, true) + 1
		} else {
			j = src.last(r.hi, idbMost, false) + 1
		}
	}
	return max(j-i, 0)
}

// ------------------------------------------------------ the schema --

func (t *idbTx) createStore(name, keyPath string, autoInc bool) int {
	db := t.conn.db
	db.nextID++
	s := &idbObjStore{id: db.nextID, name: name, keyPath: keyPath, autoInc: autoInc, gen: 1, indexes: map[string]*idbIndex{}}
	db.stores[name] = s
	return s.id
}

func (t *idbTx) deleteStore(s *idbObjStore) {
	db := t.conn.db
	if db.stores[s.name] == s {
		t.deleted = append(t.deleted, s)
		delete(db.stores, s.name)
	}
}

func (t *idbTx) renameStore(s *idbObjStore, to string) {
	db := t.conn.db
	if db.stores[s.name] == s && db.stores[to] == nil {
		delete(db.stores, s.name)
		s.name = to
		db.stores[to] = s
	}
}

func (t *idbTx) createIndex(s *idbObjStore, name, keyPath string, unique, multi bool) int {
	db := t.conn.db
	db.nextID++
	s.indexes[name] = &idbIndex{id: db.nextID, name: name, keyPath: keyPath, unique: unique, multi: multi}
	return db.nextID
}

// fillIndex gives a new index the keys of the store's records (each
// record's, by primary key); "ConstraintError" if a unique one has a
// key twice.
func (t *idbTx) fillIndex(ix *idbIndex, keys map[string][]string) string {
	for pk, ks := range keys {
		for _, k := range ks {
			ix.add(k, pk)
		}
	}
	if ix.unique {
		for i := 1; i < len(ix.ents); i++ {
			if ix.ents[i].key == ix.ents[i-1].key {
				return "ConstraintError"
			}
		}
	}
	return ""
}

func (t *idbTx) deleteIndex(s *idbObjStore, ix *idbIndex) {
	if s.indexes[ix.name] == ix {
		delete(s.indexes, ix.name)
		s.dropped = append(s.dropped, ix)
	}
}

func (t *idbTx) renameIndex(s *idbObjStore, ix *idbIndex, to string) {
	if s.indexes[ix.name] == ix && s.indexes[to] == nil {
		delete(s.indexes, ix.name)
		ix.name = to
		s.indexes[to] = ix
	}
}

// ----------------------------------------------------- going away --

// dropIDB closes e's connections (its window or worker's gone): their
// transactions abort, its requests waiting are dropped.
func (e *scriptEnv) dropIDB() {
	idbReg.Lock()
	defer idbUnlock()
	for _, o := range idbReg.origins {
		for _, db := range o.dbs {
			touched := false
			for _, c := range db.conns {
				if c.env == e {
					c.closePending, touched = true, true
				}
			}
			for _, t := range append([]*idbTx(nil), db.txs...) {
				if t.conn.env == e {
					t.end(false)
					touched = true
				}
			}
			kept := db.queue[:0]
			for _, r := range db.queue {
				if r.env != e {
					kept = append(kept, r)
				}
			}
			clear(db.queue[len(kept):])
			db.queue = kept
			if r := db.cur; r != nil {
				for c := range r.waiting {
					if c.env == e {
						delete(r.waiting, c)
						touched = true
					}
				}
				if r.env == e && r.phase != idbPhaseUpgrade {
					db.cur = nil
					touched = true
				}
			}
			if touched {
				db.schedule()
				db.advance()
				db.pump()
			}
		}
	}
}

// ------------------------------------------------ the scripts' calls --

// idbCall is a call from the scripts' side (host.idb(op, …)), its
// arguments made Go's (strings, numbers, booleans, nil, []any), val the
// value a put stores. What it gives back is the same kinds, *packets
// (values, made in the caller's runtime) and idbHits; or an error name
// and message to throw.
func idbCall(e *scriptEnv, op string, a []any, val *packet) (any, string, string) {
	str := func(i int) string {
		if i < len(a) {
			if s, ok := a[i].(string); ok {
				return s
			}
		}
		return ""
	}
	num := func(i int) float64 {
		if i < len(a) {
			if f, ok := a[i].(float64); ok {
				return f
			}
		}
		return 0
	}
	flag := func(i int) bool {
		if i < len(a) {
			b, _ := a[i].(bool)
			return b
		}
		return false
	}
	list := func(i int) []any {
		if i < len(a) {
			l, _ := a[i].([]any)
			return l
		}
		return nil
	}
	rng := func(i int) idbRange {
		l := list(i)
		if len(l) < 4 {
			return idbRange{}
		}
		lo, _ := l[0].(string)
		hi, _ := l[1].(string)
		lo2, _ := l[2].(bool)
		hi2, _ := l[3].(bool)
		return idbRange{lo: lo, hi: hi, loOpen: lo2, hiOpen: hi2}
	}
	origin, opaque := e.idbOrigin()
	switch op {
	case "open", "delete":
		if opaque {
			return nil, "SecurityError", "Access to the IndexedDB API is denied in this context."
		}
		idbOpen(e, origin, str(0), num(1), num(2), op == "delete")
		return nil, "", ""
	case "databases":
		if opaque {
			return nil, "SecurityError", "Access to the IndexedDB API is denied in this context."
		}
		var out []any
		for _, d := range idbDatabases(origin) {
			out = append(out, []any{d[0], d[1]})
		}
		return out, "", ""
	case "opaque":
		return opaque, "", ""
	case "close":
		idbClose(e, uint64(num(0)))
		return nil, "", ""
	case "txNew":
		var scope []string
		for _, s := range list(2) {
			if s, ok := s.(string); ok {
				scope = append(scope, s)
			}
		}
		return float64(idbTxNew(e, uint64(num(0)), int(num(1)), scope)), "", ""
	case "txEnd":
		idbTxEnd(e, uint64(num(0)), flag(1))
		return nil, "", ""
	}
	idbReg.Lock()
	defer idbUnlock()
	t := idbTxFor(e, uint64(num(0)))
	if t == nil {
		return nil, "InvalidStateError", "The transaction has finished."
	}
	if op == "createStore" {
		if t.mode != idbVersionChange {
			return nil, "InvalidStateError", "Not an upgrade transaction."
		}
		return float64(t.createStore(str(1), str(2), flag(3))), "", ""
	}
	s := t.store(int(num(1)))
	if s == nil {
		return nil, "NotFoundError", "No object store was found."
	}
	// ixKeys reads index keys as [[index id, [key, …]], …].
	ixKeys := func(l []any) map[int][]string {
		keys := map[int][]string{}
		for _, x := range l {
			p, _ := x.([]any)
			if len(p) < 2 {
				continue
			}
			id, _ := p[0].(float64)
			ks, _ := p[1].([]any)
			for _, k := range ks {
				if k, ok := k.(string); ok {
					keys[int(id)] = append(keys[int(id)], k)
				}
			}
		}
		return keys
	}
	switch op {
	case "genKey":
		k, ok := t.genKey(s)
		if !ok {
			return -1.0, "", ""
		}
		return k, "", ""
	case "ungenKey":
		// (a put with the key it gave failed: the generator's as it was)
		if k := num(2); s.gen == k+1 {
			s.gen = k
		}
		return nil, "", ""
	case "put":
		return t.put(s, str(2), val, ixKeys(list(3)), flag(4)), "", ""
	case "scan", "count", "iterate":
		src, ok := t.source(s.id, int(num(2)))
		if !ok {
			return nil, "NotFoundError", "No index was found."
		}
		r := rng(3)
		switch op {
		case "count":
			return float64(src.count(r)), "", ""
		case "scan":
			// (dir, limit, values)
			return src.scan(r, int(num(4)), int(num(5)), flag(6)), "", ""
		}
		// (dir, position, object store position, key, primary key,
		// count, values)
		it := &idbIter{dir: int(num(4)), rng: r, pos: str(5), osPos: str(6), key: str(7), pk: str(8), count: int(num(9))}
		h, ok := src.iterate(it)
		if !ok {
			return nil, "", ""
		}
		if flag(10) {
			h.val = s.value(h.pk)
		}
		return []idbHit{h}, "", ""
	case "deleteRange":
		t.deleteRange(s, rng(2))
		return nil, "", ""
	case "clear":
		t.clear(s)
		return nil, "", ""
	}
	if t.mode != idbVersionChange {
		return nil, "InvalidStateError", "Not an upgrade transaction."
	}
	switch op {
	case "deleteStore":
		t.deleteStore(s)
	case "renameStore":
		t.renameStore(s, str(2))
	case "createIndex":
		return float64(t.createIndex(s, str(2), str(3), flag(4), flag(5))), "", ""
	}
	ix := s.index(int(num(2)))
	if ix == nil {
		return nil, "", ""
	}
	switch op {
	case "fillIndex":
		// (keys: [[primary key, [key, …]], …])
		keys := map[string][]string{}
		for _, x := range list(3) {
			l, _ := x.([]any)
			if len(l) < 2 {
				continue
			}
			pk, _ := l[0].(string)
			ks, _ := l[1].([]any)
			for _, k := range ks {
				if k, ok := k.(string); ok {
					keys[pk] = append(keys[pk], k)
				}
			}
		}
		return t.fillIndex(ix, keys), "", ""
	case "deleteIndex":
		t.deleteIndex(s, ix)
	case "renameIndex":
		t.renameIndex(s, ix, str(3))
	}
	return nil, "", ""
}

// idbOrigin is the key e's databases are kept under (its storage key,
// in its storage directory), and whether its origin is opaque (it has
// none).
// (A window's is its document's, found when it first asks; a worker's
// is its owner's, given it when it's made.)
func (e *scriptEnv) idbOrigin() (string, bool) {
	if e.worker == nil && !e.idbKeySet && e.d != nil {
		e.idbKeySet = true
		e.idbKey = ""
		z := e.z
		if h := z.host; (h == nil || !h.el.HasAttr("sandbox") || hasToken(h.el.Attr("sandbox"), "allow-same-origin")) && e.d.url != nil {
			if k := z.storageKey(e.d.url); k != "null" {
				e.idbKey = z.storageDir + "\x00" + k
			}
		}
	}
	return e.idbKey, e.idbKey == ""
}
