package web

import (
	_ "embed"
	"math"
	"net/url"
	"os"
	"strings"
	"sync"

	"golang.org/x/sys/unix"
)

// deviceMemory is navigator.deviceMemory: the machine's memory in GiB,
// to the nearer power of two (as Chromium rounds it, so it says little
// of the machine), from 0.25 to 32; 0 if it can't be told.
func deviceMemory() float64 {
	memOnce.Do(func() { memGiB = approxMemory(totalMemory()) })
	return memGiB
}

var (
	memOnce sync.Once
	memGiB  float64
)

func approxMemory(bytes uint64) float64 {
	if bytes == 0 {
		return 0
	}
	mb := float64(bytes) / (1 << 20)
	p := math.Floor(math.Log2(mb))
	lo, hi := math.Exp2(p), math.Exp2(p+1)
	v := lo
	if hi-mb < mb-lo {
		v = hi
	}
	return min(max(v/1024, 0.25), 32)
}

// originQuota is what navigator.storage.estimate() says an origin may
// keep: 10GiB, as Chromium says, or 60% of the disk where it's kept if
// that's less.
func originQuota(dir string) float64 {
	const most = 10 << 30
	if inMemory(dir) {
		dir, _ = os.UserHomeDir()
	}
	var st unix.Statfs_t
	if dir == "" || unix.Statfs(dir, &st) != nil {
		return most
	}
	return min(most, math.Floor(float64(st.Blocks)*float64(st.Bsize)*0.6))
}

// idbUsage is how many bytes the databases kept under key hold.
func idbUsage(key string) float64 {
	if key == "" {
		return 0
	}
	idbReg.Lock()
	defer idbReg.Unlock()
	o := idbReg.origins[key]
	if o == nil {
		return 0
	}
	n := 0
	for _, db := range o.dbs {
		if !db.exists {
			continue
		}
		for name, s := range db.stores {
			n += 2 * len(name)
			for _, r := range s.recs {
				n += len(r.key) + r.val.data.Size()
			}
			for _, ix := range s.indexes {
				for _, en := range ix.ents {
					n += len(en.key) + len(en.pk)
				}
			}
		}
	}
	return float64(n)
}

//go:embed zscript_device.js
var scriptDeviceJS string

// deviceInfo is what the device script asks: the machine's memory, the
// origin's storage quota and usage, and the network's quality.
func (e *scriptEnv) devStorage() [3]float64 {
	key, _ := e.idbOrigin()
	files := 0.0
	if dir, k, ok := strings.Cut(key, "\x00"); ok {
		files = opfsUsage(dir, k)
	}
	return [3]float64{originQuota(e.z.storageDir), idbUsage(key), files}
}

func (e *scriptEnv) devNet() []any {
	rtt, kbps := math.NaN(), math.NaN()
	if nf := e.z.netFetcher(); nf != nil {
		rtt, kbps = nf.NetQuality()
	}
	r, d, t := connection(rtt, kbps)
	return []any{r, d, t}
}

// secureContext says whether e's document (or worker) is a secure
// context: served over https (or http from this machine: loopback), a
// file (the spec's potentially trustworthy origins), or a blob: URL made
// by a page that is (a
// worker from a Blob has its maker's origin).
func (e *scriptEnv) secureContext() bool {
	if e.d == nil || e.d.url == nil {
		return false
	}
	u := e.d.url
	if u.Scheme == "blob" {
		inner, err := url.Parse(strings.TrimPrefix(u.String(), "blob:"))
		if err != nil {
			return false
		}
		u = inner
	}
	if u.Scheme == "http" {
		// (loopback: this machine's own; not another *.localhost name)
		h := u.Hostname()
		return h == "localhost" || h == "127.0.0.1" || h == "::1"
	}
	return u.Scheme == "https" || u.Scheme == "file"
}
