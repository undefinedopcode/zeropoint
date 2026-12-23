//go:build sobek

package web

import (
	"cmp"
	"context"
	_ "embed"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/canvas2d"
	"github.com/undefinedopcode/zeropoint/web/internal/sobek"
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Scripts, on sobek (Grafana's fork of goja, pure Go, for its ES modules;
// goja was chosen over modernc's QuickJS for how cleanly it binds Go
// objects: see the A8 card). A document gets a scriptEnv when
// it's shown whole; everything in it runs on the UI thread, from the
// engine's layout, as tasks from a queue with a time budget per frame, so
// a busy page can't hold the app up. Promise jobs (microtasks) run as
// each task's call returns, as sobek does. Network replies, timers and the
// like arrive from other goroutines by post.
//
// The scope is light scripting: menus, tabs, collapsing comments, simple
// widgets. Single-page apps are Backend B's.

// Budgets: how long tasks may run in one frame, and how long one task may
// run before it's stopped.
var (
	scriptFrameBudget = 8 * time.Millisecond
	scriptTaskLimit   = 3 * time.Second
	scriptRunLimit    = 5 * time.Second // a script's or module's top level
)

//go:embed zscript_prelude.js
var scriptPrelude string

//go:embed zscript_ifaces.js
var scriptIfaces string

// scriptEnv is a document's scripting: its JS runtime and event loop.
type scriptEnv struct {
	// cssom: a style attribute is being set through CSSOM (el.style)
	cssom bool
	// toggles are the <details> with a toggle event to come, and
	// whether each was open.
	toggles map[*dom.Node]bool
	// history is the window's History (its pushState and replaceState
	// act on the History they're called on: historyOwner).
	history sobek.Value
	// custom holds setCustomValidity's messages.
	custom map[*dom.Node]string
	// The window graph's callbacks into the prelude (zscriptframe.go):
	// a message arrived, the frames changed (and what they were).
	winMessageFn, framesFn sobek.Value
	// loadAsked is when the window's load was first due; loadWait says it
	// waits for frames (loadWhenFramesLoaded).
	loadAsked          time.Time
	sheetsComing       int // sheets on their way, which hold it back
	loadWait           bool
	loadTimer          bool                      // (a timer for the longest it waits is set)
	isTrustedGet       sobek.Value               // every event's own isTrusted
	storageNames       map[string]bool           // Storage's members, which items don't hide
	attrs              map[attrRef]*sobek.Object // Attr objects, one per element's attribute
	rectCtor, rectList sobek.Value               // DOMRect, and what makes a DOMRectList
	framesSig          string
	z                  *Zero
	d                  *zeroDoc
	winProxyFn         sobek.Value                   // the prelude's proxy for a window, by handle
	guests             []*scriptEnv                  // other windows' runtimes listening at its nodes
	writeBufs          map[*dom.Document]*dom.Writer // document.write's, for the documents open (other windows')
	vm                 *sobek.Runtime

	// waiting is >0 while a script waits on the network (a synchronous
	// XHR): the task's time limit waits too.
	waiting atomic.Int32
	// yielding is the time its tasks have yielded for, in all (ns).
	yielding atomic.Int64
	// busy says a task is running (stopMu holds it still): what stops
	// it from another goroutine (stop) may interrupt the runtime only
	// then, or the next task would be stopped instead.
	stopMu sync.Mutex
	busy   bool
	// measure is what geometry queries worked out without a layout, for
	// the tree's current version (measured).
	measure *measurement
	// flow are the children put in or taken out of each element since the
	// page was last laid out (a nil child: an attribute that changes its
	// box); flowOver says there were too many to keep.
	flow     map[*dom.Node][]*dom.Node
	flowOver bool
	// imgLoads are the images loading for scripts (src set), each with
	// its latest load's number: an earlier one's end is no event.
	imgLoads map[*dom.Node]int
	// imgsComing are how many images the window's load waits for
	imgsComing int
	imgSeq     int
	// corsImgs are whether servers let the page read images that
	// <img crossorigin> asked for, by credentials mode and URL.
	corsImgs map[string]*corsImage
	// trace: ZEROPOINT_WEB_TRACE is set, and the console gets what the
	// page does that it doesn't say (exceptions it catches, clicks and
	// whether anything heard them, navigations); calls counts listener
	// calls; tracing is set while a trace line is made.
	trace, tracing bool
	calls          int
	snapN          int // snapshots written (zscriptsnap.go)
	// capture is the element that set pointer capture (setPointerCapture)
	// till the button's released; mouseHeld says the page cancelled the
	// pointerdown, so the mouse events till the pointerup are withheld.
	capture   *dom.Node
	mouseHeld bool
	// onLayout is called, as a task, after the page is laid out, while
	// ResizeObservers watch (host.onLayout); layoutQueued says it's
	// waiting to be.
	onLayout     sobek.Callable
	layoutQueued bool
	// onSeen is called each frame the page is laid out for, while
	// IntersectionObservers watch (host.onSeen).
	onSeen sobek.Callable

	ctx context.Context
	// fetches are the streaming fetches under way, to cancel by id.
	fetches  map[int64]context.CancelFunc
	fetchSeq int64
	// sockets are the WebSockets open or opening, by id.
	sockets map[int64]*wsSocket
	wsSeq   int64
	cancel  context.CancelFunc

	mu     sync.Mutex
	queue  []func() // tasks, in order
	opened bool     // (its document was, to be written: the new engine's)
	closed bool

	// UI thread only.
	nodeSym   *sobek.Symbol
	wrappers  map[*dom.Node]*sobek.Object
	protos    map[string]*sobek.Object
	window    *sobek.Object
	listeners map[any]map[string][]*listener
	handlers  map[any]map[string]sobek.Value // onclick=… properties
	// attrFns are on<type> attributes compiled (attrHandler).
	attrFns map[*dom.Node]map[string]attrFn
	// animObj makes the object an animation event's animation is.
	animObj   sobek.Value
	progMoved bool
	types     map[string]int // listeners by event type (to skip dispatching)
	timers    map[int]*jsTimer
	timerID   int
	rafs      []rafCall
	mqls      []*mediaRef // the MediaQueryLists with change listeners
	rafID     int
	running   *dom.Node // the <script> running (document.currentScript)
	ran       map[*dom.Node]bool
	csp       []*cspPolicy               // the document's Content Security Policies (csp.go)
	bases     map[*dom.Document]baseMemo // documents' base URLs, while their trees are unchanged
	inOrder   []*orderedRun              // inserted scripts that run in order (async false), waiting
	parsing   bool                       // the page's own scripts are running (document.write works)
	ready     string
	// milestones are when the document's loading reached each point
	// (Navigation Timing's dom* and loadEvent*), in page time.
	milestones map[string]float64
	// textSels are text controls' selections as scripts set them.
	textSels map[*dom.Node]*textSel
	// The prelude's hooks for ports (a message for one, a new one, the
	// messages waiting at one, one's other end closed), broadcast
	// channels' messages, and a Blob's contents.
	portMsgFn, portMakeFn, portTakeFn, portCloseFn, bcMsgFn, blobBytesFn, streamInFn sobek.Value
	// IndexedDB's: the key its databases are kept under ("" an opaque
	// origin), the hook its events come to the scripts by, and the
	// transactions' deactivation once a task's done (armed: due).
	idbKey    string
	idbKeySet bool
	// A worker's owner's origin (what permissions are asked of) and
	// whether that's of its top page's origin: a worker's own URL may be a
	// blob: or data: one.
	ownerOrigin             string
	ownerTop                bool
	idbHookFn, idbCleanupFn sobek.Value
	// mediaHookFn hears what media players tell their elements; media
	// are the players, by the ids the elements have.
	mediaHookFn   sobek.Value
	audio         audioState   // Web Audio contexts
	audioHookFn   sobek.Value  // hears what happens in them
	codecs        codecState   // WebCodecs' decoders and frames
	codecHookFn   sobek.Value  // hears from the decoders
	mcap          captureState // getUserMedia's tracks
	captureHookFn sobek.Value  // hears about permissions and tracks
	rtc           rtcState     // WebRTC's connections (webrtc.go)
	rtcHookFn     sobek.Value  // hears about them
	curEvent      sobek.Value  // the event whose listener runs (window.event), if any
	media         map[uint64]*mediaPlayer
	mediaUIs      map[*dom.Node]*mediaUI  // what media elements' controls show
	mediaCueShows map[*dom.Node][]vttShow // the text track cues they show
	mediaSeq      uint64
	mse           *mediaSources
	idbArmed      bool
	idbCleaning   bool
	// namedAt is the index of the window's and document's named elements.
	namedAt *namedIndex
	// selChanging are the controls with a selectionchange queued.
	selChanging map[*dom.Node]bool
	// canvases are the canvases scripts have drawn on or read, by node
	// and by the URL they're painted under; patTaint marks patterns of
	// cross-origin images.
	canvases   map[*dom.Node]*canvasEl
	canvasURLs map[string]*canvasEl
	patTaint   map[*canvas2d.Pattern]bool
	// MutationObserver (zscriptmut.go): observers made, registrations
	// in place, the script call DOM changes come from (records merge
	// within one), observers with records, and whether a delivery's
	// asked for.
	mutIDs, mutRegs, mutOp int
	mutPending             []*mutObs
	mutQueued              bool
	microtask              sobek.Callable
	// depth counts the guarded script calls running.
	depth int
	// encoding counts toBlob's encodes in progress (off the UI thread):
	// the page isn't settled until they've called back.
	encoding atomic.Int32
	// requests a script made that haven't answered yet (their answers not
	// yet queued): Settle waits for them
	netBusy atomic.Int32
	// domDirty says the tree changed (lay out again); sheetsDirty that its
	// style sheets did (style it again).
	domDirty, sheetsDirty bool
	shape                 uint64 // the tree's Shape when last laid out
	sizeW, sizeH          float32
	lastScreen            screenGeom              // as screenTick last saw it
	screenHook            func(screen, view bool) // the prelude's (host.onScreen)
	attrTypes             map[string]bool         // event types with on<type> attributes
	attrAt                [2]uint64               // the Shape and onGen they're for
	onGen                 uint64                  // counts on<type> attributes set by scripts
	selCache              map[string][]*css.Complex
	sameObjs              map[sameKey]*sobek.Object // same's
	queries               map[queryKey][]*dom.Node  // answers kept (queried)
	queryDoc              *dom.Document             // the document they're for…
	queryAt               uint64                    // …at its Version then
	scriptsComing         int
	clicking              map[*dom.Node]bool // click() running (no loops)
	edited                map[*dom.Node]bool // text fields typed in since focused (change on blur)
	mods                  *modLoader
	ce                    *ceRegistry
	unhandled             map[*sobek.Promise]bool // rejected, with nothing to catch it yet
	// slotRoots are shadow roots whose slots' assignees may have changed
	// this task; slotSeen what each slot had (for slotchange).
	slotRoots map[*dom.Node]bool
	slotSeen  map[*dom.Node][]*dom.Node
	templates map[*dom.Node]*dom.Node // <template>s' content
	storage   *webStorage
	session   *webStorage
	console   []string
	errors    int
	// Workers (zscriptworker.go): worker is the one this runtime is
	// (nil: a window's); workers are those it made, by id; the hooks
	// deliver messages and errors to Worker objects (workerMsgFn,
	// workerErrFn) and, in a worker, to its global scope (selfMsgFn,
	// selfErrFn). langGlobals are the language's own globals (a worker
	// keeps them). hostObj is the prelude's host functions.
	worker                                         *worker
	workers                                        map[uint64]*worker
	sharedUsed                                     map[*worker]bool // the shared workers it uses
	workerMsgFn, workerErrFn, selfMsgFn, selfErrFn sobek.Value
	inUncaught                                     bool
	// swClient is the window's document as service workers see it; swVer
	// the service worker a service worker's runtime runs; swEmitFn
	// zscript_sw.js's hook for what's sent it (serviceworker.go).
	swClient    *swClient
	swVer       *swVersion
	swEmitFn    sobek.Value
	langGlobals []string
	hostObj     *sobek.Object
	// ed is the document's selection and editing (editing.go); editFn
	// zscript_editing.js's function that edits as the user does.
	ed             editState
	hl             highlightState
	fs             fsState        // fullscreen.go
	pop            popState       // popover.go
	popHook        sobek.Callable // the prelude's popover invoker activation
	faceHook       sobek.Callable
	faceOn         bool
	dirtyVals      map[*dom.Node]string
	notes          notesState              // notification.go
	noteHookFn     sobek.Value             // hears notifications' events
	gp             gpState                 // gamepad.go
	gpHookFn       sobek.Value             // hears gamepads connecting and going
	speechHookFn   sobek.Value             // hears utterances start, end and fail
	speech         *speechState            // the utterance being spoken (speech.go)
	recHookFn      sobek.Value             // hears recognitions' events
	recs           map[float64]*recSession // the recognitions listening (recognition.go)
	credHookFn     sobek.Value             // hears credential requests answered
	credAborted    map[float64]bool        // credential requests the page stopped waiting for
	editFn, clipFn sobek.Value
	// links are its proxies of other windows' objects (zscriptrealm.go).
	links realmLinks
	// taskLimit and runLimit are how long a task, and a script's top
	// level, may run (a worker's are longer: it holds nothing up).
	taskLimit, runLimit time.Duration
}

type listener struct {
	fn      sobek.Value // a function, or an object with handleEvent
	capture bool
	once    bool
	passive bool // preventDefault does nothing in it
	removed bool
}

type jsTimer struct {
	refused  bool // a string the page's CSP refused (when it was set)
	fn       sobek.Value
	args     []sobek.Value
	interval time.Duration
	repeat   bool
	t        *time.Timer
	due      time.Time
	gone     bool
	id       int
}

type rafCall struct {
	id int
	fn sobek.Value
}

// windowKey is the window as an event target.
type windowKey struct{}

// newScriptEnv makes d's scripting and starts it: its scripts are fetched,
// then run in order as one task, then DOMContentLoaded and load.
func newScriptEnv(z *Zero, d *zeroDoc) *scriptEnv {
	e := envShell(z)
	e.begin(d)
	e.setup()
	e.startScripts()
	return e
}

// envShell is a runtime's scripting before it has a runtime: tasks can
// be posted to it (a worker's, made on the page's thread and started on
// its own), to run once it's begun.
func envShell(z *Zero) *scriptEnv {
	ctx, cancel := context.WithCancel(context.Background())
	return &scriptEnv{z: z, ctx: ctx, cancel: cancel, milestones: map[string]float64{},
		nodeSym: sobek.NewPrivateSymbol("node"), wrappers: map[*dom.Node]*sobek.Object{}, protos: map[string]*sobek.Object{},
		listeners: map[any]map[string][]*listener{}, handlers: map[any]map[string]sobek.Value{},
		types: map[string]int{}, timers: map[int]*jsTimer{}, ran: map[*dom.Node]bool{}, ready: "loading",
		clicking: map[*dom.Node]bool{}, edited: map[*dom.Node]bool{}, workers: map[uint64]*worker{},
		taskLimit: scriptTaskLimit, runLimit: scriptRunLimit}
}

// scriptCallDepth is how deep pages' JS calls go.
const scriptCallDepth = 10000

// begin gives e its runtime, for d (on the thread it runs on).
func (e *scriptEnv) begin(d *zeroDoc) {
	z := e.z
	e.d, e.vm = d, sobek.New()
	if e.worker == nil { // (a worker's goroutine isn't the UI's)
		e.vm.SetYield(e.yielded)
	}
	e.vm.SetFieldNameMapper(sobek.TagFieldNameMapper("json", true))
	// Calls as deep as a browser's (about Chrome's), past which a
	// RangeError: some scripts end a recursion by catching it.
	e.vm.SetCallDepthLimit(scriptCallDepth)
	// FinalizationRegistry callbacks come as tasks.
	e.vm.SetFinalizationScheduler(func(job func() error) {
		e.post(func() { e.guard("FinalizationRegistry callback", job) })
	})
	if os.Getenv("ZEROPOINT_WEB_TRACE") != "" {
		e.startTrace()
	}
	e.storage = z.storageFor(d.url)
	e.session = z.sessionFor(d.url)
	e.shape = d.dom.Shape
	d.dom.Changed = func(n *dom.Node) { e.changed(n) }
	d.dom.Validity = e.selectorValidity
	e.mods = newModLoader(e)
	e.unhandled = map[*sobek.Promise]bool{}
	e.vm.SetCompileGuard(e.cspEvalOK) // (CSP's 'unsafe-eval')
	e.vm.SetPromiseRejectionTracker(func(p *sobek.Promise, op sobek.PromiseRejectionOperation) {
		if op == sobek.PromiseRejectionReject {
			e.unhandled[p] = true
		} else {
			delete(e.unhandled, p)
		}
	})
}

// close stops the scripting: timers, network, the queue, its workers.
func (e *scriptEnv) close() {
	e.dropMessaging()
	e.dropIDB()
	e.dropMedia()
	e.dropBlobURLs()
	for _, w := range e.workers {
		w.terminate()
	}
	e.sharedLeave()
	e.swLeave()
	e.mu.Lock()
	e.closed = true
	e.queue = nil
	e.mu.Unlock()
	e.cancel()
	e.gpStop()
	e.speechStop()
	e.recStopAll()
	for _, t := range e.timers {
		if t.t != nil {
			t.t.Stop()
		}
	}
	if e.d != nil {
		e.d.dom.Changed = nil
		e.d.dom.Inserted, e.d.dom.Removed, e.d.dom.AttrChanged, e.d.dom.Observe = nil, nil, nil, nil
	}
}

// post queues a task, from any goroutine, and wakes the engine.
func (e *scriptEnv) post(f func()) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.queue = append(e.queue, f)
	e.mu.Unlock()
	e.z.wakeForWork()
}

// pending says whether tasks wait.
func (e *scriptEnv) pending() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.queue) > 0
}

