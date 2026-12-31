package web

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/render"
	"github.com/undefinedopcode/zeropoint/internal/text"
)

// The page on its own thread (docs/page-thread-design.md; a prototype,
// with ZeroOptions.Thread). A goroutine of the page's own runs its
// scripts, styles, lays out and records its picture; the window paints
// the last picture it recorded, and what the window and the app ask of
// the page is posted to it, so neither waits while the page is busy.
//
// Without a thread (the default, and in tests) the same calls run at
// once, on the caller's goroutine, as they always have.

// pageThread is a page's goroutine and what passes between it and the
// window.
type pageThread struct {
	framed    time.Time     // when the last frame was done, and what it
	frameCost time.Duration // took (the page's goroutine's own)
	parseWait bool          // a frame's put off till later (parseDue; likewise)

	// turn is held by the page's goroutine while it does anything: a page
	// and the popups it opens, each with a goroutine of its own, share an
	// engine (joinAgent) and reach into each other, so they have one turn
	// between them. The window's side never waits for it, and what has it
	// never waits for another page's goroutine.
	turn *sync.Mutex

	kickc chan struct{} // (buffered: one kick's enough)
	done  chan struct{} // closed when the goroutine's ended

	mu       sync.Mutex
	queue    []threadPost
	dirty    bool // something happened: record the page again
	painted  bool // the window has painted the last frame committed
	closed   bool
	hidden   bool      // the page isn't seen (SetVisible)
	hidAt    time.Time // when it was last laid out, hidden
	hidWait  bool      // it's to be again, once hiddenFrame has passed
	uiWake   func()
	ts       *text.System
	theme    *zp.Theme
	reduced  bool
	frameReq bool          // the window asks for a frame (an animation)
	moved    bool          // the wheel moved the page in a yield, not yet recorded
	scroll   *zp.WebScroll // the wheel's turn posted last, not yet the page's
	// move is the pointer's moves the page hasn't had (Pointer); movedAt
	// is when it last had some (the page's goroutine's), and moveTimed
	// says it's to be woken when it may have more.
	move      []zp.WebPointer
	movedAt   time.Time
	moveTimed bool
	// rafReq: the page asked for an animation frame (requestAnimationFrame),
	// which isn't a change to show: if its callbacks change nothing,
	// they're run again a frame's time later without recording the page
	// (rafTicks of them since it was last recorded).
	rafReq   bool
	rafTicks int
	// ticking: the next frame's time, with nothing recorded, is timed
	// (the window painting meanwhile, for something else, doesn't bring
	// it on).
	ticking bool
	// gave is when the window was last given a frame, and dropped counts
	// those it wasn't (for tests): nothing on them had changed.
	gave    time.Time
	dropped atomic.Int64
	crashes int        // panics since a frame was last recorded (the page's goroutine's)
	told    told       // (the page's goroutine's)
	verify  *pageFrame // what verifyFrame records into
	// What the window is told (Update), handed over at each commit.
	state threadState

	// frameMu is held by the window while it puts the latest frame into
	// its own, and by the page while it commits a new one.
	frameMu sync.Mutex
	latest  *threadFrame
	// shown is the frame the window is painting with: what it reads of
	// the page is all of this one, whatever the page commits meanwhile.
	// taken: the window took it as it started its frame (TakeFrame).
	shown *threadFrame
	taken bool
}

// threadFrame is a frame the page committed: its picture, and what the
// window reads of it without asking the page.
type threadFrame struct {
	*pageFrame
	ctls    []zp.WebControl
	ctlGen  uint64
	theme   *zp.Theme // the controls'
	places  []zp.WebControlPlace
	seq     uint64 // counts them
	scrollY float32
}

// take makes the last frame committed the one shown. early: the window's
// frame is starting, and this is to be the one it paints.
func (th *pageThread) take(early bool) *threadFrame {
	th.frameMu.Lock()
	defer th.frameMu.Unlock()
	if early || !th.taken || th.shown == nil {
		th.shown = th.latest
	}
	th.taken = early
	return th.shown
}

