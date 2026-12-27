package web

import (
	"runtime/debug"
	"sync"
	"time"
)

// A page that's left is a good part of the process's memory, garbage all
// at once, as is much of what loading one took. Go would find that out
// only when as much again has been allocated (or in two minutes), and
// give it back to the system later still. So it's collected, and given
// back, once pages have stopped coming and going for a while. (On other
// threads: what runs is held up for a fraction of a millisecond.)

// tidyQuiet is how long after a page last came or went memory's tidied.
var tidyQuiet = 5 * time.Second

var tidying struct {
	sync.Mutex
	t *time.Timer
}

// tidySoon has the process's memory tidied, once no page has come or
// gone for tidyQuiet.
func tidySoon() {
	tidying.Lock()
	defer tidying.Unlock()
	if tidying.t == nil {
		tidying.t = time.AfterFunc(tidyQuiet, debug.FreeOSMemory)
	} else {
		tidying.t.Reset(tidyQuiet)
	}
}