// pump runs queued tasks until the queue's empty or the frame's budget is
// spent (UI thread); then the animation frame callbacks, when frame.
func (e *scriptEnv) pump(frame bool) {
	defer e.yieldTicks()()
	start := time.Now()
	for time.Since(start) < scriptFrameBudget {
		e.mu.Lock()
		if len(e.queue) == 0 || e.closed {
			e.mu.Unlock()
			break
		}
		f := e.queue[0]
		e.queue = e.queue[1:]
		e.mu.Unlock()
		t := time.Now()
		f()
		e.rejections()
		e.z.tl.span("task", e.z.frameName(), t)
	}
	if e.pending() {
		e.z.tl.overBudget()
	}
	if frame && e.fsBusy() {
		e.fsTick() // (the fullscreen steps come before the callbacks)
	}
	if frame {
		e.progressFrame()
	}
	if frame && len(e.rafs) > 0 {
		t := time.Now()
		e.z.stepDue = true
		calls := e.rafs
		e.rafs = nil
		now := e.vm.ToValue(e.now())
		for _, c := range calls {
			if c.fn != nil {
				e.call(c.fn, sobek.Undefined(), now)
			}
		}
		e.z.tl.span("animation frame", e.z.frameName(), t)
	}
	if e.pending() {
		e.z.restyled() // the rest next frame
	}
}