// threadPost is something posted to the page; inTask: it may run in a
// long task's yields (the wheel).
type threadPost struct {
	f      func()
	inTask bool
}

// threadState is what Update hands the window.
type threadState struct {
	seq       uint64 // the frame it was handed over with
	cursor    zp.Cursor
	input     zp.WebTextInput
	selReq    *zp.SelectionChanged
	focusReq  string
	committed bool
}

// told is what the window was last told of the page's state (Update
// reads it): if it's changed, the window's woken, a frame recorded or
// not.
type told struct {
	url, title string
	loading    bool
	prog       float32
	back, fwd  bool
	cursor     zp.Cursor
	input      zp.WebTextInput
}

// startThread gives z a goroutine of its own; turn is its opener's (nil:
// it has none).
func (z *Zero) startThread(turn *sync.Mutex) {
	if turn == nil {
		turn = &sync.Mutex{}
	}
	th := &pageThread{turn: turn, kickc: make(chan struct{}, 1), done: make(chan struct{}), painted: true}
	z.th = th
	z.wake = func() { th.kick(true) }
	z.hostWorks = true // scripts run in the loop, not in Paint
	z.yieldFn = z.threadYield
	go z.threadLoop()
}

// wakeWindow has the window look at the page again.
func (th *pageThread) wakeWindow() {
	th.mu.Lock()
	wake := th.uiWake
	if th.hidden {
		wake = nil
	}
	th.mu.Unlock()
	if wake != nil {
		wake()
	}
}

// kick wakes the page's goroutine; dirty: something happened that may
// change the picture.
func (th *pageThread) kick(dirty bool) {
	if dirty {
		th.mu.Lock()
		th.dirty = true
		th.mu.Unlock()
	}
	select {
	case th.kickc <- struct{}{}:
	default:
	}
}

// post runs f on the page's goroutine, after what's been posted before.
// Without a thread it runs now.
func (z *Zero) post(f func()) { z.postAs(f, false) }

// postAs is post; inTask: f may run in a long task's yield, before the
// task's done (threadYield).
func (z *Zero) postAs(f func(), inTask bool) { z.postIn(f, inTask, true) }

// postQuiet is post for what isn't of itself a change to show.
func (z *Zero) postQuiet(f func()) { z.postIn(f, false, false) }

// postIn queues f; dirty: it may change what's shown.
func (z *Zero) postIn(f func(), inTask, dirty bool) {
	th := z.th
	if th == nil {
		f()
		return
	}
	th.mu.Lock()
	if th.closed {
		th.mu.Unlock()
		return
	}
	th.flushMove(z)
	th.queue = append(th.queue, threadPost{f, inTask})
	th.dirty = th.dirty || dirty
	th.mu.Unlock()
	th.kick(false)
}

// call runs f on the page's goroutine and waits for it, at most d: false
// if the page was too busy (f may still run later).
func (z *Zero) call(d time.Duration, f func()) bool {
	if z.th == nil {
		f()
		return true
	}
	done := make(chan struct{})
	z.post(func() { f(); close(done) })
	select {
	case <-done:
		return true
	case <-time.After(d):
		return false
	}
}

// threadLoop is the page's goroutine: it runs what's posted, the page's
// scripts, and records a frame when something's changed and the window
// has painted the last one.
//
// A panic in it (a bug of ours) ends the page, not the program: the page
// is replaced by one that says so (crashed).
func (z *Zero) threadLoop() {
	defer close(z.th.done)
	for !z.threadTurns() {
	}
}

