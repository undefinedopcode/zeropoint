package web

import (
	"slices"
	"sync"
)

// A page and its frames share one history for Back and Forward (HTML's
// joint session history): it's a row of steps, and each window's entry is
// that of the last step it went somewhere at. An entry added in any of them
// is a new step, and drops the steps after the one they're at; going back a
// step takes each window whose entry then was another there.

// jointHistory is the steps of a top-level window and its frames.
type jointHistory struct {
	mu     sync.Mutex // (taken with a window's mu held; nothing's taken under it)
	steps  []int      // the steps there are, by number, in order
	at     int        // the current one, in steps
	last   int        // the last number given
	tracks map[*History]*jointTrack
	// passed are the steps the page added others after without the person
	// having done anything in it: the browser's Back goes past them (a
	// page can't hold anyone by adding entries), its scripts' doesn't.
	passed  map[int]bool
	touched bool // the person has done something in the page
	over    bool // steps went for there being too many: windows have entries to forget
	plain   bool // no scripts run: what's gone to is the person's doing
}

// mostSteps is how many steps a history has: with more, the oldest goes
// (Chrome's, and every browser's, limit).
const mostSteps = 50

// overflowed says, once, whether steps have gone for there being too many.
func (j *jointHistory) overflowed() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	over := j.over
	j.over = false
	return over
}

// forget drops h's entries from before the oldest step there still is.
// (Chrome's pages have them a moment longer: a task later than the step.)
func (h *History) forget() {
	j := h.joint
	if j == nil || h.from > 0 {
		return // (on its way through them)
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	t := j.tracks[h]
	if t == nil || len(j.steps) == 0 || t.at != h.at {
		return
	}
	n := 0
	for n < t.at && t.steps[n+1] <= j.steps[0] {
		n++
	}
	if n > 0 {
		t.steps, t.at = slices.Delete(t.steps, 0, n), t.at-n
		h.entries, h.at = slices.Delete(h.entries, 0, n), h.at-n
	}
}

// jointTrack is the step each entry of a window's is of.
type jointTrack struct {
	steps []int
	at    int // its current entry (-1: none)
}

// entryAt is the entry t's window has at step.
func (t *jointTrack) entryAt(step int) int {
	i, found := slices.BinarySearch(t.steps, step)
	if !found {
		i--
	}
	return max(i, 0) // (made after then: as it was)
}

func newJointHistory() *jointHistory {
	return &jointHistory{tracks: map[*History]*jointTrack{}, passed: map[int]bool{}}
}

// join has h be of j: a frame's, its page's.
func (h *History) join(j *jointHistory) {
	h.joint = j
	j.mu.Lock()
	defer j.mu.Unlock()
	j.tracks[h] = &jointTrack{at: -1}
}

// leaveJoint is h's window gone. Its steps stay (as in Chrome).
func (h *History) leaveJoint() {
	if j := h.joint; j != nil {
		j.mu.Lock()
		delete(j.tracks, h)
		j.mu.Unlock()
	}
}

// pushed notes an entry added in h after its at'th, the current one: a
// window's first is of the step that's current. user: the person asked for
// it of the browser. fresh: it's another document's.
func (j *jointHistory) pushed(h *History, at int, user, fresh bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	t := j.tracks[h]
	if t == nil {
		return
	}
	switch {
	case len(j.steps) == 0:
		j.last++
		j.steps, j.at = []int{j.last}, 0
	case at >= 0:
		now := j.steps[j.at]
		if !j.touched && !user && !j.plain {
			j.passed[now] = true
		}
		for _, s := range j.steps[j.at+1:] {
			delete(j.passed, s)
		}
		for _, o := range j.tracks {
			for len(o.steps) > 0 && o.steps[len(o.steps)-1] > now && len(o.steps)-1 > o.at {
				o.steps = o.steps[:len(o.steps)-1]
			}
		}
		j.last++
		j.steps = append(j.steps[:j.at+1], j.last)
		j.at++
		if n := len(j.steps) - mostSteps; n > 0 {
			for _, s := range j.steps[:n] {
				delete(j.passed, s)
			}
			j.steps, j.at, j.over = slices.Delete(j.steps, 0, n), j.at-n, true
		}
	}
	if fresh && h.top {
		j.touched = false
	}
	t.steps = append(t.steps[:min(at+1, len(t.steps))], j.steps[j.at])
	t.at = len(t.steps) - 1
}

// moved notes that h's current entry is its at'th.
func (j *jointHistory) moved(h *History, at int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if t := j.tracks[h]; t != nil {
		t.at = at
	}
}

// entries is how many of h's entries there still are.
func (j *jointHistory) entries(h *History, n int) int {
	j.mu.Lock()
	defer j.mu.Unlock()
	if t := j.tracks[h]; t != nil {
		return min(n, len(t.steps))
	}
	return n
}

// touch notes the person doing something in the page.
func (j *jointHistory) touch() {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.touched = true
	if j.at < len(j.steps) {
		delete(j.passed, j.steps[j.at])
	}
}

// untouch forgets what the person did in the page: they're leaving where
// they did it, and what the page adds as they go is its own doing.
func (j *jointHistory) untouch() {
	j.mu.Lock()
	j.touched = false
	j.mu.Unlock()
}

// size is how many steps there are (history.length).
func (j *jointHistory) size() int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return len(j.steps)
}