// rejections logs promises rejected with nothing to catch them, once a
// task's over (as browsers' "Uncaught (in promise)").
func (e *scriptEnv) rejections() {
	for p := range e.unhandled {
		delete(e.unhandled, p)
		e.errors++
		e.log("error", "Uncaught (in promise) "+promiseError(p).Error())
	}
}

// now is performance.now(): milliseconds since the page started.
func (e *scriptEnv) now() float64 {
	return e.since(time.Now())
}

// since is t as a page's time: milliseconds since its time origin, to
// 100µs (browsers coarsen it so, outside cross-origin isolation, against
// timing attacks).
func (e *scriptEnv) since(t time.Time) float64 {
	return float64(t.Sub(e.z.scriptStart).Microseconds()/100) / 10
}

// guard runs f, stopping it if it runs past the task limit, and logs what
// it throws (or that it was stopped).
func (e *scriptEnv) guard(what string, f func() error) {
	e.guardFor(e.taskLimit, what, f)
}

// guardFor is guard with a limit of its own: running a script or a
// module's top level gets longer than a callback (big bundles take a
// while, once).
func (e *scriptEnv) guardFor(limit time.Duration, what string, f func() error) {
	if err := e.guardErr(limit, f); err != nil {
		if e.worker != nil && e.worker.isGone() {
			return // stopped by terminate(), not by the script
		}
		e.errors++
		msg := err.Error()
		en := ConsoleEntry{Source: what}
		if ex, ok := err.(*sobek.Exception); ok {
			msg = ex.String()
			if short, full := frameSource(ex.Stack()); short != "" {
				en.Source, en.SourceURL = short, full
			}
		}
		en.Text = "Uncaught " + msg
		e.logEntry("error", what+": "+msg, en)
		if e.worker != nil {
			e.workerUncaught(err)
		}
	}
}