// threadTurns is threadLoop's loop; it returns whether the thread's
// closed (false: the page crashed, and the loop goes on with another).
func (z *Zero) threadTurns() (closed bool) {
	th := z.th
	var q []threadPost
	held := false
	defer func() {
		if held {
			th.turn.Unlock()
		}
	}()
	defer func() {
		if x := recover(); x != nil {
			z.crashed(x, q)
		}
	}()
	for {
		if held {
			th.turn.Unlock()
			held = false
		}
		<-th.kickc
		th.turn.Lock()
		held = true
		th.mu.Lock()
		if th.closed { // (with the page that opened it, or by it)
			th.mu.Unlock()
			return true
		}
		if th.move != nil {
			if wait := moveEvery - time.Since(th.movedAt); wait <= 0 {
				th.flushMove(z)
			} else if !th.moveTimed {
				th.moveTimed = true
				time.AfterFunc(wait, func() {
					th.mu.Lock()
					th.moveTimed = false
					th.mu.Unlock()
					th.kick(false)
				})
			}
		}
		q = th.queue
		th.queue = nil
		th.mu.Unlock()
		for len(q) > 0 {
			p := q[0]
			q = q[1:]
			p.f()
		}
		th.mu.Lock()
		closed := th.closed
		th.mu.Unlock()
		if closed {
			return true
		}
		z.runUnseen()
		z.work()
		later := z.later
		z.later = nil
		for _, f := range later {
			f()
		}
		stale := z.layoutStale()
		z.mu.Lock()
		other := z.doc != z.cur
		z.mu.Unlock()
		putOff := !other && z.parseDue()
		th.mu.Lock()
		th.dirty = th.dirty || stale
		ts, ready := th.ts, th.painted && (th.dirty || th.frameReq)
		// Only animation frame callbacks to run: their own tick, unless
		// it's been a while (a second) since the page was recorded, which
		// it then is: a page shown goes on (the window paints it, and asks
		// for the next), one not shown stops there (it doesn't).
		hidden := th.hidden
		tick := !ready && !hidden && th.painted && th.rafReq && ts != nil && th.rafTicks < rafTicksMax
		ready = ready || th.painted && th.rafReq && ts != nil && !tick
		if hidden {
			ready = stale && ts != nil && th.hiddenDue(other)
		}
		if putOff {
			ready, tick = false, false
		}
		if ready && ts != nil {
			th.dirty, th.frameReq, th.painted, th.rafReq, th.rafTicks = false, false, false, false, 0
		}
		if tick {
			th.painted, th.rafReq, th.ticking = false, false, true
			th.rafTicks++
		}
		skipped := !ready && !tick && th.painted && !hidden && !putOff
		th.mu.Unlock()
		gave := false
		if ready && ts != nil {
			t := time.Now()
			gave = z.threadFrame(ts)
			th.framed = time.Now()
			if th.frameCost = th.framed.Sub(t); other {
				th.frameCost = 0 // (a document's first: starting its scripts, more than drawing it)
			}
		}
		if verifyFrames && skipped && ts != nil {
			z.verifyFrame(ts)
		}
		z.tellWindow(gave && !hidden)
		if tick {
			time.AfterFunc(time.Second/60, func() {
				th.mu.Lock()
				th.painted, th.ticking = true, false
				th.mu.Unlock()
				th.kick(false)
			})
		}
		if ready && ts != nil {
			th.crashes = 0
		}
	}
}

// parseShare is how many times as long as a frame took the page's parser
// and scripts have before the next, while there's more to parse, and
// parseWaitMost the longest that puts one off: each frame lays out and
// styles what's come since the last, so the more there are the later the
// page is whole.
const (
	parseShare    = 3
	parseWaitMost = 300 * time.Millisecond
)

// parseDue says whether a frame of the page being parsed is to wait: it's
// not to be shown yet, or the last was just now (it's woken for it then).
func (z *Zero) parseDue() bool {
	th := z.th
	if z.cur == nil || !z.cur.coming.Load() {
		return false
	}
	th.frameMu.Lock()
	shown := th.latest != nil
	th.frameMu.Unlock()
	if shown && z.holdsPicture() {
		return true // (its end wakes the page)
	}
	wait := min(parseShare*th.frameCost, parseWaitMost) - time.Since(th.framed)
	if wait <= 0 {
		return false
	}
	if !th.parseWait {
		th.parseWait = true
		time.AfterFunc(wait, func() { z.postQuiet(func() { th.parseWait = false }) })
	}
	return true
}

