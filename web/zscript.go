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
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/undefinedopcode/zeropoint/web/internal/canvas2d"
	"github.com/undefinedopcode/zeropoint/web/internal/js"
	"github.com/undefinedopcode/zeropoint/web/internal/wasm"
	"golang.org/x/net/html/atom"

	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
)

// Scripts, on zeropoint's own JavaScript engine (web/internal/js).
// A document gets a scriptEnv when it's shown whole; everything in it runs on the UI thread, from the
// engine's layout, as tasks from a queue with a time budget per frame, so
// a busy page can't hold the app up. Promise jobs (microtasks) run as
// each task's call returns, as in browsers. Network replies, timers and the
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
	// A page on a goroutine of its own holds nobody else up: its scripts
	// this many times as long, for what a browser would let them finish
	// (the devtools can stop one).
	threadLimits = time.Duration(10)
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
	ending  map[*dom.Node]bool // containers whose scrollend is to come
	// history is the window's History (its pushState and replaceState
	// act on the History they're called on: historyOwner).
	history js.Value
	// custom holds setCustomValidity's messages.
	custom map[*dom.Node]string
	// The window graph's callbacks into the prelude (zscriptframe.go):
	// a message arrived, the frames changed (and what they were).
	winMessageFn, framesFn js.Value
	contextFn              js.Value // what's done in an EditContext (editcontext.go)
	winGoneFn              js.Value // a window closed for good (windowGone)
	// loadAsked is when the window's load was first due; loadWait says it
	// waits for frames (loadWhenFramesLoaded).
	loadAsked    time.Time
	loadLaid     bool // it's been laid out, up to date, for that
	moving       bool // moveBefore's at work
	sheetsComing int  // sheets on their way, which hold it back
	// sheetsBlocking are those of them the parser's scripts wait for, till
	// sheetsTill at most; sheetsAwaited: one does. meeting: the parser has
	// come to one.
	sheetsBlocking int
	sheetsHiding   int  // of them, those in the head: the page isn't shown till they're here
	pictured       bool // it has been shown (holdsPicture)
	// renderHolds are what says blocking="render" and hasn't come
	// (holdFor; true: a rel=expect), parserAt the last the parser put in, and frameHeld says a
	// frame has been held back for them.
	renderHolds            map[*dom.Node]bool
	parserAt               *dom.Node
	frameHeld              bool
	sheetsTill             time.Time
	sheetsAwaited, meeting bool
	begun                  time.Time                   // when its document's scripts began
	seenImg                bool                        // the parser's come to an <img>
	pageWrite              *pageWriting                // what document.write puts in the page as it's parsed
	soon                   map[*dom.Node]*scriptSource // scripts asked for before the parser's there
	loadWait               bool
	loadTimer              bool                   // (a timer for the longest it waits is set)
	isTrustedGet           js.Value               // every event's own isTrusted
	storageNames           map[string]bool        // Storage's members, which items don't hide
	ttDefault              js.Value               // the default Trusted Types policy (setupTrusted)
	ttOptions              js.Value               // its createParserOptions, if it has one
	ttPolicies             js.Value               // gives a policy's name and functions, for script of ours
	ttNative               js.Value               // asks ttOptions about a sink that takes no options
	ttConf                 string                 // what it said to refuse in the markup about to be parsed
	docLocation            [2]*js.Object          // document.location's getter and setter
	ttRun                  bool                   // and whether its scripts run
	sheetsPut              []*dom.Node            // the links and style elements of it
	ttRan                  []*dom.Node            // what's of that, to be told of once it's in (runPlaced)
	ttPass                 *string                // markup execCommand has had checked
	trustedText            map[*dom.Node]string   // what <script>s were given through sinks, where that's asked for
	attrs                  map[attrKey]*js.Object // Attr objects, one per element's attribute
	rectCtor, rectList     js.Value               // DOMRect, and what makes a DOMRectList
	framesSig              string
	z                      *Zero
	d                      *zeroDoc
	winProxyFn             js.Value                      // the prelude's proxy for a window, by handle
	goes, goesTo           int                           // history.go calls yet to be carried out, and the step the last goes to
	opened                 bool                          // its document was opened, to be written
	beaconBody             callable                      // the prelude's: a beacon's body and its type
	beacons                atomic.Int64                  // bytes of beacons on their way
	later                  map[int64]*lateRequest        // to be sent when it goes (fetchLater)
	goingPolicy            *string                       // its referrer policy, once a navigation's begun
	left, leaving          bool                          // told it's hidden, as it goes; being told beforeunload
	guests                 []*scriptEnv                  // other windows' runtimes listening at its nodes
	writeBufs              map[*dom.Document]*docWriting // the documents open for document.write
	vm                     *js.Runtime

	// waiting is >0 while a script waits on the network (a synchronous
	// XHR): the task's time limit waits too.
	waiting atomic.Int32
	// yielding is the time its tasks have yielded for, in all (ns).
	yielding atomic.Int64
	// engineWork is the time spent laying out and styling for its
	// scripts (a script asking where something is), in all (ns).
	engineWork atomic.Int64
	// busy says a task is running (stopMu holds it still): what stops
	// it from another goroutine (stop) may interrupt the runtime only
	// then, or the next task would be stopped instead.
	stopMu sync.Mutex
	busy   bool
	// cost is what the running task had the page do for it, for a task
	// stopped for running too long to say.
	cost taskCost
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
	// imgAt are the addresses those being fetched are of, imgHere the ones
	// that were here when they were asked for.
	imgAt   map[*dom.Node]dom.ShownImage
	imgHere map[*dom.Node]bool
	// decodes are what wait for images to be decoded (decode()).
	decodes map[*dom.Node][]func(ok bool)
	// lazyStart begin the loads that wait till their images are near what
	// shows (zlazy.go).
	lazyStart map[*dom.Node]func()
	autoSized map[*dom.Node]bool // images with sizes=auto
	// choices are the images with a srcset or in a <picture>, and what
	// each has chosen, for a view of choseAt.
	choices map[*dom.Node]string
	choseAt [3]float64
	// lookedAt is when what shows was last looked at (look), and
	// lookWaits that the page is to be woken to look again.
	lookedAt  time.Time
	lookWaits atomic.Bool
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
	// capture is the element that's asked for the pointer
	// (setPointerCapture), till the button's released, and captured the
	// one that has it, told so (gotpointercapture): the next pointer event
	// makes them the same (takeCapture). mouseHeld says the page cancelled the
	// pointerdown, so the mouse events till the pointerup are withheld.
	capture, captured *dom.Node
	// over is what the pointer's events and the mouse's last said they were
	// over; aimed what one being told is at, or what that was in if it's
	// been taken out since (overRemoved).
	over      [2]pointed
	aimed     *dom.Node
	waits     waits
	mouseHeld bool
	// onLayout is called in the frame after the page is laid out, while
	// ResizeObservers watch (host.onLayout, afterLayout); layoutDue says
	// it's to be.
	onLayout  callable
	layoutDue bool
	// sized are the elements whose last sizes are kept (rememberSizes).
	sized map[*dom.Node]bool
	// onSeen is called each frame the page is laid out for, while
	// IntersectionObservers watch (host.onSeen).
	onSeen callable
	// clipObj is navigator.clipboard, clipSeen the last change of the
	// clipboard its page heard of (clipchange.go).
	clipObj    *js.Object
	clipSeen   uint64
	clipFreeze callable

	ctx context.Context
	// fetches are the streaming fetches under way, to cancel by id.
	fetches  map[int64]context.CancelFunc
	fetchSeq int64
	// sockets are the WebSockets open or opening, by id.
	sockets map[int64]*wsSocket
	wsSeq   int64
	cancel  context.CancelFunc

	mu        sync.Mutex
	queue     []queuedTask // tasks, in order
	urgent    int          // how many of queue's first go before others (postAs)
	idleTasks []func()     // run once queue is empty (postAs)
	closed    bool

	// UI thread only.
	wrappers     map[*dom.Node]*js.Object
	protos       map[string]*js.Object
	protoNames   map[*js.Object]string // protos' keys, by prototype (sameMethod)
	window       *js.Object
	listeners    map[any]map[string][]*listener
	preflights   preflightCache
	loadsNow     bool                        // a javascript: URL's page is being closed: it loads at once
	keepWindow   bool                        // the document opened keeps what listens to its window
	fetchStopped map[int64]bool              // of fetches: window.stop has ended them
	handlers     map[any]map[string]js.Value // onclick=… properties
	// attrFns are on<type> attributes compiled (attrHandler).
	attrFns map[*dom.Node]map[string]attrFn
	// animObj makes the object an animation event's animation is.
	animObj      js.Value
	progObj      js.Value // tells scripts the scroll timelines moved
	progMoved    bool
	animTick     js.Value       // (onFrame's)
	types        map[string]int // listeners by event type (to skip dispatching)
	timers       map[int]*jsTimer
	timerID      int
	ownTimerID   int // the builtin scripts' timers': below 0
	timerNest    int // how many timers deep what runs was set
	rafs         []rafCall
	events       eventTiming
	paints       paintWatch               // (zcontentful.go)
	shifts       shiftWatch               // what moves by itself (zlayoutshift.go)
	longFn       js.Value                 // told of long tasks
	featureFn    js.Value                 // told of features used that may not be (policyreport.go)
	opaque       map[*dom.Node]*opaqueSet // fields with ranges of their values (opaquerange.go)
	lockFn       js.Value                 // told of its locks (zweblocks.go)
	lockRoom     string                   // whose they are, once it's asked for one
	frame        frameNote                // the frame under way (zlongframe.go)
	printLate    bool                     // window.print waits for the page to have loaded
	mqls         []*mediaRef              // the MediaQueryLists with change listeners, as they were made
	mqlN         int
	rafID        int
	svgUsing     int         // how many <use>s deep a bounding box is being worked out
	svgText      svgTextKept // the last <text> laid out for a script
	running      *dom.Node   // the <script> running (document.currentScript)
	runFailed    bool        // its load or error is being told of: there's no currentScript
	ran          map[*dom.Node]bool
	sheetIDs     map[*dom.Node]int // which sheet each style element or link has, for scripts
	sheetsMade   int
	linkURLs     map[*dom.Node]*linkLoad              // the sheet each stylesheet <link> last loaded
	handlersSeen map[*dom.Node]map[string]handlerSeen // what its policy said of event handler attributes
	trackFetch   bool                                 // a text track is being fetched
	cspSent      map[string]bool                      // the reports of violations sent, which aren't again
	csp          []*cspPolicy                         // the document's Content Security Policies (csp.go)
	bases        map[*dom.Document]baseMemo           // documents' base URLs, while their trees are unchanged
	inOrder      []*orderedRun                        // inserted scripts that run in order (async false), waiting
	parsing      bool                                 // the page's own scripts are running (document.write works)
	dataScript   chan struct{}                        // closed when the last data: script put in is queued to run
	heldUp       bool                                 // one of them had a file of its own
	ready        string
	// milestones are when the document's loading reached each point
	// (Navigation Timing's dom* and loadEvent*), in page time.
	milestones map[string]float64
	// textSels are text controls' selections as scripts set them.
	textSels map[*dom.Node]*textSel
	// A text field's value (as the engine reads and sets it), that with its
	// selection (UTF-16), and an edit of both, as the user's.
	// valueSets counts the values set, of fields commands have edited (their
	// undo history ends there).
	valueSets    map[*dom.Node]int
	fieldValue   func(*dom.Node) string
	setFieldText func(*dom.Node, string)
	fieldState   func(*dom.Node) (string, int, int)
	// fieldSel is a text field's selection, in runes.
	fieldSel  func(n *dom.Node) (anchor, caret int)
	editField func(n *dom.Node, v string, start, end int)
	// The prelude's hooks for ports (a message for one, a new one, the
	// messages waiting at one, one's other end closed), broadcast
	// channels' messages, and a Blob's contents.
	fileHooks                                                                                   *js.Object
	localFiles                                                                                  *localStore // (local)
	portMsgFn, portMakeFn, portTakeFn, bcMsgFn, blobBytesFn, streamInFn, excFn, fsOutFn, fsInFn js.Value
	cloneKits                                                                                   map[string]*cloneKit
	kitProtos                                                                                   map[*js.Object]string // their prototypes
	blobs                                                                                       blobHooks
	wasmIn                                                                                      func(*wasm.Module) (js.Value, error)
	excCtor                                                                                     *js.Object
	canvasInFn                                                                                  js.Value      // (zscriptoffscreen.go)
	offscreen                                                                                   []*canvasLink // OffscreenCanvases here drawing for placeholders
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
	idbHookFn, idbCleanupFn js.Value
	// mediaHookFn hears what media players tell their elements; media
	// are the players, by the ids the elements have.
	mediaHookFn   js.Value
	pip           *PiP                  // the document's video in a window of its own
	pipHook       js.Value              // (zscript_pip.js hears of it)
	mediaSaid     mediaSaid             // (navigator.mediaSession's)
	audio         audioState            // Web Audio contexts
	audioHookFn   js.Value              // hears what happens in them
	codecs        codecState            // WebCodecs' decoders and frames
	codecHookFn   js.Value              // hears from the decoders
	mcap          captureState          // getUserMedia's tracks
	captureHookFn js.Value              // hears about permissions and tracks
	rtc           rtcState              // WebRTC's connections (webrtc.go)
	rtcHookFn     js.Value              // hears about them
	deviceEvents  map[string]*js.Object // DeviceMotionEvent and DeviceOrientationEvent, in secure pages
	sizingSeen    bool                  // the <meta>s its document came with have been looked at (maySizeHost)
	metasWait     bool                  // a script's putting nodes in: the <meta>s wait for their turn (metaTurn)
	comingIn      []*dom.Node           // what's been put in after what's being seen to (inserted)
	unframed      map[*dom.Node]bool    // iframes whose windows aren't made yet (unmade)
	setAttrValue  func(a *attrState, v js.Value, how string)
	curEvent      js.Value // the event whose listener runs (window.event), if any
	media         map[uint64]*mediaPlayer
	mediaUIs      map[*dom.Node]*mediaUI  // what media elements' controls show
	mediaCueShows map[*dom.Node][]vttShow // the text track cues they show
	mediaSeq      uint64
	mse           *mediaSources
	idbArmed      bool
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
	mutRegs, mutOp int // registrations of its observers; the script call that's changing things
	microtask      callable
	// depth counts the guarded script calls running.
	depth int
	agent *agent // its engine's windows (zscriptagent.go)
	// encoding counts toBlob's encodes in progress (off the UI thread):
	// the page isn't settled until they've called back.
	encoding atomic.Int32
	glReads  atomic.Int32 // WebGL frames being read for painting (webglCtx.frameAsync)
	// requests a script made that haven't answered yet (their answers not
	// yet queued): Settle waits for them
	netBusy      atomic.Int32
	shape        uint64 // the tree's Shape when last laid out
	sizeW, sizeH float32
	wasm         *wasmState              // WebAssembly (setupWasm)
	lastScreen   screenGeom              // as screenTick last saw it
	screenHook   func(screen, view bool) // the prelude's (host.onScreen)
	attrTypes    map[string]bool         // event types with on<type> attributes
	attrAt       [2]uint64               // the Shape and onGen they're for
	onGen        uint64                  // counts on<type> attributes set by scripts
	selCache     map[string][]*css.Complex
	sameObjs     map[sameKey]*js.Object   // same's
	implDocs     map[*js.Object]*dom.Node // each implementation's document
	queries      map[queryKey][]*dom.Node // answers kept (queried)
	queryDoc     *dom.Document            // the document they're for…
	queryAt      uint64                   // …at its Version then
	clicking     map[*dom.Node]bool       // click() running (no loops)
	edited       map[*dom.Node]bool       // text fields typed in since focused (change on blur)
	mods         *modLoader
	ce           *ceRegistry
	unhandled    map[*js.Object]bool // rejected, with nothing to catch it yet
	// reported are the rejections told of (unhandledrejection) with
	// nothing catching them: one caught later is told of again
	// (rejectionhandled).
	reported   map[*js.Object]bool
	rejectHook callable // the prelude's: fires a PromiseRejectionEvent
	// toNotify are the rejections to tell of in the task queued for it
	// (notifyQueued), unless they're caught before it runs.
	toNotify     map[*js.Object]bool
	notifyQueued bool
	// slotSignals are the slots to fire slotchange at, in the order their
	// assignees changed ("signal a slot change"), with the mutation
	// observers; slotsDue what slotSettle's to look at by then.
	slotsDue    []slotDue
	slotSignals []*dom.Node
	storage     *webStorage
	storageObjs []storageObj // and the objects they are to scripts
	session     *webStorage
	console     []string
	errors      int
	// Workers (zscriptworker.go): worker is the one this runtime is
	// (nil: a window's); workers are those it made, by id; the hooks
	// deliver messages and errors to Worker objects (workerMsgFn,
	// workerErrFn) and, in a worker, to its global scope (selfMsgFn,
	// selfErrFn). langGlobals are the language's own globals (a worker
	// keeps them). hostObj is the prelude's host functions.
	worker                                                    *worker
	workers                                                   map[uint64]*worker
	sharedUsed                                                map[*worker]bool // the shared workers it uses
	workerMsgFn, workerErrFn, selfMsgFn, selfErrFn, selfCSPFn js.Value
	inUncaught                                                bool
	// swClient is the window's document as service workers see it; swVer
	// the service worker a service worker's runtime runs; swEmitFn
	// zscript_sw.js's hook for what's sent it (serviceworker.go).
	swClient      *swClient
	cookieStop    func() // ends its cookieStore's hearing of changes (cookiestore.go)
	swVer         *swVersion
	swEmitFn      js.Value
	swOut         swStreams
	seq           int // listeners' and handlers' order
	handlerSeq    map[any]map[string]int
	winAttrs      map[string]*dom.Node // the body whose attribute, set since it was parsed, is the window's handler
	preBody       map[string]bool      // window handlers set before there was a body
	scripts       []*scriptSource      // the page's still to run (runScripts)
	deferred      []*scriptSource      // deferred ones and modules, for when the page is parsed
	holdScripts   bool                 // inserted leaves scripts be: what puts them in runs them (docWriting)
	kept          bool                 // stay stopped a page that was coming: its frame's load is this document's to give
	loadTold      bool                 // its load event is over (or won't be)
	abandoned     bool                 // it isn't loading any further: gone elsewhere, or stopped, before its load
	frameTold     bool                 // its iframe has been told of its load
	loadMuted     bool                 // opened as its iframe was told of its first load: it's told of no other
	toldClose     bool                 // a document written was closed, and its frame's load is still to be told of
	conTools      *consoleIntrinsics   // what the console shows values with
	openedAt      *url.URL             // the URL of the window that opened its document (document.open; nil: its own)
	aborted       bool                 // window.stop ended the parsing: document.open does nothing
	noWrite       bool                 // the script running can't document.write (it isn't the parser's)
	scriptsComing int                  // scripts put in that are being fetched
	winErrFn      js.Value             // fires an error event at the window (zscripterr.go)
	muted         map[string]bool      // the scripts whose errors the page may not read
	onAbortFn     js.Value             // onAbort(signal, f): f run when it aborts
	langGlobals   []string
	hostObj       *js.Object
	// ed is the document's selection and editing (editing.go); editFn
	// zscript_editing.js's function that edits as the user does.
	ed         editState
	hl         highlightState
	fs         fsState                     // fullscreen.go
	wakes      int32                       // its screen wake locks (pointerlock.go)
	pop        popState                    // popover.go
	popTyped   callable                    // the prelude's hiding of a popover whose type changed
	unloading  bool                        // its page is being told it's going (pagehide)
	sentForm   js.Value                    // the FormData of a form being sent
	interest   callable                    // the prelude's: the pointer or the focus moved, or something with interest left the document
	interestAt *dom.Node                   // what it was last told has the focus
	interests  int                         // how many have it
	popGone    callable                    // the prelude's: a showing popover has left the document
	popSaid    callable                    // the prelude's: a button's popovertarget or commandfor was said
	partHook   callable                    // the prelude's: an element's CSSPseudoElement
	closeHook  callable                    // the prelude's: Escape closes what's open
	popHook    callable                    // the prelude's popover invoker activation
	faceBad    map[*dom.Node]validityFlags // form-associated custom elements setValidity made invalid
	validityOf func(*dom.Node) *js.Object  // its ValidityState
	faceHook   callable                    // the prelude's form-associated custom elements' (faceNudge)
	faceOn     bool                        // there are some
	// dirtyVals are the values scripts gave inputs the form doesn't have
	// (not in the document): their value, not their value attribute.
	dirtyVals map[*dom.Node]string
	view      viewState // what the page's been told of what shows (zviewevents.go)
	laidTimes int       // how often it's been laid out
	revealed  bool      // it's had its pagereveal

	jsURLs         int                     // javascript: URLs it's to run
	navHook        callable                // the prelude's navigate events (navigation.go)
	parked         func(string, bool)      // the pushState or replaceState whose precommit handlers are at work: where to, and whether it replaces
	notes          notesState              // notification.go
	noteHookFn     js.Value                // hears notifications' events
	gp             gpState                 // gamepad.go
	gpHookFn       js.Value                // hears gamepads connecting and going
	speechHookFn   js.Value                // hears utterances start, end and fail
	speech         *speechState            // the utterance being spoken (speech.go)
	recHookFn      js.Value                // hears recognitions' events
	recs           map[float64]*recSession // the recognitions listening (recognition.go)
	credHookFn     js.Value                // hears credential requests answered
	credAborted    map[float64]bool        // credential requests the page stopped waiting for
	editFn, clipFn js.Value
	// composeFns are what composing calls: in the document, and in an
	// EditContext (composing.go).
	composeFns [2]struct{ step, end js.Value }
	// links are its proxies of other windows' objects (zscriptrealm.go).
	links realmLinks
	// taskLimit and runLimit are how long a task, and a script's top
	// level, may run (a worker's are longer: it holds nothing up).
	taskLimit, runLimit time.Duration
}