// guardErr runs f with a time limit, and gives what it threw (the
// console's own evaluation reports that itself).
func (e *scriptEnv) guardErr(limit time.Duration, f func() error) error {
	var mu sync.Mutex
	done, fired := false, false
	var t *time.Timer
	yielded := e.yielding.Load() // the window's turns (zerowork.go) aren't the script's
	mu.Lock()                    // t is set before the timer can read it
	t = time.AfterFunc(limit, func() {
		mu.Lock()
		defer mu.Unlock()
		if !done && e.waiting.Load() > 0 {
			// Waiting on the network: give it the limit again after.
			t.Reset(limit)
			return
		}
		if y := e.yielding.Load(); !done && y > yielded {
			t.Reset(time.Duration(y - yielded))
			yielded = y
			return
		}
		if !done { // not once f's over: that would stop what runs next
			fired = true
			e.vm.Interrupt("the script ran too long")
		}
	})
	mu.Unlock()
	if e.depth == 0 {
		e.stopMu.Lock()
		e.busy = true
		e.stopMu.Unlock()
	}
	e.depth++
	err := f()
	e.depth--
	t.Stop()
	mu.Lock()
	done = true
	e.stopMu.Lock()
	if e.depth == 0 {
		e.busy = false
	}
	e.vm.ClearInterrupt()
	e.stopMu.Unlock()
	stopped := fired
	mu.Unlock()
	if err == nil && stopped {
		err = fmt.Errorf("the script ran too long (stopped after %v)", limit)
	}
	e.idbCheckpoint()
	return err
}