// tellWindow wakes the window if what it's told of the page (its address,
// title, cursor, effects: Update) changed without a frame recorded
// (recorded: one was, and woke it).
func (z *Zero) tellWindow(recorded bool) {
	th := z.th
	z.recursor()
	cursor := z.cursor
	if fo := z.frameOver; fo != nil {
		cursor = fo.cursor
	}
	var sel *zp.SelectionChanged
	focus := ""
	if z.form != nil && z.form.selReq != nil {
		sel, z.form.selReq = z.form.selReq, nil
	}
	if z.form != nil && z.form.focusReq != "" {
		focus, z.form.focusReq = z.form.focusReq, ""
	} else if z.frameFocusReq != "" {
		focus = z.frameFocusReq
	}
	z.frameFocusReq = ""
	input := z.textInput()
	z.mu.Lock()
	now := told{loading: z.loading, prog: z.prog, back: z.hist.CanBack(), fwd: z.hist.CanForward(), cursor: cursor, input: input}
	if u := z.hist.Asked(); u != "" {
		now.url = u
	}
	if z.doc != nil {
		now.title = z.doc.title
	}
	effects := len(z.effects) > 0
	z.mu.Unlock()
	if recorded || now == th.told && !effects && sel == nil && focus == "" {
		th.told = now
		return
	}
	th.told = now
	th.mu.Lock()
	th.state.cursor, th.state.input = cursor, input
	if sel != nil {
		th.state.selReq = sel
	}
	if focus != "" {
		th.state.focusReq = focus
	}
	wake := th.uiWake
	th.mu.Unlock()
	if wake != nil {
		wake()
	}
}

// layoutStale: the page laid out isn't the one to show (a document came,
// an image, the sheets that came late, the view changed), which only a
// frame lays out. So for the frames in it: one's scripts' tasks wait till
// its document's laid out.
func (z *Zero) layoutStale() bool {
	z.mu.Lock()
	d := z.doc
	stale := d != nil && (d != z.cur || z.page == nil || d.needs.has(dueLate))
	imgGen := z.imgGen
	z.mu.Unlock()
	if !stale && d != nil && imgGen != z.laid.img {
		gen, wait := z.imagesDue(d, imgGen)
		if stale = gen != z.laid.img; !stale {
			z.wakeForImages(wait)
		}
	}
	if stale || z.page == nil || z.reader {
		return stale
	}
	for _, f := range z.frames {
		if f.child.layoutStale() {
			return true
		}
	}
	return false
}

// wakeForWork wakes the page's goroutine for work (a task queued), which
// isn't of itself a change to show: what the work changes is (the page
// restyled or laid out, a canvas drawn); unthreaded, the toolkit's woken.
func (z *Zero) wakeForWork() {
	if th := z.top().th; th != nil {
		th.kick(false)
		return
	}
	z.restyled()
}

// changed notes that the picture changed (outside a frame's painting,
// which shows it): the page's recorded again.
func (z *Zero) changed() {
	if !z.top().frameNow.IsZero() {
		return
	}
	if th := z.top().th; th != nil {
		th.mu.Lock()
		th.dirty = true
		th.mu.Unlock()
	}
}

// rafTicksMax is how many animation frames run without the page being
// recorded (its callbacks changing nothing) before it is, to see that
// the window still shows it.
const rafTicksMax = 60

// frameWanted asks for an animation frame (requestAnimationFrame): on a
// page with its own thread, without counting as a change to show (its
// callbacks may make one); otherwise a frame of the toolkit's.
func (z *Zero) frameWanted() {
	th := z.top().th
	if th == nil {
		z.restyled()
		return
	}
	th.mu.Lock()
	th.rafReq = true
	th.mu.Unlock()
	th.kick(false)
}