type listener struct {
	fn      js.Value // a function, or an object with handleEvent
	capture bool
	once    bool
	passive bool // preventDefault does nothing in it
	removed bool
	seq     int // its place among the target's listeners and handler
}

type jsTimer struct {
	fn       js.Value
	ref      *scriptRef // what code (fn a string)'s import()s go by
	args     []js.Value
	interval time.Duration
	repeat   bool
	t        *stopTimer
	due      time.Time
	gone     bool
	id       int
	nest     int  // how many timers deep it was set
	held     bool // it waits longer than it said: the page isn't seen
}

type rafCall struct {
	id int
	fn js.Value
}

// windowKey is the window as an event target.
type windowKey struct{}

// newScriptEnv makes d's scripting and starts it: its scripts are fetched,
// then run in order as one task, then DOMContentLoaded and load. first is
// what was put on its window before it came (nil: nothing).
func newScriptEnv(z *Zero, d *zeroDoc, first *firstWindow) *scriptEnv {
	e := envShell(z)
	e.begin(d)
	e.setup()
	first.keep(e)
	e.startScripts()
	return e
}

// envShell is a runtime's scripting before it has a runtime: tasks can
// be posted to it (a worker's, made on the page's thread and started on
// its own), to run once it's begun.
func envShell(z *Zero) *scriptEnv {
	ctx, cancel := context.WithCancel(context.Background())
	task, run := scriptTaskLimit, scriptRunLimit
	if z.top().th != nil {
		task, run = task*threadLimits, run*threadLimits
	}
	return &scriptEnv{z: z, ctx: ctx, cancel: cancel, milestones: map[string]float64{},
		wrappers: map[*dom.Node]*js.Object{}, protos: map[string]*js.Object{},
		listeners: map[any]map[string][]*listener{}, handlers: map[any]map[string]js.Value{},
		types: map[string]int{}, timers: map[int]*jsTimer{}, ran: map[*dom.Node]bool{}, linkURLs: map[*dom.Node]*linkLoad{}, ready: "loading",
		clicking: map[*dom.Node]bool{}, edited: map[*dom.Node]bool{}, workers: map[uint64]*worker{},
		taskLimit: task, runLimit: run, agent: &agent{envs: map[int]*scriptEnv{}}}
}