// call calls a JS function (or an object's handleEvent) safely.
func (e *scriptEnv) call(fn sobek.Value, this sobek.Value, args ...sobek.Value) sobek.Value {
	var out sobek.Value
	f, ok := sobek.AssertFunction(fn)
	if !ok {
		o, isObj := fn.(*sobek.Object)
		if !isObj {
			return sobek.Undefined()
		}
		// An object's handleEvent: what looking it up throws, or that
		// it isn't a function, is the callback's exception.
		e.guard("a callback", func() error {
			var h sobek.Callable
			if ex := e.vm.Try(func() {
				var ok2 bool
				if h, ok2 = sobek.AssertFunction(o.Get("handleEvent")); !ok2 {
					panic(e.vm.NewTypeError("The object's handleEvent is not a function."))
				}
			}); ex != nil {
				return ex
			}
			var err error
			out, err = h(o, args...)
			return err
		})
		if out == nil {
			out = sobek.Undefined()
		}
		return out
	}
	e.guard("a callback", func() (err error) {
		out, err = f(this, args...)
		return
	})
	if out == nil {
		out = sobek.Undefined()
	}
	return out
}

// runBuiltin runs one of the engine's own scripts (the prelude and the
// like).
func (e *scriptEnv) runBuiltin(name, src string) (sobek.Value, error) {
	return e.vm.RunScript(name, src)
}

// builtin is run for one of the engine's own scripts.
func (e *scriptEnv) builtin(name, src string) { e.run(name, src) }

// hostBuiltin is builtin for a script that takes the host's operations,
// as __host (it deletes it).
func (e *scriptEnv) hostBuiltin(name, src string) {
	if e.hostObj == nil {
		return
	}
	e.vm.Set("__host", e.hostObj)
	e.builtin(name, src)
}

// run runs a script's source.
func (e *scriptEnv) run(name, src string) {
	e.guardFor(e.runLimit, name, func() error {
		t := time.Now()
		p, err := e.vm.CompileScript(name, src)
		e.z.tl.span("compile", name, t)
		if err != nil {
			return err
		}
		t = time.Now()
		_, err = e.vm.RunProgram(p)
		e.z.tl.span("run", name, t)
		return err
	})
}

// log records console output (and what scripts throw).
func (e *scriptEnv) log(level, msg string) { e.logEntry(level, msg, ConsoleEntry{Text: msg}) }

// logEntry is log, with the console's own line for it (msg is the line
// for the log file and Console).
func (e *scriptEnv) logEntry(level, msg string, en ConsoleEntry) {
	en.Level = level
	e.z.addConsole(en)
	line := level + ": " + msg
	if len(e.console) >= 200 {
		e.console = e.console[1:]
	}
	e.console = append(e.console, line)
	if e.z.consoleFn != nil {
		e.z.consoleFn(level, msg)
	} else if level == "error" {
		log.Printf("web: %s: %s", e.d.url, msg)
	}
}

// changed notes a change to the tree (dom.Document.Changed).
func (e *scriptEnv) changed(n *dom.Node) {
	if e.d.dom.Shape == e.shape {
		return // a class or a state: restyling sees to it
	}
	e.shape = e.d.dom.Shape
	e.domDirty = true
	// A style element's text or attributes, or a link's: the sheets.
	// (Elements put in or taken out are inserted's and removed's to
	// say: here n is their parent, and a <head> taking a script, as
	// pages load theirs, isn't a change of sheets.)
	// (Not one out of the document: a script making it before putting it
	// in.)
	if e.connected(n) {
		if n.Is(atom.Link) {
			e.sheetsDirty = true
		}
		for x := n; x != nil && !e.sheetsDirty; x = x.Parent {
			if x.Is(atom.Style) {
				e.sheetsDirty = true
			}
		}
	}
	e.z.restyled()
}