// frameDue reports whether a frame's work (animation frame callbacks)
// may run now: on a page with its own thread, once the window has shown
// the last frame (it then asks for the next), so they run at the
// window's rate, and not while it isn't showing the page; otherwise
// whenever the toolkit runs the page's work (a frame's).
func (z *Zero) frameDue() bool {
	th := z.top().th
	if th == nil {
		return !z.top().unseen
	}
	th.mu.Lock()
	defer th.mu.Unlock()
	return th.painted && !th.hidden && th.ts != nil // (nil: a popup not shown yet)
}

// hiddenDue says whether a page that isn't seen is to be laid out now
// (it needs it): what its scripts wait for is, though not at every image
// that comes; other: it's another document (th.mu held).
func (th *pageThread) hiddenDue(other bool) bool {
	wait := hiddenFrame - time.Since(th.hidAt)
	if other || wait <= 0 {
		th.hidAt = time.Now()
		return true
	}
	if !th.hidWait {
		th.hidWait = true
		time.AfterFunc(wait, func() {
			th.mu.Lock()
			th.hidWait = false
			th.mu.Unlock()
			th.kick(false)
		})
	}
	return false
}

// threadYield is a long task's yield, on the page's goroutine: what may
// run before the task's done does (the wheel), and if it moved the
// page, it's recorded again as it was last laid out (as the window
// paints it in a yield, unthreaded: zerowork.go).
func (z *Zero) threadYield() {
	th := z.th
	th.mu.Lock()
	var now []threadPost
	rest := th.queue[:0:0]
	for _, p := range th.queue {
		if p.inTask {
			now = append(now, p)
		} else {
			rest = append(rest, p)
		}
	}
	th.queue = rest
	th.mu.Unlock()
	for _, p := range now {
		p.f()
	}
	gliding := z.gliding()
	th.mu.Lock()
	th.moved = th.moved || len(now) > 0 || gliding
	ts, ready := th.ts, th.painted && th.moved && !th.hidden
	if ready && ts != nil {
		th.painted, th.moved = false, false
	}
	th.mu.Unlock()
	if ready && ts != nil {
		z.threadFrame(ts)
	}
}

// sameFor is how long a page whose picture doesn't change is recorded
// without the window having a frame of it: then it does, to see that it
// still shows the page.
const sameFor = time.Second

// drop leaves out f, recorded and just as the last frame: the window
// has nothing to paint, and the next comes a frame's time from now.
func (th *pageThread) drop(f *pageFrame) {
	th.frameMu.Lock()
	th.latest.animate = false // (this keeps the time, not the window)
	th.frameMu.Unlock()
	th.dropped.Add(1)
	th.mu.Lock()
	th.ticking = true
	th.mu.Unlock()
	animate := f.animate // (f is recorded into again before then)
	time.AfterFunc(motionFrame, func() {
		th.mu.Lock()
		th.painted, th.ticking = true, false
		th.frameReq = th.frameReq || animate
		th.mu.Unlock()
		th.kick(false)
	})
}

// sameControls says whether the page's controls are the same in f and g:
// none, or nothing's touched them (each layout counts as touching).
func (f *threadFrame) sameControls(g *threadFrame) bool {
	return len(f.ctls)+len(g.ctls) == 0 || f.ctlGen == g.ctlGen && f.theme == g.theme
}