// from is the step delta steps from step (ok: there is one).
func (j *jointHistory) from(step, delta int) (to int, ok bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	at := slices.Index(j.steps, step)
	if at < 0 {
		at = j.at
	}
	if i := at + delta; i >= 0 && i < len(j.steps) {
		return j.steps[i], true
	}
	return 0, false
}

// has says whether step is there still.
func (j *jointHistory) has(step int) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return slices.Contains(j.steps, step)
}

// forUser is the step the browser's Back (dir -1) or Forward (1) goes to:
// the next that shows something else, past those the page added others
// after by itself.
func (j *jointHistory) forUser(dir int) (step int, ok bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for i := j.at + dir; i >= 0 && i < len(j.steps); i += dir {
		s := j.steps[i]
		if j.passed[s] {
			continue
		}
		for _, t := range j.tracks {
			if t.at >= 0 && t.entryAt(s) != t.at {
				return s, true
			}
		}
	}
	return 0, false
}

// stepOf is the step h's i'th entry is at that's nearest the current one.
func (j *jointHistory) stepOf(h *History, i int) (step int, ok bool) {
	j.mu.Lock()
	defer j.mu.Unlock()
	t := j.tracks[h]
	if t == nil || i < 0 || i >= len(t.steps) {
		return 0, false
	}
	step = t.steps[i]
	if i < t.at { // (back: the last it was at, before the next entry's)
		for _, s := range j.steps[:j.at] {
			if s > step && s < t.steps[i+1] {
				step = s
			}
		}
	}
	return step, slices.Contains(j.steps, step)
}

// goTo makes step the current one, and gives the one that was.
func (j *jointHistory) goTo(step int) (was int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.steps) == 0 {
		return step
	}
	was = j.steps[j.at]
	if i := slices.Index(j.steps, step); i >= 0 {
		j.at = i
	}
	return was
}

// now is the current step.
func (j *jointHistory) now() int {
	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.steps) == 0 {
		return 0
	}
	return j.steps[j.at]
}

// delta is how far h's entry at step is from its current one.
func (j *jointHistory) delta(h *History, step int) int {
	j.mu.Lock()
	defer j.mu.Unlock()
	t := j.tracks[h]
	if t == nil || t.at < 0 || len(t.steps) == 0 {
		return 0
	}
	return t.entryAt(step) - t.at
}

// unpushed takes back the last entry of h's, which was added but not shown:
// its entries are of steps again, and it's at the at'th.
func (j *jointHistory) unpushed(h *History, steps []int, at, step int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	t := j.tracks[h]
	if t == nil {
		return
	}
	t.steps, t.at = steps, at
	if i := slices.Index(j.steps, step); i >= 0 {
		j.steps, j.at = j.steps[:i+1], i
	}
}