// begin gives e its runtime, for d (on the thread it runs on).
func (e *scriptEnv) begin(d *zeroDoc) {
	z := e.z
	e.d = d
	e.joinAgent(d)
	if e.worker == nil { // (a worker's goroutine isn't the UI's)
		e.vm.SetYield(e.yielded)
	}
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
	d.dom.StyleData = e.styleKids
	d.dom.Changed = func(n *dom.Node) { e.changed(n) }
	d.dom.Validity = e.selectorValidity
	d.dom.FieldText = func(n *dom.Node) (string, bool) { s, ok := e.rawValue(n).(string); return s, ok }
	e.mods = newModLoader(e)
	e.unhandled = map[*js.Object]bool{}
	e.vm.SetCompileGuard(e.cspEvalOK) // (CSP's 'unsafe-eval')
	e.vm.SetCodeOf(func(o *js.Object) (string, bool) {
		t, ok := o.Slot(trustedSym).(trustedValue)
		return t.s, ok && t.kind == trustedScript
	})
	e.vm.SetRejectionTracker(func(p *js.Object, op js.RejectionOp) {
		if op == js.RejectionReject {
			e.unhandled[p] = true
			return
		}
		delete(e.unhandled, p)
		delete(e.toNotify, p)
		if e.reported[p] {
			// Caught after it was told of: rejectionhandled, as a task.
			delete(e.reported, p)
			e.post(func() {
				if f := e.rejectHook; f != nil {
					_, v := e.vm.PromiseState(p)
					e.guard("rejectionhandled", func() error {
						_, err := f(js.Undefined, p.Value(), v, js.Str("rejectionhandled"))
						return err
					})
				}
			})
		}
	})
}

// close stops the scripting: timers, network, the queue, its workers.
func (e *scriptEnv) close() {
	defer e.leaveAgent()
	e.sendAllLate()
	e.lockClosed()
	e.clipClosed()
	e.dropLocks(0)
	e.pipClosed()
	e.dropMessaging()
	e.dropIDB()
	e.dropMedia()
	e.dropBlobURLs()
	for _, w := range e.workers {
		w.terminate()
	}
	e.sharedLeave()
	e.storageLeave()
	e.swLeave()
	if e.cookieStop != nil {
		e.cookieStop()
	}
	e.wasmClose()
	e.mu.Lock()
	e.closed = true
	if e.d != nil && e.d.dom != nil && e.worker == nil {
		e.d.dom.Gone = true
	}
	e.queue, e.idleTasks, e.urgent = nil, nil, 0
	e.mu.Unlock()
	e.waits.stop()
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
		e.d.dom.Removing = nil
		e.d.dom.QueueSelect = nil
	}
}

// post queues a task, from any goroutine, and wakes the engine.
func (e *scriptEnv) post(f func()) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.queue = append(e.queue, newTask(f))
	e.mu.Unlock()
	e.z.wakeForWork()
}

// postAs is post for a task that goes before the others waiting (urgent),
// or once there are none.
func (e *scriptEnv) postAs(f func(), urgent bool) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	if urgent {
		e.queue = slices.Insert(e.queue, e.urgent, newTask(f))
		e.urgent++
	} else {
		e.idleTasks = append(e.idleTasks, f)
	}
	e.mu.Unlock()
	e.z.wakeForWork()
}

// turnsGiven is how many tasks waiting go before one that gave way.
const turnsGiven = 4

// postTurn is post for a task that goes on with one that gave way: the
// next few waiting (after the urgent ones) go before it, no more.
func (e *scriptEnv) postTurn(f func()) {
	e.mu.Lock()
	if e.closed {
		e.mu.Unlock()
		return
	}
	e.queue = slices.Insert(e.queue, min(e.urgent+turnsGiven, len(e.queue)), newTask(f))
	e.mu.Unlock()
	e.z.wakeForWork()
}

// take is the next task to run (nil: none).
func (e *scriptEnv) take() func() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return nil
	}
	if len(e.queue) == 0 {
		if len(e.idleTasks) == 0 {
			return nil
		}
		f := e.idleTasks[0]
		e.idleTasks = e.idleTasks[1:]
		return f
	}
	f := e.queue[0].f
	e.queue[0].f = nil
	e.queue = e.queue[1:]
	e.urgent = max(e.urgent-1, 0)
	return f
}

// pending says whether tasks wait.
func (e *scriptEnv) pending() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.queue)+len(e.idleTasks) > 0
}