// sheetsMoved notes n put in or taken out: if it is or holds what the
// style sheets are made from, they're to be made again.
func (e *scriptEnv) sheetsMoved(n *dom.Node) {
	if e.sheetsDirty || n.Type != dom.ElementNode {
		return
	}
	if n.Find(sheetish) != nil {
		e.sheetsDirty = true
	}
}

// sheetish says whether n is what styles come from: a style element, a
// style sheet's link, a <base> (the sheets' URLs) or a <meta> (a color
// scheme).
func sheetish(n *dom.Node) bool {
	switch {
	case n.Is(atom.Style), n.Is(atom.Base), n.Is(atom.Meta):
		return true
	case n.Is(atom.Link):
		for _, r := range strings.Fields(strings.ToLower(n.Attr("rel"))) {
			if r == "stylesheet" {
				return true
			}
		}
	}
	return false
}

// ------------------------------------------------------------ scripts --

// scriptSource is a script to run: its text, or where it comes from.
type scriptSource struct {
	n    *dom.Node
	src  string
	url  string
	done chan struct{}
	err  error
	// module: the module's URL (its key, inline) once fetched; later says
	// it runs after the page's other scripts (deferred, or a module).
	module bool
	modURL string
	later  bool
	// blank: not a script but an iframe with no src or srcdoc, whose
	// about:blank load fires where the parser makes it (before the
	// scripts after it run)
	blank bool
	// refused: the page's CSP refused it (this reports it, in its turn);
	// report: reports what it violated of report-only policies
	refused, report func()
}

// Kinds of <script>.
const (
	scriptNone = iota
	scriptClassic
	scriptModule
	scriptImportMap
)

// scriptKind says what a <script> is to the engine.
func scriptKind(n *dom.Node) int {
	if !n.Is(atom.Script) {
		return scriptNone
	}
	t := strings.ToLower(strings.TrimSpace(n.Attr("type")))
	switch t {
	case "", "text/javascript", "application/javascript", "text/ecmascript", "application/ecmascript",
		"application/x-javascript", "text/jscript":
		if n.HasAttr("nomodule") {
			return scriptNone // for browsers without modules
		}
		return scriptClassic
	case "module":
		return scriptModule
	case "importmap":
		return scriptImportMap
	}
	return scriptNone // JSON, templates…
}

// blankIframe says n is an iframe with nothing to load (no src or
// srcdoc): its about:blank is there at once.
func blankIframe(n *dom.Node) bool {
	return n.Is(atom.Iframe) && n.Namespace == "" && !n.HasAttr("srcdoc") && strings.TrimSpace(n.Attr("src")) == ""
}

// runnable says whether a <script> is one to run.
func runnable(n *dom.Node) bool {
	k := scriptKind(n)
	return k == scriptClassic || k == scriptModule
}

// startScripts fetches the page's scripts at once, then runs them in order
// as a task.
func (e *scriptEnv) startScripts() {
	var list []*scriptSource
	e.csp = append([]*cspPolicy(nil), e.d.csp...)
	e.d.dom.Root.Walk(func(n *dom.Node) bool {
		if n.Is(atom.Template) {
			return false
		}
		e.cspMeta(n)
		if n.Is(atom.Iframe) && n.Namespace == "" {
			// (its window is there for the scripts after it)
			list = append(list, &scriptSource{n: n, blank: true})
			return true
		}
		k := scriptKind(n)
		if e.z.ownScriptsOff {
			k = scriptNone // (a sandbox without allow-scripts)
		}
		switch k {
		case scriptImportMap:
			e.ran[n] = true
			if err := e.mods.addImportMap(n.TextContent(), e.resolve("")); err != nil {
				e.log("error", "import map: "+err.Error())
			}
		case scriptModule:
			ok, report := e.cspScript(n, e.resolveIf(n.Attr("src")), n.TextContent(), true)
			if !ok {
				list = append(list, &scriptSource{n: n, later: true, refused: report, url: e.resolveIf(n.Attr("src"))})
				return true
			}
			s := &scriptSource{n: n, module: true, later: true, done: make(chan struct{}), report: report}
			if src := strings.TrimSpace(n.Attr("src")); src != "" {
				s.url = e.resolve(src)
			} else {
				s.src = n.TextContent()
			}
			go e.fetchModule(s)
			list = append(list, s)
		case scriptClassic:
			ok, report := e.cspScript(n, e.resolveIf(n.Attr("src")), n.TextContent(), true)
			if !ok {
				list = append(list, &scriptSource{n: n, later: n.HasAttr("src") && (n.HasAttr("defer") || n.HasAttr("async")), refused: report, url: e.resolveIf(n.Attr("src"))})
				return true
			}
			s := &scriptSource{n: n, report: report}
			if src := strings.TrimSpace(n.Attr("src")); src != "" {
				s.url = e.resolve(src)
				s.done = make(chan struct{})
				s.later = n.HasAttr("defer") || n.HasAttr("async")
				go e.fetchScript(s)
			} else {
				s.src = n.TextContent()
			}
			list = append(list, s)
		}
		return true
	})
	// The parser's scripts, then deferred ones and modules, each in order.
	sort.SliceStable(list, func(i, j int) bool { return !list[i].later && list[j].later })
	waitFrom := time.Now()
	go func() {
		defer func() {
			e.z.tl.span("scripts wait", "", waitFrom)
			e.z.mark("scripts all arrived")
		}()
		for _, s := range list {
			if s.done != nil {
				select {
				case <-s.done:
				case <-time.After(15 * time.Second):
					s.err = fmt.Errorf("took too long")
				case <-e.ctx.Done():
					return
				}
			}
		}
		e.post(func() {
			e.parsing = true
			for _, s := range list {
				if e.ran[s.n] {
					continue
				}
				e.ran[s.n] = true
				if s.report != nil {
					s.report()
				}
				if s.refused != nil {
					// (refused by the page's Content Security Policy)
					s.refused()
					if s.url != "" {
						e.fireOn(s.n, "error", false)
					}
					continue
				}
				if s.blank {
					if s.n.Connected() && e.z.ensureFrame(s.n) != nil {
						e.z.framesUpdate(true)
					}
					if blankIframe(s.n) && s.n.Connected() {
						e.fireOn(s.n, "load", false)
					}
					continue
				}
				if s.err != nil {
					e.log("error", "can't load "+cmp.Or(s.url, "a module")+": "+s.err.Error())
					e.fireOn(s.n, "error", false)
					continue
				}
				if s.module {
					e.mods.run(s.modURL)
					if s.url != "" {
						e.fireOn(s.n, "load", false)
					}
					continue
				}
				e.running = s.n
				name := s.url
				if name == "" {
					name = e.d.url.String() + " (inline)"
				}
				e.run(name, s.src)
				e.running = nil
				if s.url != "" {
					e.fireOn(s.n, "load", false)
				}
			}
			e.parsing = false
			e.mediaParsed()
			e.ready = "interactive"
			e.z.mark("DOMContentLoaded")
			e.milestones["domInteractive"] = e.now()
			e.fireOn(e.d.dom.Root, "readystatechange", false)
			e.milestones["domContentLoadedEventStart"] = e.now()
			e.fire(e.d.dom.Root, newEvent("DOMContentLoaded", true, false))
			e.milestones["domContentLoadedEventEnd"] = e.now()
			e.post(e.loadWhenFramesLoaded)
		})
	}()
}