// threadFrame records the page and commits it, and wakes the window; it
// reports whether it did (not if nothing on it changed).
func (z *Zero) threadFrame(ts *text.System) bool {
	th := z.th
	z.mu.Lock()
	w, h, scale := z.w, z.h, z.scale
	z.mu.Unlock()
	th.mu.Lock()
	reduced, theme, hidden := th.reduced, th.theme, th.hidden
	th.mu.Unlock()
	if w <= 0 || h <= 0 {
		th.mu.Lock()
		th.painted = true
		th.mu.Unlock()
		return false
	}
	f := z.record(ts, w, h, max(scale, 1), time.Now(), reduced)
	if th.latest != nil && z.holdsPicture() {
		z.recN--
		th.drop(f)
		return false
	}
	z.mu.Lock()
	k := z.zoomed()
	z.mu.Unlock()
	tf := &threadFrame{pageFrame: f, scrollY: z.scrollDrawn() * k, theme: theme}
	tf.ctlGen, tf.places = z.controlsGenHere(), z.placesHere()
	if theme != nil {
		if old := th.latest; old != nil && old.ctlGen == tf.ctlGen && old.theme == theme {
			tf.ctls = old.ctls
		} else {
			tf.ctls, _ = z.controlsHere(theme)
		}
	}
	if old := th.latest; old != nil && !hidden && time.Since(th.gave) < sameFor && old.sameControls(tf) &&
		old.scrollY == tf.scrollY && slices.Equal(old.places, tf.places) && f.same(old.pageFrame) {
		z.recN-- // (it isn't committed: its buffer's free again)
		th.drop(f)
		return false
	}
	th.gave = time.Now()
	// What the window's told.
	z.recursor()
	cursor := z.cursor
	if fo := z.frameOver; fo != nil {
		cursor = fo.cursor
	}
	var sel *zp.SelectionChanged
	focus := ""
	if z.form != nil && z.form.selReq != nil {
		sel, z.form.selReq = z.form.selReq, nil
	}
	if z.form != nil && z.form.focusReq != "" {
		focus, z.form.focusReq = z.form.focusReq, ""
	} else if z.frameFocusReq != "" {
		focus = z.frameFocusReq
	}
	z.frameFocusReq = ""
	th.frameMu.Lock()
	if th.latest != nil {
		tf.seq = th.latest.seq + 1
	}
	th.latest = tf
	th.frameMu.Unlock()
	th.mu.Lock()
	th.state.cursor, th.state.committed, th.state.seq = cursor, true, tf.seq
	th.state.input = z.textInput()
	if sel != nil {
		th.state.selReq = sel
	}
	if focus != "" {
		th.state.focusReq = focus
	}
	wake := th.uiWake
	if th.hidden {
		wake = nil
	}
	th.mu.Unlock()
	if wake != nil {
		wake()
	}
	z.ariaStale()
	return true
}

// ----------------------------------------- the window's side, threaded --

// threadPaint puts the last frame the page committed into the window's,
// and asks for the next.
func (z *Zero) threadPaint(p *zp.Painter) {
	th := z.th
	t := canvasx.Of(p)
	th.mu.Lock()
	th.ts, th.reduced = t.Text, p.ReducedMotion()
	th.mu.Unlock()
	f := th.take(false)
	th.frameMu.Lock()
	animate := false
	stale := false
	if f != nil {
		stale = f.atlas != t.Text.AtlasGeneration()
		f.putGlyphs(t, !stale)
		animate = f.animate
	} else {
		w, h := p.Size()
		p.Rect(0, 0, w, h, zp.RGB(255, 255, 255))
	}
	th.frameMu.Unlock()
	th.mu.Lock()
	th.painted = th.painted || !th.ticking
	if animate {
		th.frameReq = true
	}
	th.mu.Unlock()
	th.kick(stale)
	if animate {
		p.Animate()
	}
}

// putGlyphs is put, leaving the glyphs out if glyphs is false (the
// atlas they were placed in has been cleared since: the page records
// them again).
func (f *pageFrame) putGlyphs(t canvasx.Target, glyphs bool) {
	if glyphs {
		f.put(t)
		return
	}
	g := &pageFrame{list: f.list}
	g.list.Batches = nil
	for _, b := range f.list.Batches {
		if b.Kind != render.KindGlyph {
			g.list.Batches = append(g.list.Batches, b)
		}
	}
	g.put(t)
}