// pump runs queued tasks until the queue's empty or the frame's budget is
// spent (UI thread); then the animation frame callbacks, when frame.
func (e *scriptEnv) pump(frame bool) {
	defer e.yieldTicks()()
	start := time.Now()
	if frame && e.d != nil && e.d == e.z.cur && e.z.holdsPicture() {
		frame, e.frameHeld = false, true // (renderFreed)
	}
	for time.Since(start) < scriptFrameBudget {
		x := e.older()
		if x == nil {
			x = e
		}
		f := x.take()
		if f == nil {
			break
		}
		x.runTask(f)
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
	if frame && e.d != nil && e.d == e.z.cur && (e.d.smil != nil || e.d.dom.HasAnimations()) {
		e.z.smilTick(e.d) // (before them, which see what it makes)
	}
	if frame {
		e.revealPage()
		if e.d != nil {
			e.z.autofocus(e.d)
		}
	}
	if frame {
		e.motionBegins()
	}
	if frame && len(e.rafs) > 0 {
		t := time.Now()
		e.frameStep(false)
		e.z.stepDue = true
		calls := e.rafs
		e.rafs = nil
		now := e.vm.ToValue(e.now())
		for _, c := range calls {
			if !c.fn.IsUndefined() {
				e.timeScript("user-callback", func() string { return "FrameRequestCallback" }, c.fn, func() { e.call(c.fn, js.Undefined, now) })
			}
		}
		e.afterTask()
		e.longTask(t)
		e.z.tl.span("animation frame", e.z.frameName(), t)
	}
	if e.pending() {
		e.z.wakeForWork() // the rest next (what they change is shown)
	}
}

// rejections logs promises rejected with nothing to catch them, once a
// task's over (as browsers' "Uncaught (in promise)").
// Each is told of first, in a task queued for it (one caught before
// that runs isn't): an unhandledrejection event, which can cancel the
// logging.
func (e *scriptEnv) rejections() {
	if len(e.unhandled) == 0 {
		return
	}
	if e.rejectHook == nil {
		e.notifyRejections(e.unhandled)
		return
	}
	if e.toNotify == nil {
		e.toNotify = map[*js.Object]bool{}
	}
	for p := range e.unhandled {
		e.toNotify[p] = true
		delete(e.unhandled, p)
	}
	if !e.notifyQueued {
		e.notifyQueued = true
		e.post(func() {
			e.notifyQueued = false
			e.notifyRejections(e.toNotify)
		})
	}
}

// notifyRejections tells of the rejections in ps (and takes them out).
func (e *scriptEnv) notifyRejections(ps map[*js.Object]bool) {
	for len(ps) > 0 {
		var p *js.Object
		for x := range ps {
			p = x
			break
		}
		delete(ps, p)
		_, v := e.vm.PromiseState(p)
		logIt := true
		if f := e.rejectHook; f != nil {
			e.guard("unhandledrejection", func() error {
				r, err := f(js.Undefined, p.Value(), v, js.Str("unhandledrejection"))
				logIt = err != nil || r.Truthy() // (not cancelled)
				return err
			})
			if e.reported == nil {
				e.reported = map[*js.Object]bool{}
			}
			e.reported[p] = true
		}
		if logIt {
			e.errors++
			e.log("error", "Uncaught (in promise) "+promiseError(v).Error())
		}
	}
}

// now is performance.now(): milliseconds since the page started.
func (e *scriptEnv) now() float64 {
	return e.since(time.Now())
}

// since is t as a page's time: milliseconds since its time origin, to
// 100µs (browsers coarsen it so, outside cross-origin isolation, against
// timing attacks). The ticks are one clock's, a page's and its workers'
// alike, and as Chrome's do they carry the rounding of a clock that's
// been going a while: between two of them it's 0.0999999, whatever the
// scope and however long it's been open.
func (e *scriptEnv) since(t time.Time) float64 { return clockTick(t) - clockTick(e.z.scriptStart) }

// clockStart is when the pages' clock says clockAge.
var clockStart = time.Now()

const clockAge = 1 << 31 // ms: some weeks, a computer's usual time up

// clockTick is t by the pages' clock, in milliseconds, to 100µs.
func clockTick(t time.Time) float64 {
	return float64((t.Sub(clockStart).Microseconds()+clockAge*1000)/100*100) / 1000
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
	held := e.vm.HoldJobs(true)
	err := e.guardErr(limit, f)
	e.vm.HoldJobs(held)
	if err != nil {
		if !e.vm.Running() {
			// (the jobs run once it's been told of, as in browsers)
			defer e.guardFor(limit, "a microtask", e.vm.RunJobs)
		}
		if e.worker != nil && e.worker.killed.Load() {
			return // stopped by terminate(), not by the script
		}
		if ex, ok := err.(*js.Exception); ok && ex.Interrupted() {
			return // an outer guard's stop: that guard reports it
		}
		if ex, ok := err.(*js.Exception); ok {
			file, line, col := thrownAt(ex)
			e.reportEx(ex, what, file, line, col)
			return
		}
		e.errors++
		msg := err.Error()
		en := ConsoleEntry{Source: what, Text: "Uncaught " + msg}
		if tl, ok := err.(*tooLong); ok {
			if short, full := frameSource(tl.at); short != "" {
				en.Source, en.SourceURL = short, full
			}
		}
		e.logEntry("error", what+": "+msg, en)
		if e.worker != nil {
			e.workerUncaught(err)
		}
		if _, ok := err.(*tooLong); ok {
			e.afterStop()
		}
	}
}

// afterStop runs the promise jobs a stopped task left queued (other
// scripts' fetches and renders resolving: a stopped analytics callback
// mustn't take the page's widgets with it), with a limit of their own.
// If they run past it too (a promise loop), they're dropped.
func (e *scriptEnv) afterStop() {
	if e.depth != 0 || e.agent.depth != 0 || e.vm.PendingJobs() == 0 {
		return
	}
	if err := e.guardErr(e.taskLimit, e.vm.RunJobs); err != nil {
		if _, ok := err.(*tooLong); ok {
			e.vm.DropJobs()
			e.errors++
			e.logEntry("error", "promise jobs: "+err.Error(), ConsoleEntry{Source: "promise jobs", Text: "Uncaught " + err.Error()})
		}
	}
}

// guardErr runs f with a time limit, and gives what it threw (the
// console's own evaluation reports that itself).
func (e *scriptEnv) guardErr(limit time.Duration, f func() error) error {
	var mu sync.Mutex
	done, fired := false, false
	var t *time.Timer
	yielded := e.yielding.Load() + e.agent.asked.Load() // the window's turns (zerowork.go) aren't the script's
	// nor is the engine's work for it (layouts it forced), up to a point
	worked, grace := e.engineWork.Load(), time.Duration(0)
	mu.Lock() // t is set before the timer can read it
	of := e   // (till it's done: a stopped timer may be kept a while)
	t = time.AfterFunc(limit, func() {
		mu.Lock()
		defer mu.Unlock()
		e := of
		if e == nil {
			return
		}
		if !done && (e.waiting.Load() > 0 || e.agent.asking.Load() > 0) {
			// Waiting on the network, or an answer: give it the limit again after.
			t.Reset(limit)
			return
		}
		if y := e.yielding.Load() + e.agent.asked.Load(); !done && y > yielded {
			t.Reset(time.Duration(y - yielded))
			yielded = y
			return
		}
		if w := e.engineWork.Load(); !done && w > worked && grace < maxEngineGrace*limit {
			more := min(time.Duration(w-worked), maxEngineGrace*limit-grace)
			grace += more
			worked = w
			t.Reset(more)
			return
		}
		if !done { // not once f's over: that would stop what runs next
			fired = true
			e.vm.Interrupt()
		}
	})
	mu.Unlock()
	if e.agent.depth++; e.agent.depth == 1 {
		e.agent.since.Store(time.Now().UnixNano())
	}
	// (what the script does to custom elements is told them as it does it,
	// not when what ran it ends)
	reacting := e.agent.reacting
	e.agent.reacting = nil
	if e.depth == 0 {
		e.cost = taskCost{}
		e.stopMu.Lock()
		e.busy = true
		e.stopMu.Unlock()
	}
	e.depth++
	entry := e.agent.entry
	e.agent.entry = e
	err := f()
	e.agent.entry = entry
	e.depth--
	if e.agent.depth--; e.agent.depth == 0 {
		e.agent.since.Store(0)
	}
	e.agent.reacting = reacting
	t.Stop()
	defer e.agent.retireDue()
	mu.Lock()
	done, of = true, nil
	stopped := fired
	if e.depth == 0 {
		e.stopMu.Lock()
		e.busy = false
		if e.agent.depth == 0 {
			// (not inside another window's script, whose guard's
			// interrupt must go on stopping it)
			e.vm.ClearInterrupt()
		}
		e.stopMu.Unlock()
	} else if stopped {
		// (not an outer guard's interrupt, which must go on stopping
		// the script that guard runs)
		e.vm.ClearInterrupt()
	}
	mu.Unlock()
	if ex, ok := err.(*js.Exception); stopped && (err == nil || ok && ex.Interrupted()) {
		tl := &tooLong{limit: limit, cost: e.cost}
		if ok {
			tl.at = ex.Frames()
		}
		err = tl
	}
	e.idbCheckpoint()
	return err
}

// tooLong is a script stopped for running past its time limit, and
// where it was.
type tooLong struct {
	limit time.Duration
	at    []js.StackFrame
	cost  taskCost
}

// taskCost is what a task had the page do: layouts and styling it asked
// for (reading boxes and computed styles) and sheets made again for it.
type taskCost struct {
	layouts, styles, sheets spent
}

// spent is how many times something was done, and how long it took.
type spent struct {
	n int
	d time.Duration
}

// spend counts the work begun at t in s, and as the engine's, not the
// script's, for its time limit.
func (e *scriptEnv) spend(s *spent, t time.Time) {
	d := time.Since(t)
	s.n++
	s.d += d
	e.engineWork.Add(int64(d))
}

// maxEngineGrace is how many times its limit a task may be given again
// for the engine's work on its behalf: a script that makes the page lay
// out again and again is still stopped.
const maxEngineGrace = 3

func (c taskCost) String() string {
	var parts []string
	for _, x := range []struct {
		what string
		s    spent
	}{{"layouts", c.layouts}, {"stylings", c.styles}, {"style sheet rebuilds", c.sheets}} {
		if x.s.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s (%v)", x.s.n, x.what, x.s.d.Round(time.Millisecond)))
		}
	}
	return strings.Join(parts, ", ")
}

func (t *tooLong) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "the script ran too long (stopped after %v)", t.limit)
	if c := t.cost.String(); c != "" {
		b.WriteString("; it had the page do " + c)
	}
	for _, f := range t.at {
		b.WriteString("\n    at ")
		b.WriteString(f.String())
	}
	return b.String()
}