// fetchScript fetches an external script's text.
func (e *scriptEnv) fetchScript(s *scriptSource) {
	defer close(s.done)
	u, err := url.Parse(s.url)
	if err != nil {
		s.err = err
		return
	}
	r, err := fetchVia(e.ctx, e.z.fetch, &Request{URL: u, Referrer: e.d.url, Dest: "script", Header: http.Header{"Accept": {"*/*"}}})
	if err != nil {
		s.err = err
		return
	}
	defer r.Body.Close()
	if r.Status >= 400 {
		s.err = fmt.Errorf("status %d", r.Status)
		return
	}
	s.src, s.err = readScript(r.Body)
}

// fetchModule fetches a module script's graph.
func (e *scriptEnv) fetchModule(s *scriptSource) {
	defer close(s.done)
	o := e.mods.cors(s.n)
	if s.url != "" {
		s.modURL = s.url
		s.err = e.mods.graph(s.url, o)
		return
	}
	s.modURL, s.err = e.mods.inline(s.src, o)
}

// inserted runs a <script> a script put in the document (not one from
// innerHTML, which never runs), and fetches a style sheet's it links,
// telling the <link> (load or error) when it's come: loaders wait for
// that.
func (e *scriptEnv) inserted(n *dom.Node) {
	if o := e.envOf(n); o != e {
		o.inserted(n) // into another window's document: its to run
		return
	}
	var blank, iframes []*dom.Node // iframes with nothing to load; all of them
	defer func() {
		// An iframe put in has its window at once (window[i] and
		// window.length see it as the insertion returns, as in browsers).
		made := false
		for _, x := range iframes {
			if x.Connected() && e.z.ensureFrame(x) != nil {
				made = true
			}
		}
		if made {
			e.z.framesUpdate(true)
		}
		// An iframe put in with no src or srcdoc has its about:blank at
		// once: its load fires now, before the insertion returns, as in
		// browsers (pages wait for it to give the frame its src).
		for _, x := range blank {
			if x.Connected() {
				e.fireOn(x, "load", false)
			}
		}
	}()
	n.Walk(func(x *dom.Node) bool {
		if blankIframe(x) && x.Connected() {
			blank = append(blank, x)
		}
		if x.Is(atom.Iframe) && x.Namespace == "" && x.Connected() {
			iframes = append(iframes, x)
		}
		if x.Connected() {
			e.cspMeta(x)
		}
		if x.Is(atom.Link) && x.Connected() && !e.ran[x] {
			rels := strings.Fields(strings.ToLower(x.Attr("rel")))
			if href := strings.TrimSpace(x.Attr("href")); has(rels, "stylesheet") && href != "" && e.d.sheets != nil {
				e.ran[x] = true
				f := e.d.sheets.start(e.resolve(href))
				go func() {
					select {
					case <-f.done:
					case <-e.ctx.Done():
						return
					}
					e.post(func() {
						if f.err != nil {
							e.fireOn(x, "error", false)
						} else {
							e.fireOn(x, "load", false)
						}
					})
				}()
			}
			return true
		}
		if !runnable(x) || e.ran[x] || !x.Connected() || e.z.ownScriptsOff {
			return true
		}
		e.ran[x] = true
		if !e.cspScriptOK(x, e.resolveIf(x.Attr("src")), x.TextContent()) {
			if x.HasAttr("src") {
				e.post(func() { e.fireOn(x, "error", false) })
			}
			return true
		}
		// a script made with async set false runs in turn with the others
		// so made (Google's module loader counts on it)
		var turn *orderedRun
		if !x.ForceAsync && !x.HasAttr("async") && (x.HasAttr("src") || scriptKind(x) == scriptModule) {
			turn = &orderedRun{}
			e.inOrder = append(e.inOrder, turn)
		}
		if scriptKind(x) == scriptModule {
			s := &scriptSource{n: x, module: true, done: make(chan struct{})}
			if src := strings.TrimSpace(x.Attr("src")); src != "" {
				s.url = e.resolve(src)
			} else {
				s.src = x.TextContent()
			}
			go func() {
				e.fetchModule(s)
				e.post(func() {
					e.whenTurn(turn, func() {
						if s.err != nil {
							e.log("error", "can't load "+cmp.Or(s.url, "a module")+": "+s.err.Error())
							e.fireOn(x, "error", false)
							return
						}
						e.mods.run(s.modURL)
						if s.url != "" {
							e.fireOn(x, "load", false)
						}
					})
				})
			}()
			return true
		}
		if src := strings.TrimSpace(x.Attr("src")); src != "" {
			s := &scriptSource{n: x, url: e.resolve(src), done: make(chan struct{})}
			go func() {
				e.fetchScript(s)
				e.post(func() {
					e.whenTurn(turn, func() {
						if s.err != nil {
							e.fireOn(x, "error", false)
							return
						}
						e.running = x
						e.run(s.url, s.src)
						e.running = nil
						e.fireOn(x, "load", false)
					})
				})
			}()
			return true
		}
		prev := e.running
		e.running = x
		e.run(e.d.url.String()+" (inserted)", x.TextContent())
		e.running = prev
		return true
	})
}

