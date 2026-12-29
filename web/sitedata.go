package web

// What sites have stored, for an app to show and clear: their cookies
// (CookieJar), and what's kept by storage key in a directory
// (ZeroOptions.StorageDir): localStorage, IndexedDB, files, caches and
// service workers. A site is a registrable domain ("example.com": its
// subdomains' too, over http and https), or a host that has none.

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// SiteData is what a site has stored.
type SiteData struct {
	Site    string
	Cookies int
	Bytes   int64 // the storage's, about (not the cookies')
}

// StoredSites are the sites that have stored something in dir or jar
// (which may be nil), by name. What a site framed by another stored is
// under both.
func StoredSites(dir string, jar *CookieJar) []SiteData {
	m := map[string]*SiteData{}
	of := func(site string) *SiteData {
		if m[site] == nil {
			m[site] = &SiteData{Site: site}
		}
		return m[site]
	}
	add := func(sites []string, n int64) {
		for _, s := range sites {
			of(s).Bytes += n
		}
	}
	if jar != nil {
		jar.mu.Lock()
		now := jar.now()
		for _, c := range jar.cookies {
			if c.Expires.IsZero() || c.Expires.After(now) {
				for _, s := range c.sites() {
					of(s).Cookies++
				}
			}
		}
		jar.mu.Unlock()
	}
	loaded := map[string]bool{} // (files of stores that are in memory)
	storesMu.Lock()
	for k, s := range stores {
		if key, ok := strings.CutPrefix(k, dir+"\x00"); ok {
			s.mu.Lock()
			n := s.size
			loaded[s.path] = true
			s.mu.Unlock()
			if n > 0 {
				add(keySites(key), int64(n))
			}
		}
	}
	storesMu.Unlock()
	if !inMemory(dir) {
		for _, p := range storageFiles(dir) {
			if st, err := os.Stat(p); err == nil && !loaded[p] {
				add(storageFileSites(filepath.Base(p)), st.Size())
			}
		}
		for _, p := range originFiles(dir) {
			if b, err := os.ReadFile(p); err == nil {
				if n := (&diskFS{dir: strings.TrimSuffix(p, originFile)}).usage(); n > 0 {
					add(keySites(string(b)), n)
				}
			}
		}
	} else {
		opfsReg.Lock()
		for k, s := range opfsReg.stores {
			if key, ok := strings.CutPrefix(k, dir+"\x00"); ok {
				s.mu.Lock()
				if s.used > 0 {
					add(keySites(key), s.used)
				}
				s.mu.Unlock()
			}
		}
		opfsReg.Unlock()
	}
	var dbs []string
	idbReg.Lock()
	for k := range idbReg.origins {
		if strings.HasPrefix(k, dir+"\x00") {
			dbs = append(dbs, k)
		}
	}
	idbReg.Unlock()
	for _, k := range dbs {
		if n := idbUsage(k); n > 0 {
			add(keySites(k[len(dir)+1:]), int64(n))
		}
	}
	cacheState.Lock()
	for k, st := range cacheState.stores {
		if key, ok := strings.CutPrefix(k, dir+"\x00"); ok && len(st.names) > 0 {
			n := 0
			for _, c := range st.caches {
				for _, e := range c.entries {
					n += len(e.body)
				}
			}
			add(keySites(key), int64(n))
		}
	}
	cacheState.Unlock()
	swState.Lock()
	for _, r := range swState.regs {
		if key, ok := strings.CutPrefix(r.key, dir+"\x00"); ok {
			add(keySites(key), 0)
		}
	}
	swState.Unlock()
	out := make([]SiteData, 0, len(m))
	for _, d := range m {
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Site < out[j].Site })
	return out
}

// ClearSiteData removes what site stored in dir and jar (nil: only
// what's in dir), also under other sites and what others stored under
// it; "" is every site's. Pages that are open may store more, and keep
// what they've read: they're best loaded again.
func ClearSiteData(dir string, jar *CookieJar, site string) error {
	if jar != nil {
		jar.clearSite(site)
	}
	return dropStorage(dir, site)
}

func (j *CookieJar) clearSite(site string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for k, c := range j.cookies {
		if site == "" || slices.Contains(c.sites(), site) {
			delete(j.cookies, k)
		}
	}
	j.saveSoon()
}