// call calls a JS function (or an object's handleEvent) safely.
func (e *scriptEnv) call(fn js.Value, this js.Value, args ...js.Value) js.Value {
	var out js.Value
	f, ok := assertFunction(fn)
	if !ok {
		o := fn.Object()
		if o == nil {
			return js.Undefined
		}
		// An object's handleEvent: what looking it up throws, or that
		// it isn't a function, is the callback's exception.
		e.guard("a callback", func() error {
			var h callable
			if ex := e.vm.Try(func() {
				var ok2 bool
				if h, ok2 = assertFunction(o.Get("handleEvent")); !ok2 {
					panic(e.vm.TypeError("The object's handleEvent is not a function."))
				}
			}); ex != nil {
				return ex
			}
			var err error
			out, err = h(o.Value(), args...)
			return err
		})
		if out.IsUndefined() {
			out = js.Undefined
		}
		return out
	}
	e.guard("a callback", func() (err error) {
		out, err = f(this, args...)
		return
	})
	if out.IsUndefined() {
		out = js.Undefined
	}
	return out
}

// runBuiltin runs one of the engine's own scripts (the prelude and the
// like), compiled once for all the runtime's realms: a frame's window
// doesn't compile them again.
func (e *scriptEnv) runBuiltin(name, src string) (js.Value, error) {
	e.vm.MarkBuiltin(name)
	p, err := e.vm.CompileShared(src, name, src) // (by source: two can have a name)
	if err != nil {
		return js.Undefined, err
	}
	return e.vm.RunProgram(p)
}

// builtin is run for one of the engine's own scripts.
func (e *scriptEnv) builtin(name, src string) {
	e.guardFor(e.runLimit, name, func() error {
		t := time.Now()
		_, err := e.runBuiltin(name, src)
		e.z.tl.span("run", name, t)
		return err
	})
}

// hostBuiltin is builtin for a script that takes the host's operations,
// as __host (it deletes it).
func (e *scriptEnv) hostBuiltin(name, src string) {
	if e.hostObj == nil {
		return
	}
	e.vm.Global().Set("__host", e.hostObj.Value())
	e.builtin(name, src)
}

// run runs a script's source.
func (e *scriptEnv) run(name, src string) { e.runAt(name, src, [2]int{}) }

// runAt is run of a script whose source starts at line at[0], column
// at[1] of the page's (0: its own).
func (e *scriptEnv) runAt(name, src string, at [2]int) { e.runParsed(name, src, at, nil, nil) }