// resolve is a URL against the document's base.
func (e *scriptEnv) resolve(s string) string {
	return resolveInW(e.baseOf(e.d.dom), s, docEncoding(e.d.dom))
}

// ------------------------------------------------------------- timers --

func (e *scriptEnv) setTimer(fn sobek.Value, ms float64, args []sobek.Value, repeat bool) int {
	e.timerID++
	id := e.timerID
	d := time.Duration(max(ms, 0) * float64(time.Millisecond))
	if repeat {
		d = max(d, 4*time.Millisecond)
	}
	t := &jsTimer{fn: fn, args: args, interval: d, repeat: repeat, id: id}
	if s, ok := fn.Export().(string); ok {
		t.refused = e.cspEvalOK(s) != nil
	}
	e.timers[id] = t
	e.arm(id, t)
	return id
}

// arm starts t's wait. Its firing queues a task that runs the timer
// whose turn it is: of those whose time has come, the one due first, or
// set first (timers fire from their own goroutines, in no order of
// their own; browsers run two set for the same time in the order set).
func (e *scriptEnv) arm(id int, t *jsTimer) {
	t.due = time.Now().Add(t.interval)
	if t.interval <= 0 { // due now: queued now, not by a goroutine after the frame's tasks
		e.post(func() { e.runTimer(e.nextTimer()) })
		return
	}
	t.t = time.AfterFunc(t.interval, func() {
		e.post(func() { e.runTimer(e.nextTimer()) })
	})
}

// nextTimer is the timer whose turn it is (each firing runs one: every
// timer's comes, though another's firing may run it), or nil.
func (e *scriptEnv) nextTimer() *jsTimer {
	var next *jsTimer
	now := time.Now()
	for _, t := range e.timers {
		if t.gone || t.due.After(now) {
			continue
		}
		if next == nil || t.due.Before(next.due) || t.due.Equal(next.due) && t.id < next.id {
			next = t
		}
	}
	return next
}

func (e *scriptEnv) runTimer(t *jsTimer) {
	if t == nil || t.gone {
		return
	}
	if !t.repeat {
		t.gone = true
		delete(e.timers, t.id)
	}
	if s, ok := t.fn.Export().(string); ok {
		if !t.refused {
			e.run("a timer", s)
		}
	} else {
		e.call(t.fn, sobek.Undefined(), t.args...)
	}
	if t.repeat && !t.gone {
		e.arm(t.id, t)
	}
}

func (e *scriptEnv) clearTimer(id int) {
	if t, ok := e.timers[id]; ok {
		t.gone = true
		if t.t != nil {
			t.t.Stop()
		}
		delete(e.timers, id)
	}
}

// loading says the page's own scripts or its load event are still to
// come.
func (e *scriptEnv) loading() bool { return e.ready != "complete" }

// timersSoon says a timer will fire within d.
func (e *scriptEnv) timersSoon(d time.Duration) bool {
	soon := time.Now().Add(d)
	for _, t := range e.timers {
		if !t.gone && t.due.Before(soon) {
			return true
		}
	}
	return false
}

// evalString runs src in the page's runtime and gives its result as a
// string (tests').
func (e *scriptEnv) evalString(src string) (string, error) {
	v, err := e.vm.RunString(src)
	if err != nil {
		return "", err
	}
	return v.String(), nil
}

// stop stops the task running, if one is (from any goroutine).
func (e *scriptEnv) stop() {
	e.stopMu.Lock()
	defer e.stopMu.Unlock()
	if e.busy {
		e.vm.Interrupt("stopped")
	}
}
