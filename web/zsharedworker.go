package web

// Shared workers (new SharedWorker(url, name)): one worker for each
// origin, script and name, whichever windows (of any of this process's
// engines) ask for it; each SharedWorker object is a MessagePort to it,
// whose other end comes to the worker in a connect event. It runs while
// any of those windows is open.

import "sync"

var sharedWorkers struct {
	sync.Mutex
	m map[string]*worker // by origin, URL and name
}

// sharedClients is which runtimes use a shared worker (sharedWorkers's
// lock).
type sharedClients map[*scriptEnv]bool

// sharedWorkerFor is the running shared worker for key, or nil.
func sharedWorkerFor(key string) *worker {
	sharedWorkers.Lock()
	defer sharedWorkers.Unlock()
	w := sharedWorkers.m[key]
	if w != nil && w.isGone() {
		delete(sharedWorkers.m, key)
		return nil
	}
	return w
}

// sharedJoin records that e uses w (made for key, if new).
func (e *scriptEnv) sharedJoin(key string, w *worker) {
	sharedWorkers.Lock()
	defer sharedWorkers.Unlock()
	if sharedWorkers.m == nil {
		sharedWorkers.m = map[string]*worker{}
	}
	sharedWorkers.m[key] = w
	if w.clients == nil {
		w.clients = sharedClients{}
	}
	w.clients[e] = true
	if e.sharedUsed == nil {
		e.sharedUsed = map[*worker]bool{}
	}
	e.sharedUsed[w] = true
}

// sharedLeave is e going (closed): a shared worker no runtime uses any
// more ends.
func (e *scriptEnv) sharedLeave() {
	var done []*worker
	sharedWorkers.Lock()
	for w := range e.sharedUsed {
		delete(w.clients, e)
		if len(w.clients) == 0 {
			done = append(done, w)
			for k, x := range sharedWorkers.m {
				if x == w {
					delete(sharedWorkers.m, k)
				}
			}
		}
	}
	e.sharedUsed = nil
	sharedWorkers.Unlock()
	for _, w := range done {
		w.terminate()
	}
}
