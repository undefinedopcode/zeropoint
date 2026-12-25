package block

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// List is a filter list that's fetched.
type List struct {
	Key, Name string
	URL       string
	Home      string // its authors' page, to credit them by
}

// The lists there are. Both are "The EasyList authors
// (https://easylist.to/)", GPLv3 or CC BY-SA 3.0.
var (
	EasyList    = List{"easylist", "EasyList", "https://easylist.to/easylist/easylist.txt", "https://easylist.to/"}
	EasyPrivacy = List{"easyprivacy", "EasyPrivacy", "https://easylist.to/easylist/easyprivacy.txt", "https://easylist.to/"}
)

// Lists is a Blocker that goes by filter lists, kept in a folder and
// fetched again as they expire.
type Lists struct {
	dir string
	get func(ctx context.Context, url, since string) (io.ReadCloser, error)

	engine atomic.Pointer[Engine]
	off    atomic.Pointer[map[string]bool]

	mu     sync.Mutex
	use    []List
	ready  chan struct{} // closed once what's in the folder is read
	gen    int           // of use
	status Status
	cancel context.CancelFunc
	told   func()
}

// Status is how the lists are.
type Status struct {
	Rules   int
	Updated time.Time // when the oldest in use was fetched (zero: one hasn't been)
	Err     error     // the last fetch's
	Busy    bool      // fetching
}

// NewLists is a Blocker with the lists kept in dir, using none (Use).
func NewLists(dir string) *Lists {
	return &Lists{dir: dir, get: fetchList}
}

// Changed has f called (on any goroutine) when Status changes.
func (l *Lists) Changed(f func()) {
	l.mu.Lock()
	l.told = f
	l.mu.Unlock()
}

// SiteOff turns blocking off on the sites that have these hosts (and the
// hosts under them).
func (l *Lists) SiteOff(hosts []string) {
	m := make(map[string]bool, len(hosts))
	for _, h := range hosts {
		m[strings.ToLower(h)] = true
	}
	l.off.Store(&m)
}

func (l *Lists) offFor(page, top *url.URL) bool {
	m := l.off.Load()
	if m == nil || len(*m) == 0 {
		return false
	}
	if top == nil {
		top = page
	}
	for _, d := range hostOf(top).all {
		if (*m)[d] {
			return true
		}
	}
	return false
}

// Use has the lists used be these (none: nothing's blocked): those in the
// folder at once, others and old ones when they've been fetched.
func (l *Lists) Use(lists ...List) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.cancel != nil {
		l.cancel()
		l.cancel = nil
	}
	l.gen++
	l.use = lists
	l.status = Status{}
	if len(lists) == 0 {
		l.engine.Store(nil)
		l.ready = nil
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	l.cancel = cancel
	l.ready = make(chan struct{})
	go l.keep(ctx, l.gen, lists, l.ready)
}

// Close stops fetching.
func (l *Lists) Close() { l.Use() }

// Update fetches the lists in use now, however new they are.
func (l *Lists) Update() {
	l.mu.Lock()
	use := l.use
	l.mu.Unlock()
	if len(use) == 0 {
		return
	}
	for _, x := range use {
		old := time.Unix(0, 0)
		os.Chtimes(l.file(x), old, old)
	}
	l.Use(use...)
}

// Status is how the lists are now.
func (l *Lists) Status() Status {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.status
}

// engineNow is the rules, once they're read: a page loading as the
// program starts waits for them (for a moment: the disk's, not the net's).
func (l *Lists) engineNow() *Engine {
	if e := l.engine.Load(); e != nil {
		return e
	}
	l.mu.Lock()
	ready := l.ready
	l.mu.Unlock()
	if ready != nil {
		select {
		case <-ready:
		case <-time.After(2 * time.Second):
		}
	}
	return l.engine.Load()
}

func (l *Lists) Check(r *Request) Verdict {
	if l.offFor(r.Page, r.Top) {
		return Verdict{}
	}
	if e := l.engineNow(); e != nil {
		return e.Check(r)
	}
	return Verdict{}
}

func (l *Lists) Hide(page, top *url.URL) *Hiding {
	if l.offFor(page, top) {
		return nil
	}
	if e := l.engineNow(); e != nil {
		return e.Hide(page, top)
	}
	return nil
}

func (l *Lists) file(x List) string { return filepath.Join(l.dir, x.Key+".txt") }