// threadUpdate is Update, threaded: what the page last committed.
func (z *Zero) threadUpdate(s *zp.WebState) {
	z.mu.Lock()
	if u := z.hist.Asked(); u != "" {
		s.URL = u
	}
	s.Title = ""
	if z.doc != nil {
		s.Title = z.doc.title
	}
	s.Loading, s.Progress = z.loading, z.prog
	s.CanBack, s.CanForward = z.hist.CanBack(), z.hist.CanForward()
	z.awake(s)
	s.Effects = append(s.Effects, z.effects...)
	z.effects = z.effects[:0]
	z.mu.Unlock()
	th := z.th
	// What's asked of a control waits for the frame that has the control
	// (that frame's commit wakes the window).
	seq := ^uint64(0)
	th.frameMu.Lock()
	if th.taken && th.shown != nil {
		seq = th.shown.seq
	}
	th.frameMu.Unlock()
	th.mu.Lock()
	s.Cursor, s.Editing = th.state.cursor, th.state.input
	due := th.state.seq <= seq
	if due && th.state.selReq != nil {
		s.SelectControl, th.state.selReq = th.state.selReq, nil
	}
	if due && th.state.focusReq != "" {
		s.FocusControl, th.state.focusReq = th.state.focusReq, ""
	}
	th.mu.Unlock()
}

// threadControls are the controls the page last committed.
func (z *Zero) threadControls(t *zp.Theme) ([]zp.WebControl, uint64) {
	th := z.th
	th.mu.Lock()
	changed := th.theme != t
	th.theme = t
	th.mu.Unlock()
	if changed {
		th.kick(true)
	}
	th.frameMu.Lock()
	defer th.frameMu.Unlock()
	if f := th.shown; f != nil {
		return f.ctls, f.ctlGen
	}
	return nil, 0
}

// closeHere closes z from its own page's goroutine, or that of a page it
// takes turns with: without waiting.
func (z *Zero) closeHere() {
	z.doClose()
	if th := z.th; th != nil {
		th.mu.Lock()
		th.closed = true
		th.mu.Unlock()
		th.kick(false)
	}
}

// closeThread ends the page's goroutine, after it's closed the page.
func (z *Zero) closeThread() {
	th := z.th
	z.interruptScripts()
	z.post(func() {
		z.doClose()
		th.mu.Lock()
		th.closed = true
		th.mu.Unlock()
	})
	select {
	case <-th.done:
	case <-time.After(3 * time.Second):
	}
}

// ------------------------------------------------- the calls, routed --

// Async reports that input's answered on the page's own thread, which
// wakes the window if anything changes (zp.WebAsync).
func (z *Zero) Async() bool { return z.th != nil }

func (z *Zero) Pointer(e zp.WebPointer) {
	if th := z.th; th != nil && e.Action == zp.WebMove {
		th.mu.Lock()
		if m := th.move; m != nil && (m[0].Held != e.Held || m[0].Button != e.Button || m[0].Mods != e.Mods || m[0].Relative != e.Relative) {
			th.flushMove(z)
		}
		th.move = append(th.move, e)
		th.mu.Unlock()
		th.kick(false)
		return
	}
	z.post(func() { z.doPointer(e) })
}

// moveEvery is how often the page has the pointer's moves at most. As in
// browsers, one that's rested has the first at once, and those that come
// before the next is due are one (they come 125 to 8000 a second, by the
// mouse); a press, a key or anything else posted has them go before it.
const moveEvery = time.Second / 120

// flushMove queues the pointer's moves waiting, as one (th.mu held).
func (th *pageThread) flushMove(z *Zero) {
	if ms := th.move; ms != nil {
		th.move = nil
		th.queue = append(th.queue, threadPost{f: func() { z.doMoves(ms) }})
	}
}

// doMoves gives the page the pointer's moves as one, to the last.
func (z *Zero) doMoves(ms []zp.WebPointer) {
	th := z.th
	th.movedAt = time.Now()
	e := ms[len(ms)-1]
	if e.Held {
		// (Hovering, what it changes says so: a hover style, the cursor.)
		th.mu.Lock()
		th.dirty = true
		th.mu.Unlock()
	}
	z.merged = ms
	z.doPointer(e)
	z.merged = nil
}