// sites are the site c is of, and the one it's under if it's
// partitioned.
func (c *jarCookie) sites() []string {
	return uniq(siteOf(c.Domain), urlSite(strings.TrimSuffix(c.Partition, " cross")))
}

func dropStorage(dir, site string) error {
	// (a key: the directory's, then the storage key, then maybe more)
	of := func(k string) bool {
		k, ok := strings.CutPrefix(k, dir+"\x00")
		k, _, _ = strings.Cut(k, "\x00")
		return ok && (site == "" || slices.Contains(keySites(k), site))
	}
	var failed error
	remove := func(err error) {
		if err != nil && !os.IsNotExist(err) && failed == nil {
			failed = err
		}
	}
	storesMu.Lock()
	for k, s := range stores {
		if of(k) {
			// (the pages that have it go on with it, empty)
			s.clear(nil)
			s.Flush()
			if s.path != "" {
				remove(os.Remove(s.path))
			} else {
				delete(stores, k)
			}
		}
	}
	storesMu.Unlock()

	opfsReg.Lock()
	for k := range opfsReg.stores {
		if of(k) {
			delete(opfsReg.stores, k)
		}
	}
	if !inMemory(dir) {
		for _, p := range originFiles(dir) {
			if b, err := os.ReadFile(p); err == nil && (site == "" || slices.Contains(keySites(string(b)), site)) {
				remove(os.RemoveAll(strings.TrimSuffix(p, originFile)))
				remove(os.Remove(p))
			}
		}
		if site == "" { // (those from before their origins were kept, too)
			remove(os.RemoveAll(filepath.Join(dir, "opfs")))
		}
	}
	opfsReg.Unlock()
	if !inMemory(dir) {
		for _, p := range storageFiles(dir) {
			if site == "" || slices.Contains(storageFileSites(filepath.Base(p)), site) {
				remove(os.Remove(p))
			}
		}
	}

	cacheState.Lock()
	forgetKeys(cacheState.stores, of)
	cacheState.Unlock()

	localReg.Lock()
	forgetKeys(localReg.stores, of)
	localReg.Unlock()

	idbReg.Lock()
	forgetKeys(idbReg.origins, of)
	idbUnlock()

	var fs []func()
	swState.Lock()
	for k, r := range swState.regs {
		if of(k) {
			delete(swState.regs, k)
			r.uninstalling = true
			fs = append(fs, r.clear()...)
		}
	}
	swState.Unlock()
	swDo(fs)
	return failed
}

func forgetKeys[T any](m map[string]T, of func(string) bool) {
	for k := range m {
		if of(k) {
			delete(m, k)
		}
	}
}

// keySites are the sites of a storage key: its origin's, and that of the
// top level it's under ("https://b.test in https://a.test").
func keySites(key string) []string {
	o, top, _ := strings.Cut(key, " in ")
	return uniq(urlSite(o), urlSite(top))
}

func urlSite(s string) string {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return ""
	}
	return siteOf(canonicalHost(u.Host))
}

// storageName is the name of a file of localStorage (storageFor's): its
// storage key, with what isn't a letter, digit, dot or hyphen an
// underscore, and a hash.
var storageName = regexp.MustCompile(`^(https?___.+)-[0-9a-f]{8}\.json$`)

func storageFiles(dir string) (out []string) {
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if e.Type().IsRegular() && storageName.MatchString(e.Name()) {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

func storageFileSites(name string) []string {
	m := storageName.FindStringSubmatch(name)
	if m == nil {
		return nil
	}
	host := func(s string) string {
		_, h, _ := strings.Cut(s, "___")
		h, _, _ = strings.Cut(h, "_") // (its port)
		if h == "" {
			return ""
		}
		return siteOf(h)
	}
	o, top, _ := strings.Cut(m[1], "_in_http")
	if top != "" {
		return uniq(host(o), host("http"+top))
	}
	return uniq(host(o))
}

// originFile is the end of the name of the file beside an origin's
// private files (opfsOf) that has its storage key.
const originFile = ".origin"

func originFiles(dir string) []string {
	l, _ := filepath.Glob(filepath.Join(globEscape(dir), "opfs", "*"+originFile))
	return l
}

func globEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(s)
}

func uniq(sites ...string) (out []string) {
	for _, s := range sites {
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}