// keep reads the lists, and fetches them as they expire, until ctx ends.
func (l *Lists) keep(ctx context.Context, gen int, lists []List, ready chan struct{}) {
	var once sync.Once
	defer once.Do(func() { close(ready) })
	texts := map[string]string{}
	set := func(change func(*Status)) {
		l.mu.Lock()
		if l.gen == gen {
			change(&l.status)
		}
		told := l.told
		l.mu.Unlock()
		if told != nil && ctx.Err() == nil {
			told()
		}
	}
	build := func() {
		var ts []string
		oldest := time.Now()
		for _, x := range lists {
			if texts[x.Key] == "" {
				oldest = time.Time{}
				continue
			}
			ts = append(ts, texts[x.Key])
			if st, err := os.Stat(l.file(x)); err == nil && st.ModTime().Before(oldest) {
				oldest = st.ModTime()
			}
		}
		if len(ts) == 0 {
			return
		}
		e := NewEngine(ts...)
		l.mu.Lock()
		if l.gen == gen {
			l.engine.Store(e)
		}
		l.mu.Unlock()
		set(func(s *Status) { s.Rules, s.Updated = e.Rules(), oldest })
	}
	for _, x := range lists {
		if b, err := os.ReadFile(l.file(x)); err == nil && isList(b) {
			texts[x.Key] = string(b)
		}
	}
	build()
	once.Do(func() { close(ready) })
	wait := time.Duration(0)
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		changed, busy := false, false
		var failed error
		for _, x := range lists {
			if st, err := os.Stat(l.file(x)); err == nil && texts[x.Key] != "" && time.Since(st.ModTime()) < expiry(texts[x.Key]) {
				continue
			}
			if !busy {
				busy = true
				set(func(s *Status) { s.Busy = true })
			}
			t, err := l.fetch(ctx, x, texts[x.Key])
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				failed = fmt.Errorf("%s: %w", x.Name, err)
				continue
			}
			changed = true
			texts[x.Key] = t
		}
		if changed {
			build()
		}
		if busy {
			set(func(s *Status) { s.Busy, s.Err = false, failed })
		}
		// (looked at now and then: the machine may have slept)
		wait = time.Hour
		if failed != nil {
			wait = 10 * time.Minute
		}
	}
}

// maxList is the most of a list that's read.
const maxList = 32 << 20

// fetch fetches a list (old is what there is of it) and keeps it.
func (l *Lists) fetch(ctx context.Context, x List, old string) (string, error) {
	since := ""
	if m := modified.FindStringSubmatch(head(old)); m != nil {
		if t, err := time.Parse("2 Jan 2006 15:04 MST", strings.TrimSpace(m[1])); err == nil {
			since = t.UTC().Format(http.TimeFormat)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	body, err := l.get(ctx, x.URL, since)
	f := l.file(x)
	if errors.Is(err, errUnchanged) && old != "" {
		now := time.Now()
		return old, os.Chtimes(f, now, now)
	}
	if err != nil {
		return "", err
	}
	defer body.Close()
	b, err := io.ReadAll(io.LimitReader(body, maxList+1))
	if err != nil {
		return "", err
	}
	// (a sign-in page of some network's, an error with a good status, a
	// list cut short: the one there is stays)
	if !isList(b) || len(b) > maxList || len(b) < len(old)/2 {
		return "", errors.New("what came isn't a filter list")
	}
	if err := os.MkdirAll(l.dir, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(f+".tmp", b, 0o644); err != nil {
		return "", err
	}
	return string(b), os.Rename(f+".tmp", f)
}

var errUnchanged = errors.New("unchanged")

func fetchList(ctx context.Context, u, since string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	if since != "" {
		req.Header.Set("If-Modified-Since", since)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNotModified {
		resp.Body.Close()
		return nil, errUnchanged
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, errors.New(resp.Status)
	}
	return resp.Body, nil
}

func isList(b []byte) bool { return strings.HasPrefix(string(b[:min(len(b), 64)]), "[Adblock") }

func head(s string) string { return s[:min(len(s), 2048)] }

var (
	modified = regexp.MustCompile(`(?m)^! Last modified: (.*)$`)
	expires  = regexp.MustCompile(`(?m)^! Expires: (\d+) (day|hour)`)
)

// expiry is how long a list says it's good for (within reason).
func expiry(list string) time.Duration {
	d := 4 * 24 * time.Hour
	if m := expires.FindStringSubmatch(head(list)); m != nil {
		n, _ := strconv.Atoi(m[1])
		d = time.Duration(min(n, 1000)) * time.Hour
		if m[2] == "day" {
			d *= 24
		}
	}
	return max(12*time.Hour, min(d, 14*24*time.Hour))
}