func (z *Zero) Key(e zp.WebKey) bool {
	if z.th == nil {
		return z.doKey(e)
	}
	z.post(func() { z.doKey(e) })
	return true
}

func (z *Zero) ControlEvent(e zp.Event) { z.post(func() { z.doControlEvent(e) }) }

// ControlKey, threaded, can't wait to hear whether the page used the
// key: the control has it at once, and the page after, except Tab,
// which the page uses to move its focus.
func (z *Zero) ControlKey(id string, e zp.WebKey) bool {
	if z.th == nil {
		return z.doControlKey(id, e)
	}
	if _, sub := fieldID(id); sub != "" {
		return false // a picker's: the toolkit's own
	}
	z.post(func() { z.doControlKey(id, e) })
	return e.Key == zp.KeyTab && e.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) == 0
}

// ContextMenu, threaded, waits a little for the page (it needs to know
// what's under the pointer): if it's busy, the menu has only what goes
// for any page.
func (z *Zero) ContextMenu(t *zp.Theme) *zp.El {
	if z.th == nil {
		return z.doContextMenu(t)
	}
	got := make(chan *zp.El, 1)
	z.post(func() { got <- z.doContextMenu(t) })
	select {
	case el := <-got:
		return el
	case <-time.After(150 * time.Millisecond):
		return zp.Menu(t, z.pageMenuItems(t)...)
	}
}

func (z *Zero) Load(loc string)           { z.navPost(func() { z.doLoad(loc) }) }
func (z *Zero) LoadHTML(src, base string) { z.navPost(func() { z.doLoadHTML(src, base) }) }
func (z *Zero) Back()                     { z.navPost(z.doBack) }
func (z *Zero) Forward()                  { z.navPost(z.doForward) }
func (z *Zero) Reload()                   { z.navPost(z.doReload) }

// ReloadPastCache is Reload with nothing taken from the HTTP cache, for
// the page or what it uses: a browser's hard reload.
func (z *Zero) ReloadPastCache() { z.navPost(func() { z.reloadNav(false, true) }) }

func (z *Zero) SetDark(dark bool) { z.post(func() { z.doSetDark(dark) }) }
func (z *Zero) SetReader(on bool) { z.post(func() { z.doSetReader(on) }) }

// navPost posts a navigation; threaded, the page's script running now
// (if one is) is stopped first, as a browser leaving a page does.
func (z *Zero) navPost(f func()) {
	if z.th != nil {
		z.interruptScripts()
	}
	z.post(f)
}

func (z *Zero) Close() {
	if z.th == nil {
		z.doClose()
		return
	}
	z.closeThread()
}

// ConsoleEval runs src in the page, as the devtools' console does, and
// logs it and what it gave. Threaded, a page busy with a script runs it
// once the script's done (StopScript stops it).
func (z *Zero) ConsoleEval(src string) {
	z.addConsole(ConsoleEntry{Level: "input", Text: src})
	if z.th != nil && z.ScriptBusy() {
		z.addConsole(ConsoleEntry{Level: "info", Text: "The page is running a script: this runs when it's done. (Stop script stops it.)"})
	}
	z.post(func() { z.doConsoleEval(src) })
}

// ScriptBusy says whether the page's scripts are running a task now
// (safe from any goroutine).
func (z *Zero) ScriptBusy() bool {
	e := z.jsLive.Load()
	if e == nil {
		return false
	}
	e.stopMu.Lock()
	defer e.stopMu.Unlock()
	return e.busy
}

// StopScript stops the task the page's scripts are running, if they are
// (safe from any goroutine): it ends as a script that ran too long
// does.
func (z *Zero) StopScript() {
	if z.ScriptBusy() {
		z.interruptScripts()
		z.addConsole(ConsoleEntry{Level: "warn", Text: "Stopped the page's script."})
	}
}

// Threaded says whether the page has a goroutine of its own
// (ZeroOptions.Thread).
func (z *Zero) Threaded() bool { return z.th != nil }