// stepsOf are the steps of h's entries.
func (j *jointHistory) stepsOf(h *History) []int {
	j.mu.Lock()
	defer j.mu.Unlock()
	if t := j.tracks[h]; t != nil {
		return slices.Clone(t.steps)
	}
	return nil
}

// goTo goes to a step of the history of the page and its frames, as a script
// asked (history.go), if it's still there.
func (z *Zero) goTo(step int) {
	top := z.topEngine()
	if top.hist.joint.has(step) && z.mayStep(step) {
		top.goStep(step, false)
	}
}

// traversing says whether the page is on its way to another document of its
// history. (Where a frame's going, more steps are taken from there.)
func (z *Zero) traversing() bool {
	top := z.topEngine()
	top.mu.Lock()
	defer top.mu.Unlock()
	return top.hist.from > 0
}

// mayStep says whether z's scripts may go to step: a frame sandboxed from
// navigating the page around it can't if a window outside it would move.
func (z *Zero) mayStep(step int) bool {
	if !z.sandboxed("allow-top-navigation") {
		return true
	}
	in := z.windows(nil)
	for _, x := range z.topEngine().windows(nil) {
		if !slices.Contains(in, x) && z.hist.joint.delta(x.hist, step) != 0 {
			return false
		}
	}
	return true
}

// goBy is the browser's Back (-1) or Forward (1).
func (z *Zero) goBy(dir int) {
	top := z.topEngine()
	if step, ok := top.hist.joint.forUser(dir); ok {
		top.hist.joint.untouch()
		top.goStep(step, true)
	}
}

// goQuiet goes to the entry of z's own delta from its current one, which
// the page has had the navigate event of.
func (z *Zero) goQuiet(delta int) {
	j := z.hist.joint
	z.mu.Lock()
	step, ok := j.stepOf(z.hist, z.hist.at+delta)
	z.mu.Unlock()
	if !ok || !z.mayStep(step) {
		return
	}
	was := j.goTo(step)
	went, _ := z.goNav(delta, was, false, true)
	if !went {
		j.goTo(was)
		return
	}
	z.othersTo(step, was)
}

// othersTo takes the page's windows but z to their entries of step, unless
// what it told z's page had it go on elsewhere.
func (z *Zero) othersTo(step, was int) {
	for _, x := range z.topEngine().windows(nil) {
		if x != z && z.hist.joint.now() == step {
			x.goOwn(step, was, false)
		}
	}
}

// goStep goes to step, z a top-level window.
func (z *Zero) goStep(step int, user bool) {
	j := z.hist.joint
	was := j.goTo(step)
	went, _ := z.goOwn(step, was, user)
	if !went {
		j.goTo(was)
	}
}

// goOwn takes z, and the frames in it, to their entries of step. went: they
// did, if they'd anywhere to go; left: to another document.
func (z *Zero) goOwn(step, was int, user bool) (went, left bool) {
	went = true
	if d := z.hist.joint.delta(z.hist, step); d != 0 {
		if went, left = z.goNav(d, was, user, false); !went || left {
			return went, left // (its frames go with it)
		}
	}
	for _, f := range z.childFrames() {
		if f.child != nil && z.hist.joint.now() == step {
			if ok, _ := f.child.goOwn(step, was, user); !ok {
				went = false
			}
		}
	}
	return went, false
}

// windows is all, z and the frames in it.
func (z *Zero) windows(all []*Zero) []*Zero {
	all = append(all, z)
	for _, f := range z.childFrames() {
		if f.child != nil {
			all = f.child.windows(all)
		}
	}
	return all
}

// jointLength is history.length: how many steps Back and Forward go over,
// the page's and its frames'.
func (z *Zero) jointLength() int { return z.topEngine().hist.joint.size() }