// runParsed is runAt for a script that may have been parsed, ref what its
// import()s go by (nil: the document).
func (e *scriptEnv) runParsed(name, src string, at [2]int, parsed *js.ParsedScript, ref *scriptRef) {
	e.guardFor(e.runLimit, name, func() error {
		t := time.Now()
		var p *js.Program
		var err error
		if parsed != nil {
			p, err = e.vm.CompileParsedScript(parsed, at[0], at[1])
		} else if at[0] > 0 {
			p, err = e.vm.CompileAt(name, src, at[0], at[1])
		} else {
			p, err = e.vm.Compile(name, src)
		}
		e.z.tl.span("compile", name, t)
		if err != nil {
			return err
		}
		if ref != nil {
			p.SetHost(ref)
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
	e.d.needs.add(dueTree)
	if governsStyle(e.csp) {
		for x := n; x != nil; x = x.Parent {
			if x.IsStyle() {
				e.stylesIn(x)
			}
		}
	}
	e.schemeSaid(n)
	e.referrerSaid(n)
	e.langSaid(n)
	// A style element's text or attributes, or a link's: the sheets.
	// (Elements put in or taken out are inserted's and removed's to
	// say: here n is their parent, and a <head> taking a script, as
	// pages load theirs, isn't a change of sheets.)
	// (Not one out of the document: a script making it before putting it
	// in.)
	if e.connected(n) {
		if n.Is(atom.Link) {
			e.d.needs.add(dueSheets)
		}
		for x := n; x != nil && !e.d.needs.has(dueSheets); x = x.Parent {
			if x.IsStyle() {
				e.d.needs.add(dueSheets)
			}
		}
	}
	e.z.restyled()
}

// sheetsMoved notes n put in or taken out: if it is or holds what the
// style sheets are made from, they're to be made again.
func (e *scriptEnv) sheetsMoved(n *dom.Node) {
	if e.d.needs.has(dueSheets) || n.Type != dom.ElementNode {
		return
	}
	if n.Find(sheetish) != nil {
		e.d.needs.add(dueSheets)
		return
	}
	for _, r := range n.ShadowRoots() { // (made before it was put in)
		if r.Find(sheetish) != nil {
			e.d.needs.add(dueSheets)
			return
		}
	}
}

// sheetish says whether n is what styles come from: a style element, a
// style sheet's link, a <base> (the sheets' URLs) or a <meta> (a color
// scheme).
func sheetish(n *dom.Node) bool {
	switch {
	case n.IsStyle(), n.Is(atom.Base), n.Is(atom.Meta):
		return true
	case n.Is(atom.Link):
		for _, r := range dom.Keywords(n.Attr("rel")) {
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
	base string // an inline module's base URL, as it was when it was met
	at   [2]int // an inline one's place in the page's source (line, column; 0: not known)
	url  string
	done chan struct{}
	err  error
	// unasked: its address isn't one, so nothing's fetched: its error event
	// is a task of its own, not in the parser's place.
	unasked bool
	// module: the module's URL (its key, inline) once fetched; later says
	// it runs after the page's other scripts (deferred, or a module).
	module bool
	modURL string
	later  bool
	// async: it runs when it's come, whatever others do; waited: its turn
	// came before it did (late: it took too long).
	async, waited, late bool
	parsed              *js.ParsedScript // a classic one's, once done
	// blank: not a script but an iframe with no src or srcdoc, whose
	// about:blank load fires where the parser makes it (before the
	// scripts after it run)
	blank bool
	// link: not a script but a <link>, whose sheet's load is told of
	// from here on
	link bool
	// note: only something to say in its turn
	note func()
	// refused: the page's CSP refused it (this reports it, in its turn);
	// report: reports what it violated of report-only policies
	refused, report func()
	muted           bool // another origin's, without CORS: its errors aren't the page's to read
	blocks          bool // the parser waits for it, in the head
	fetchOpts
	prio priority
	from string // where an external one came from, in the end
}

// ref is what s's import()s go by.
func (s *scriptSource) ref() *scriptRef {
	r := &scriptRef{base: cmp.Or(s.from, s.base), o: s.fetchOpts}
	if s.muted {
		r.base = noBase
	}
	return r
}

// Kinds of <script>.
const (
	scriptNone = iota
	scriptClassic
	scriptModule
	scriptImportMap
)

// jsEssence are the MIME types that are JavaScript's.
var jsEssence = map[string]bool{"application/ecmascript": true, "application/javascript": true, "application/x-ecmascript": true,
	"application/x-javascript": true, "text/ecmascript": true, "text/javascript": true, "text/javascript1.0": true,
	"text/javascript1.1": true, "text/javascript1.2": true, "text/javascript1.3": true, "text/javascript1.4": true,
	"text/javascript1.5": true, "text/jscript": true, "text/livescript": true, "text/x-ecmascript": true, "text/x-javascript": true}

// scriptSrc is the address a <script> gives ("" none: givesSrc says
// whether it gives one).
func scriptSrc(n *dom.Node) string { src, _ := n.ScriptSrc(); return src }

func givesSrc(n *dom.Node) bool { _, ok := n.ScriptSrc(); return ok }

// scriptKind says what a <script> is to the engine.
func scriptKind(n *dom.Node) int {
	if !n.IsScript() {
		return scriptNone
	}
	t := n.Attr("type")
	if dom.LowerASCII(t) == "module" {
		return scriptModule
	}
	if t == "" {
		// (none, or empty; without one, what language says)
		if l := n.Attr("language"); l != "" && !n.HasAttr("type") && n.Namespace == "" {
			t = "text/" + l
		} else {
			t = "text/javascript"
		}
	} else {
		t = strings.Trim(t, " \t\r\n\f")
	}
	t = strings.ToLower(t)
	switch t {
	case "importmap":
	default:
		// (just the type: with parameters it's another)
		if !jsEssence[t] {
			return scriptNone // JSON, templates…
		}
		if n.HasAttr("nomodule") && n.Namespace == "" {
			return scriptNone // for browsers without modules
		}
		if n.Namespace == "" && n.HasAttr("for") && n.HasAttr("event") {
			// (IE's way of handling events: only the window's load does)
			of, ev := strings.Trim(n.Attr("for"), " \t\r\n\f"), strings.Trim(n.Attr("event"), " \t\r\n\f")
			if dom.LowerASCII(of) != "window" || dom.LowerASCII(ev) != "onload" && dom.LowerASCII(ev) != "onload()" {
				return scriptNone
			}
		}
		return scriptClassic
	}
	return scriptImportMap
}

// blankIframe says n is an iframe with nothing to load (no src or
// srcdoc): its about:blank is there at once.
func blankIframe(n *dom.Node) bool {
	return n.IsFrame() && !n.HasAttr("srcdoc") && (strings.TrimSpace(n.Attr("src")) == "" || strings.EqualFold(strings.TrimSpace(n.Attr("src")), "about:blank"))
}

// runnable says whether a <script> is one to run.
func runnable(n *dom.Node) bool {
	k := scriptKind(n)
	return k == scriptClassic || k == scriptModule
}

// startScripts takes in the page as far as it's parsed, asks for the
// scripts to come, and runs them in order as a task, the parser going on
// between them.
func (e *scriptEnv) startScripts() {
	e.begun = time.Now()
	e.csp = append([]*cspPolicy(nil), e.d.csp...)
	e.d.setPol(e.csp, e)
	e.headerHints()
	e.walkShadow(e.d.dom.Root, func(n *dom.Node) bool {
		if n.Type == dom.ElementNode {
			e.met(n, false)
		}
		return !n.Is(atom.Template)
	})
	e.scriptsAhead()
	if e.d.coming.Load() {
		e.waits.after(sheetWait, func() { e.post(e.renderFreed); e.z.restyled() }) // (holdsPicture's end)
	}
	e.post(func() {
		if e.ready == "complete" || e.abandoned {
			return // (a blank one, reached)
		}
		e.parsing = true
		e.importsReport()
		e.runScripts()
	})
}

// met takes in n, which the parser has made, and queues what's to be done
// of it: in e.scripts, before the parser goes on, or in e.deferred, once
// it's done. live: scripts have been running (what's put in the document
// is looked at as such: scriptEnv's Inserted).
func (e *scriptEnv) met(n *dom.Node, live bool) {
	next := func(s *scriptSource) { e.scripts = append(e.scripts, s) }
	e.seenImg = e.seenImg || isImg(n)
	e.cspMeta(n)
	if n.IsScript() && !n.Started {
		e.trustsScript(n, n.ChildText()) // (the page's own)
	}
	if live {
		e.headMet(n)
	} else if governsStyle(e.csp) {
		for _, c := range checkStyles(e.csp, n, e.d.url, e.fontBase()) {
			if len(c.vs) > 0 && !(c.elem && n.Is(atom.Link)) {
				next(&scriptSource{n: n, note: func() { e.styleRefused(n, c) }})
			}
		}
	}
	if len(e.csp) > 0 {
		for _, a := range n.Attrs {
			if strings.HasPrefix(a.Name, "on") && handlerAttrs[a.Name] {
				if live {
					e.handlerOK(n, a.Name, a.Value)
				} else if ok, vs := e.cspAttr(a.Value); len(vs) > 0 {
					e.noteHandler(n, a.Name, a.Value, ok)
					next(&scriptSource{n: n, note: func() { e.cspReport(vs, n, "execute inline event handler") }})
				}
			}
		}
	}
	e.holdFor(n)
	switch {
	case n.Is(atom.Link):
		if rel := hintOf(dom.Keywords(n.Attr("rel"))); rel != "" {
			e.linkHint(n, rel, true)
		}
		// (its load event, not before the scripts above it have run)
		next(&scriptSource{n: n, link: true})
	case n.IsStyle() && e.linkURLs[n] == nil:
		next(&scriptSource{n: n, link: true})
	case n.IsFrame():
		// (its window is there for the scripts after it)
		next(&scriptSource{n: n, blank: true})
	default:
		e.scriptMet(n)
	}
}

// scriptMet is met for a <script> (or none).
func (e *scriptEnv) scriptMet(n *dom.Node) {
	k := scriptKind(n)
	if n.IsScript() && !n.Started && (k == scriptNone || !givesSrc(n) && n.ChildText() == "") {
		n.ForceAsync = !n.HasAttr("async") // (it's a script's to set going, now)
	}
	if k == scriptNone || n.Started || e.z.ownScriptsOff.Load() { // (a sandbox without allow-scripts)
		return
	}
	src := strings.TrimSpace(scriptSrc(n))
	switch k {
	case scriptImportMap:
		e.ran[n] = true
		if err := e.mods.addImportMap(n.ChildText(), e.resolve("")); err != nil {
			e.guardFor(e.runLimit, e.d.url.String(), func() error { return err })
		}
		e.mods.mapMet(false)
	case scriptModule:
		ok, report := e.cspScript(n, e.resolveIf(scriptSrc(n)), n.ChildText(), true)
		if !ok {
			e.deferred = append(e.deferred, &scriptSource{n: n, later: true, refused: report, url: e.resolveIf(scriptSrc(n))})
			return
		}
		s := &scriptSource{n: n, fetchOpts: scriptOpts(n), module: true, later: true, async: n.HasAttr("async"), done: make(chan struct{}), report: report}
		if givesSrc(n) {
			e.srcFor(s)
		} else {
			s.src, s.base, s.at = n.ChildText(), e.resolve(""), e.d.dom.ScriptPos[n]
		}
		go e.fetchModule(s)
		e.queue1(s)
	case scriptClassic:
		ok, report := e.cspScript(n, e.resolveIf(scriptSrc(n)), n.ChildText(), true)
		if !ok {
			e.queue1(&scriptSource{n: n, later: givesSrc(n) && (n.HasAttr("defer") || n.HasAttr("async")), async: n.HasAttr("async"), refused: report, url: e.resolveIf(scriptSrc(n))})
			return
		}
		s := e.soonFor(n, src)
		if givesSrc(n) {
			if s == nil || src == "" || s.url != e.resolve(src) {
				s = e.classicSource(n)
			}
			n.Started = true // (its fetch, wherever it's moved)
		} else if s == nil || s.src != n.ChildText() {
			s = &scriptSource{n: n, fetchOpts: scriptOpts(n), src: n.ChildText(), at: e.d.dom.ScriptPos[n]}
			if len(s.src) > parseAside {
				e.parseInlineAside(s)
			}
		}
		if s.report = report; !givesSrc(n) {
			s.base = e.resolve("")
		}
		e.queue1(s)
	}
}

// queue1 queues script s: a deferred one, or a module, runs after the
// parser's others (an async one's place is where the parser finds it).
func (e *scriptEnv) queue1(s *scriptSource) {
	if s.later && !s.async {
		e.deferred = append(e.deferred, s)
	} else {
		e.scripts = append(e.scripts, s)
	}
}

// soonFor is n's fetch, if it was begun ahead of the parser.
func (e *scriptEnv) soonFor(n *dom.Node, src string) *scriptSource {
	at, s := n, e.soon[n]
	if s == nil && src != "" && e.pageWrite != nil && e.pageWrite.apart {
		// (what's ahead was found by another parser: its nodes are others)
		u := e.resolve(src)
		for x, o := range e.soon {
			if o.url == u && x.HasAttr("async") == n.HasAttr("async") && x.HasAttr("defer") == n.HasAttr("defer") && scriptOpts(x) == scriptOpts(n) {
				at, s = x, o
				s.n = n
				break
			}
		}
	}
	delete(e.soon, at)
	return s
}

// srcFor sets s's address to what its script's src gives; an empty one
// is an error, and nothing's fetched.
func (e *scriptEnv) srcFor(s *scriptSource) {
	if src := strings.TrimSpace(scriptSrc(s.n)); src != "" {
		s.url = e.resolve(src)
		if _, s.err = url.Parse(s.url); s.err != nil {
			s.unasked = true
		}
	} else {
		s.err, s.unasked = fmt.Errorf("its src is empty"), true
	}
}

// classicSource is n, a script with a src, being fetched.
func (e *scriptEnv) classicSource(n *dom.Node) *scriptSource {
	s := &scriptSource{n: n, fetchOpts: scriptOpts(n), done: make(chan struct{}), async: n.HasAttr("async")}
	e.srcFor(s)
	s.later = n.HasAttr("defer") || s.async
	s.blocks = !s.later && n.Parent != nil && n.Parent.Is(atom.Head)
	s.prio = scriptPriority(s.later, e.seenImg, n.Attr("fetchpriority"))
	go e.fetchScript(s)
	return s
}

// parseInlineAside parses s, a long inline script, off the page's thread.
func (e *scriptEnv) parseInlineAside(s *scriptSource) {
	s.done = make(chan struct{})
	go func(name string) {
		defer close(s.done)
		s.parsed = parseScript(name, s.src)
	}(e.scriptName(s))
}

// mute notes s, about to run, if its errors aren't the page's to read.
func (e *scriptEnv) mute(s *scriptSource) {
	if s.muted {
		if e.muted == nil {
			e.muted = map[string]bool{}
		}
		e.muted[s.url] = true
	}
}

// fetchScript fetches an external script's text.
func (e *scriptEnv) fetchScript(s *scriptSource) {
	defer close(s.done)
	if s.err != nil {
		return
	}
	u, err := url.Parse(s.url)
	if err != nil {
		s.err = err
		return
	}
	req := &Request{URL: u, Referrer: e.d.hereURL(), ReferrerPolicy: s.policy, Dest: "script", blocking: s.blocks || s.blocking, prio: s.prio, integrity: s.integrity, Header: http.Header{"Accept": {"*/*"}}}
	page := origin(e.d.url)
	foreign := u.Scheme != "data" && u.Scheme != "blob" && origin(u) != page
	if s.cors {
		if req.Mode = "cors"; s.credentials {
			req.creds = "include"
		}
		if foreign {
			req.Header.Set("Origin", page)
			req.Anonymous = !s.credentials
		}
	}
	req.refuse = e.d.pol.Load().hop("script-src-elem", u)
	r, err := fetchVia(e.ctx, e.z.fetch, req)
	if err != nil {
		s.err = err
		return
	}
	defer r.Body.Close()
	if r.Status >= 400 {
		s.err = fmt.Errorf("status %d", r.Status)
		return
	}
	if s.cors && foreign && r.swType == "" && !corsAllowed(r.Header, page, s.credentials) {
		s.err = fmt.Errorf("Access to script at '%s' from origin '%s' has been blocked by CORS policy", s.url, page)
		return
	}
	s.from = cmp.Or(r.URL, u).String()
	if ru := cmp.Or(r.URL, u); ru.Scheme != "data" && ru.Scheme != "blob" {
		s.muted = r.swType == "opaque" || !s.cors && r.swType == "" && (r.crossed || origin(ru) != page)
	}
	if s.err = scriptTypeOK(r); s.err != nil {
		return
	}
	s.src, s.err = readScript(r.Body)
	if alg, _ := sriHashes(s.integrity); s.err == nil && alg != "" && (foreign && !s.cors || !sriOK(s.integrity, []byte(s.src))) {
		s.src, s.err = "", errIntegrity
	}
	_, said := headerType(r.Header)
	s.src = textIn([]byte(s.src), cmp.Or(r.Charset, said), s.charset, e.d.dom.Charset)
	if s.err == nil {
		s.parsed = parseScript(s.url, s.src)
	}
}

// fetchModule fetches a module script's graph.
func (e *scriptEnv) fetchModule(s *scriptSource) {
	defer close(s.done)
	if s.err != nil {
		return
	}
	o := s.fetchOpts
	if s.url != "" {
		s.modURL = s.url
		s.err = e.mods.graph(s.url, o)
		return
	}
	s.modURL, s.err = e.mods.inline(s.src, s.base, e.scriptName(s), s.at, o)
}

// blankLoaded tells iframe n its first, blank document has loaded.
func (e *scriptEnv) blankLoaded(n *dom.Node) {
	if f := e.z.frames[n]; f != nil {
		f.child.muteLoad = true
		defer func() { f.child.muteLoad = false }()
	}
	e.fireOn(n, "load", false)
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
				e.blankLoaded(x)
			}
		}
	}()
	n.WalkShadow(func(x *dom.Node) bool {
		if x.Is(atom.Template) && x.Namespace == "" {
			return false // (its content's inert)
		}
		if isImg(x) && !x.Started && imgAsks(x) && e.docOf(x) == e.d.dom {
			e.imgLoad(x)
		}
		if x.IsSVG("use") && !x.Started && e.docOf(x) == e.d.dom && x.Connected() {
			e.useLoad(x)
		}
		if blankIframe(x) && x.Connected() {
			blank = append(blank, x)
		}
		if x.IsFrame() && x.Connected() {
			iframes = append(iframes, x)
		}
		if x.Connected() {
			e.cspMeta(x)
			if e.d.dom.MetasDue[x] {
				e.metaTurn(x)
			}
		}
		if (x.Is(atom.Link) || x.IsStyle()) && x.Connected() {
			e.linkSheet(x)
			return true
		}
		if !runnable(x) || e.holdScripts || e.ran[x] || x.Started || !x.Connected() || e.z.ownScriptsOff.Load() {
			return true
		}
		if !givesSrc(x) && x.ChildText() == "" && !e.scriptChanged(x) {
			return true // (nothing yet: scriptGiven)
		}
		if e.docOf(x) != e.d.dom {
			return true // (one with no window)
		}
		text, ok, base := "", true, e.resolve("")
		if !givesSrc(x) {
			if text, ok = e.scriptText(x); ok && text == "" || e.ran[x] || !x.Connected() {
				return true
			}
		}
		e.ran[x] = true
		x.Started = true
		if !ok {
			return true
		}
		if !e.cspScriptOK(x, e.resolveIf(scriptSrc(x)), text) {
			if givesSrc(x) {
				e.post(func() { e.fireOn(x, "error", false) })
			}
			return true
		}
		e.holdFor(x)
		// a script made with async set false runs in turn with the others
		// so made (Google's module loader counts on it)
		var turn *orderedRun
		if !x.ForceAsync && !x.HasAttr("async") && (givesSrc(x) || scriptKind(x) == scriptModule) {
			turn = &orderedRun{}
			e.inOrder = append(e.inOrder, turn)
		}
		if scriptKind(x) == scriptModule {
			s := &scriptSource{n: x, fetchOpts: scriptOpts(x), module: true, done: make(chan struct{})}
			if givesSrc(x) {
				e.srcFor(s)
			} else {
				s.src, s.base = text, e.resolve("")
			}
			e.scriptsComing++ // (the window's load waits for it)
			go func() {
				e.fetchModule(s)
				e.post(func() {
					e.whenTurn(turn, func() {
						defer func() { e.scriptsComing--; e.holdOver(x) }()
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
		if givesSrc(x) {
			s := &scriptSource{n: x, fetchOpts: scriptOpts(x), done: make(chan struct{}), prio: scriptPriority(true, false, x.Attr("fetchpriority"))}
			e.srcFor(s)
			e.scriptsComing++
			// (those of data: URLs are there at once: they run in the order
			// they were put in)
			var before, sent chan struct{}
			if strings.HasPrefix(s.url, "data:") {
				before, sent = e.dataScript, make(chan struct{})
				e.dataScript = sent
			}
			go func() {
				e.fetchScript(s)
				if sent != nil {
					defer close(sent)
				}
				if before != nil {
					<-before
				}
				e.post(func() {
					e.whenTurn(turn, func() {
						defer func() { e.scriptsComing--; e.holdOver(x) }()
						if s.err != nil {
							e.fireOn(x, "error", false)
							return
						}
						e.running, e.noWrite = x, true
						e.mute(s)
						e.runParsed(s.url, s.src, [2]int{}, s.parsed, s.ref())
						e.running, e.noWrite = nil, false
						e.fireOn(x, "load", false)
					})
				})
			}()
			return true
		}
		prev := e.running
		e.running = x
		defer e.unmade(n, x, e.comingIn)()
		e.runParsed(e.d.url.String()+" (inserted)", text, [2]int{}, nil, &scriptRef{base: base, o: scriptOpts(x)})
		e.running = prev
		return true
	})
}

// unmade holds back the windows of the iframes that come after the script
// x, about to run, in what was put in with it: the rest of n, and then
// next. They're made in their turn. What it returns lets them be.
func (e *scriptEnv) unmade(n, x *dom.Node, next []*dom.Node) func() {
	was, after := e.unframed, false
	var held map[*dom.Node]bool
	hold := func(y *dom.Node) bool {
		if after && y.IsFrame() {
			if held == nil {
				held = map[*dom.Node]bool{}
			}
			held[y] = true
		}
		after = after || y == x
		return true
	}
	n.WalkShadow(hold)
	for _, y := range next {
		y.WalkShadow(hold)
	}
	if held == nil {
		return func() {}
	}
	e.unframed, e.comingIn = held, nil
	return func() { e.unframed = was }
}

// resolve is a URL against the document's base.
func (e *scriptEnv) resolve(s string) string {
	return resolveInW(e.baseOf(e.d.dom), s, docEncoding(e.d.dom))
}

// entered is the window addresses scripts navigate to are relative to: the
// one whose script the browser began (a page calling a function of its
// frame's has those relative to it, not to the frame).
func (e *scriptEnv) entered() *scriptEnv {
	if o := e.agent.entry; o != nil && !o.closed {
		return o
	}
	return e
}

// resolveFor is a URL an element n gives (its href...), resolved as
// resolve does, its query in n's document's encoding.
func (e *scriptEnv) resolveFor(n *dom.Node, s string) string {
	d := n.Doc()
	if d == nil {
		d = e.d.dom
	}
	b := e.baseOf(d)
	if s == "" && b != nil && b.Scheme == "data" {
		return b.String() // (nothing's relative to one, but it has its own)
	}
	return resolveInW(b, s, docEncoding(d))
}

// ------------------------------------------------------------- timers --

// clampNest is how deep timers that set each other are before they wait
// 4 ms at least, as in browsers: a page that goes on by setTimeout(f, 0)
// leaves time for its frames.
const clampNest = 5

// timerCode is what a timer is given to run: a function as it is, else
// the code it stands for.
func (e *scriptEnv) timerCode(fn js.Value, name string) js.Value {
	if o := fn.Object(); o != nil && o.IsFunction() {
		return fn
	}
	where := "Window"
	if e.worker != nil {
		where = "WorkerGlobalScope"
	}
	return js.Str(e.trust(trustedScript, fn, where+" "+name, "execute '"+name+"' on '"+where+"'"))
}

func (e *scriptEnv) setTimer(fn js.Value, ms float64, args []js.Value, repeat bool) int {
	if o := fn.Object(); (o == nil || !o.IsFunction()) && !fn.IsString() {
		fn = js.Str(e.vm.ToString(fn)) // (code: a TrustedScript, say)
	}
	id := e.timerID + 1
	if e.vm.CalledByBuiltin() { // (scripts' own are counted from 1)
		e.ownTimerID--
		id = e.ownTimerID
	} else {
		e.timerID = id
	}
	d := time.Duration(max(ms, 0) * float64(time.Millisecond))
	if repeat || e.timerNest >= clampNest {
		d = max(d, 4*time.Millisecond)
	}
	t := &jsTimer{fn: fn, args: args, interval: d, repeat: repeat, id: id, nest: e.timerNest + 1}
	if s, ok := fn.Export().(string); ok {
		t.ref, _ = e.vm.ActiveHost().(*scriptRef)
		if e.cspUnsafeEval(s) != nil {
			return 0
		}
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
	now := time.Now()
	t.due = now.Add(t.interval)
	e.waitTimer(t, now)
}

// waitTimer has t run when it's due (later, on a page that isn't seen).
func (e *scriptEnv) waitTimer(t *jsTimer, now time.Time) {
	d, held := e.timerWait(t, now)
	t.held = held
	run := func() { e.runTimer(e.nextTimer()) }
	if t.interval <= 0 {
		run = func() { e.runNow(t) }
		if !held { // due now: queued now, not by a goroutine after the frame's tasks
			e.post(run)
			return
		}
	}
	t.t = afterFunc(d, func() { e.post(run) })
}

// stopTimer is a time.AfterFunc's timer that holds nothing once it's
// stopped: Go keeps a stopped timer, and what its function has, among its
// own till it tidies them, or its time comes.
type stopTimer struct {
	t *time.Timer
	f *atomic.Pointer[func()]
}

func afterFunc(d time.Duration, f func()) *stopTimer {
	p := &atomic.Pointer[func()]{}
	p.Store(&f)
	return &stopTimer{time.AfterFunc(d, func() {
		if f := p.Swap(nil); f != nil {
			(*f)()
		}
	}), p}
}

// waits are the one-off timers of a window, or of a tab or frame: stopped
// as it closes, so that they don't keep it till their time comes.
type waits struct {
	mu   sync.Mutex
	m    map[*stopTimer]bool
	over bool
}

// after has f run in d (on a goroutine of its own), unless w's stopped by
// then.
func (w *waits) after(d time.Duration, f func()) *stopTimer {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.over {
		return &stopTimer{time.NewTimer(0), &atomic.Pointer[func()]{}}
	}
	var t *stopTimer
	t = afterFunc(d, func() {
		w.mu.Lock() // (t is set once it's had)
		delete(w.m, t)
		w.mu.Unlock()
		f()
	})
	if w.m == nil {
		w.m = map[*stopTimer]bool{}
	}
	w.m[t] = true
	return t
}

func (w *waits) stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.over = true
	for t := range w.m {
		t.Stop()
	}
	w.m = nil
}

func (t *stopTimer) Stop() bool {
	t.f.Store(nil)
	return t.t.Stop()
}

// runNow runs t, a timer that didn't wait, in the task queued as it was
// set (what was queued before it has run); those due before it first.
func (e *scriptEnv) runNow(t *jsTimer) {
	if n := e.nextTimer(); n != nil && n.due.Before(t.due) {
		e.mu.Lock()
		e.queue = slices.Insert(e.queue, 0, newTask(func() { e.runNow(t) }))
		e.urgent++
		e.mu.Unlock()
		e.runTimer(n)
		return
	}
	if !t.gone {
		e.runTimer(t)
	}
}

// nextTimer is the timer that waited whose turn it is (each firing runs
// one: every timer's comes, though another's firing may run it), or nil.
func (e *scriptEnv) nextTimer() *jsTimer {
	var next *jsTimer
	now := time.Now()
	for _, t := range e.timers {
		if t.gone || t.interval <= 0 || t.due.After(now) {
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
	was := e.timerNest
	e.timerNest = t.nest
	if s, ok := t.fn.Export().(string); ok {
		e.runParsed("a timer", s, [2]int{}, nil, t.ref)
	} else {
		e.timeScript("user-callback", func() string {
			if t.repeat {
				return "TimerHandler:setInterval"
			}
			return "TimerHandler:setTimeout"
		}, t.fn, func() { e.call(t.fn, js.Undefined, t.args...) })
	}
	e.timerNest = was
	if t.repeat && !t.gone {
		t.nest++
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
	v, err := e.vm.RunScript("", src)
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
		e.vm.Interrupt()
	}
}

// linkLoad is a <link>'s load of a sheet: its URL, and what for.
type linkLoad struct {
	key  string
	hint *hinted // a hint's (nil: it asks for nothing)
	told bool    // (its load's to be told of)
	// blocks: the scripts after it wait for it (sheetBlocks).
	blocks bool
	// hides: the page isn't shown before it's here (holdsPicture).
	hides bool
	// coming: it's not here yet.
	coming bool
}

// sheetNew notes that x, a style element or a link, has another sheet: what
// scripts did to the one before is gone with it.
func (e *scriptEnv) sheetNew(x *dom.Node) {
	delete(e.sheetIDs, x)
	e.sheetID(x)
	delete(e.d.dom.CSSOM, x)
	e.d.needs.add(dueSheets | dueTree)
	e.z.restyled()
}

// sheetID is the number of the sheet x has.
func (e *scriptEnv) sheetID(x *dom.Node) int {
	if e.sheetIDs[x] == 0 {
		if e.sheetIDs == nil {
			e.sheetIDs = map[*dom.Node]int{}
		}
		e.sheetsMade++
		e.sheetIDs[x] = e.sheetsMade
	}
	return e.sheetIDs[x]
}

// sheetGone notes that x has none.
func (e *scriptEnv) sheetGone(x *dom.Node) {
	delete(e.linkURLs, x)
	delete(e.d.dom.LinkSheet, x)
	if e.sheetIDs[x] != 0 {
		delete(e.sheetIDs, x)
		delete(e.d.dom.CSSOM, x)
		e.d.needs.add(dueSheets | dueTree)
		e.z.restyled()
	}
}

// styleKids makes style element x's sheet anew, its children having
// changed. (The parser's still at it if it has none.)
func (e *scriptEnv) styleKids(x *dom.Node) {
	if x != nil && x.IsStyle() && e.linkURLs[x] != nil && x.Connected() {
		e.styleSheetLoad(x, true)
	}
}

// linksGone forgets what the links in n, taken out, had loaded: they tell
// of no load, and put in again they load again.
func (e *scriptEnv) linksGone(n *dom.Node) {
	if len(e.linkURLs) == 0 || !n.Is(atom.Link) && !n.IsStyle() && n.FirstChild == nil {
		return
	}
	n.Walk(func(x *dom.Node) bool {
		if x.Is(atom.Link) && !e.moving || x.IsStyle() { // (a link that's moved keeps its)
			e.sheetGone(x)
		}
		return true
	})
}

// styleSheetLoad fires a connected <style>'s load once what it imports
// has come (error if some couldn't).
func (e *scriptEnv) styleSheetLoad(x *dom.Node, again bool) {
	if !x.CSSType() {
		e.sheetGone(x)
		return
	}
	src := x.ChildText()
	if l := e.linkURLs[x]; l != nil && l.key == src && !again {
		return
	}
	load := &linkLoad{key: src}
	e.linkURLs[x] = load
	if !e.meeting || e.sheetIDs[x] == 0 { // (scripts may have asked for it)
		e.sheetNew(x)
	}
	if e.d.dom.Refused(x, false, src) {
		return // (cspstyle.go tells of it)
	}
	done := func(ok, waited bool) {
		if waited {
			e.d.needs.add(dueSheets | dueTree)
			e.z.restyled()
		}
		if waited && e.linkURLs[x] != load {
			return
		}
		if ok {
			e.fireOn(x, "load", false)
		} else {
			e.fireOn(x, "error", false)
		}
	}
	if !strings.Contains(strings.ToLower(src), "@import") {
		e.post(func() { done(true, false) })
		return
	}
	base, allow := e.fontBase(), allowsImport(e.csp, e.d.url)
	e.sheetsComing++
	load.coming = true
	e.holdFor(x)
	e.sheetBlocks(load, x)
	go func() {
		ok, _ := e.d.sheets.imports(e.ctx, src, base, allow, 0)
		if e.ctx.Err() == nil {
			// (the page may have been styled while it was coming)
			e.post(func() { e.sheetsComing--; done(ok, true); load.coming = false; e.sheetCame(load) })
		}
	}()
}

// linkSheet loads a connected stylesheet <link>'s sheet, as it's inserted
// or its href or rel changes (a page may insert the link first and set
// them after: Google's lazily loaded parts wait for that load event), and
// fires load or error once it has. A link loads a URL once until its href
// changes.
func (e *scriptEnv) linkSheet(x *dom.Node) {
	if !x.Connected() || e.d.sheets == nil {
		return
	}
	if x.IsStyle() {
		e.styleSheetLoad(x, false)
		return
	}
	e.holdFor(x)
	rels := dom.Keywords(x.Attr("rel"))
	href := strings.TrimSpace(x.Attr("href"))
	if rel := hintOf(rels); rel != "" {
		e.linkHint(x, rel, false)
		return
	}
	if !has(rels, "stylesheet") || href == "" || x.HasAttr("disabled") || !x.CSSType() {
		e.sheetGone(x) // (made one again, it loads again)
		return
	}
	u := e.resolve(href)
	key := u + " " + x.Attr("type")
	if l := e.linkURLs[x]; l != nil && l.key == key {
		return
	}
	load := &linkLoad{key: key}
	e.linkURLs[x] = load
	shown := func() { // (what it had is there till this one's come)
		if e.d.dom.LinkSheet == nil {
			e.d.dom.LinkSheet = map[*dom.Node]string{}
		}
		e.d.dom.LinkSheet[x] = u
		e.sheetNew(x)
	}
	if governsStyle(e.csp) && !e.cspSheetOK(x, u) {
		noStyle(e.d.dom, x, []styleCheck{{val: x.Attr("href"), elem: true}})
		e.d.needs.add(dueSheets)
		e.post(func() { e.fireOn(x, "error", false) })
		return
	}
	delete(e.d.dom.NoStyle, dom.StyleOf{Node: x})
	if x.HasAttr("crossorigin") {
		e.d.sheets.asksCORS(u, x.Attr("crossorigin"))
	}
	f := e.d.sheets.start(u)
	late := false
	if strings.HasPrefix(u, "data:") {
		<-f.done // (nothing's fetched)
	}
	select {
	case <-f.done:
	default:
		late = true
	}
	_, had := e.d.dom.LinkSheet[x]
	met := e.meeting || !late // (here already: at once)
	if met {
		shown()
	} else if !had {
		shown()
		e.d.dom.LinkSheet[x] = ""
	}
	allow := allowsImport(e.csp, e.d.url)
	e.sheetsComing++
	if late || strings.Contains(f.src, "@import") {
		e.sheetBlocks(load, x)
	}
	load.coming = true
	imported := true
	go func() {
		select {
		case <-f.done:
		case <-e.ctx.Done():
			return
		}
		pu, err := url.Parse(u)
		if err == nil && f.err == nil {
			var w bool
			imported, w = e.d.sheets.imports(e.ctx, f.src, pu, allow, 0)
			late = late || w
		}
		e.postAs(func() {
			if e.linkURLs[x] == load && !met {
				shown()
				late = true
			}
			if late { // (styled without it till now)
				e.d.needs.add(dueSheets | dueTree)
				e.z.restyled()
			}
			e.sheetCame(load)
		}, true)
		e.post(func() {
			defer e.renderFreed()
			load.coming = false
			e.sheetsComing--
			if e.linkURLs[x] != load {
				return // (its href changed meanwhile: that load fires; or it's gone)
			}
			if f.err == nil && !sheetIntact(x, e.d.url, pu, f.src) {
				e.log("error", u+": "+errIntegrity.Error())
				e.fireOn(x, "error", false)
			} else if f.err != nil || !imported {
				e.fireOn(x, "error", false)
			} else {
				e.fireOn(x, "load", false)
			}
		})
	}()
}
