package web

// Storage kept in memory only, for a private window's pages: named as a
// directory is, so that everything kept by directory (localStorage,
// IndexedDB, files, caches, service and shared workers, channels) is
// apart from what other pages have.

import (
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
)

const memoryStorage = ":memory:"

var memoryStorages atomic.Uint64

// MemoryStorage is a new ZeroOptions.StorageDir that's no directory:
// what pages store is in memory, shared by the engines given it, and
// nothing's written to disk. ForgetStorage lets go of it.
func MemoryStorage() string {
	return memoryStorage + strconv.FormatUint(memoryStorages.Add(1), 10)
}

// inMemory says whether what's stored under dir isn't kept on disk.
func inMemory(dir string) bool { return dir == "" || strings.HasPrefix(dir, memoryStorage) }

// ForgetStorage drops all that pages stored under dir, one of
// MemoryStorage's (another's left alone), and ends its service workers.
// The engines that had it are to be closed.
func ForgetStorage(dir string) {
	if !strings.HasPrefix(dir, memoryStorage) {
		return
	}
	dropStorage(dir, "")
}

// NewClient is a client for a NetFetcher whose connections are its own:
// none is one that other fetchers' requests went over, nor resumes one's
// TLS session, by which a server could tell they're the same browser's.
// CloseIdleConnections lets go of them.
func NewClient() *http.Client {
	return &http.Client{CheckRedirect: checkRedirect, Transport: &switchTransport{as: browserTransports}}
}
