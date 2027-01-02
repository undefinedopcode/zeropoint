package web

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"github.com/undefinedopcode/zeropoint/audio"
	"html"
	"image"
	_ "image/gif"  // decoders for <img>
	_ "image/jpeg" //
	_ "image/png"  //
	"io"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	_ "golang.org/x/image/bmp"  //
	_ "golang.org/x/image/webp" //
	"golang.org/x/net/html/atom"
	"golang.org/x/net/html/charset"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/encoding/unicode"

	zp "github.com/undefinedopcode/zeropoint"
	"github.com/undefinedopcode/zeropoint/internal/canvasx"
	"github.com/undefinedopcode/zeropoint/internal/text"
	"github.com/undefinedopcode/zeropoint/web/block"
	"github.com/undefinedopcode/zeropoint/web/internal/css"
	"github.com/undefinedopcode/zeropoint/web/internal/dom"
	"github.com/undefinedopcode/zeropoint/web/internal/layout"
	"github.com/undefinedopcode/zeropoint/web/internal/style"
	"github.com/undefinedopcode/zeropoint/web/internal/wenc"
	"github.com/undefinedopcode/zeropoint/web/internal/wurl"
)

// Zero is zeropoint's own engine, in pure Go: pages styled by their CSS,
// laid out (blocks and lines, floats, positioning, flexbox, grids,
// tables) and painted, with the interaction the package doc describes.
// It doesn't run scripts yet.
type Zero struct {
	lates     lateBook          // what its pages have to send later (a top engine's)
	bareCaret func(*zp.Painter) // draws the caret where there's no text (placeCaret)
	inputAt   [4]float32        // where what's typed goes, in the view, as last painted (noteCaret)
	blockerState
	vt vtState // a view transition's frames (viewtransition.go)

	// firingSubmit are the forms whose submit event is being fired;
	// plannedSubmit a form.submit() made in one (field, submitter).
	firingSubmit  map[*dom.Node]bool
	inClick       int // click events being told: a form.submit() in one is planned too
	plannedSubmit map[*dom.Node]func()
	// navDoc is the document whose navigation was last logged.
	navDoc *zeroDoc
	// hadPage: it's shown a page, not just the blank it began with.
	hadPage  bool
	con      consoleBuf // the console's lines (zconsole.go)
	net      netLog     // its requests (netrecord.go)
	store    siteStore
	rec      perfRecorder // the devtools' recording (perfrecord.go)
	ins      inspector    // what devtools show of its page (inspect.go)
	ariaView ariaView     // what assistive technology's told of it (zariatree.go)
	fetch    Fetcher
	// resources are what the page has fetched (Resource Timing).
	resources resourceLog
	preloads  preloads
	dark      bool
	theme     *layout.Theme
	uiTheme   *zp.Theme // the app's, for what the engine draws itself
	// Paints counted, and the time they took (for benchmarks).
	paints    int64
	paintTime time.Duration
	followFn  func(string) bool
	// protoHandlers are the pages handling schemes' links (ZeroOptions).
	protoHandlers ProtocolHandlers
	lock          ptrLock      // the pointer, locked to an element (the page's: pointerlock.go)
	lockMoves     [][2]float32 // the moves the page is being told of, locked
	wakes         atomic.Int32 // screen wake locks, the page's and its frames'
	videoLit      atomic.Int64 // when a playing video was last painted (UnixNano)
	fsOn          bool         // the window's fullscreen for the page (fullscreen.go)

	mu   sync.Mutex
	wake func()
	// reduced is the window's reduced motion (UI thread).
	reduced bool
	// frameNow is the frame's time (UI thread; zero outside a paint), and
	// moving says transitions or animations want the next frame.
	frameNow time.Time
	// turnNow is when the script task that runs began: animations stand
	// still within one (zero outside).
	turnNow time.Time
	// stepDue: animation frame callbacks are about to run: animations
	// step to now for them.
	stepDue bool
	moving  bool
	// Scripts' work (zerowork.go): the toolkit runs it (Work), with
	// yieldFn while it does; yielding in its turn; later, input that
	// came in one; the turns counted, and their time.
	hostWorks, yielding bool
	yieldFn             func()
	later               []func()
	scrollQueued        bool
	scrollGen           int    // how often the page has been scrolled
	scrollKeep          func() // scrolls it as the entry a page has taken going back to had it
	yields              int
	yieldTime           time.Duration
	paintLog            []time.Time // (LogPaints; under mu)
	logPaints           bool
	hist                *History
	gen                 int
	cancel              context.CancelFunc
	loading             bool
	prog                float32
	doc                 *zeroDoc
	effects             []zp.WebEffect
	images              map[string]*zeroImage
	// corsImages are the images a crossorigin <img> may have (its server let
	// it), and whether with credentials: got as CORS requests.
	corsImages map[string]bool
	// imageWidths are how wide images are to be (the Width hints), by URL.
	imageWidths map[string]float64
	shapeAsked  map[string]bool // (those askShape has asked for)
	stylesDue   map[string]bool // those on their way for styles (stylesComing)
	// frames0 counts frames painted, forgot is the one SVGs were last
	// forgotten in, and svgDrawn are the SVGs drawn lately (zinlinesvg.go).
	frames0, forgot uint64
	marks           markState             // its scroll markers (ztargets.go)
	pins            map[*dom.Node]markPin // by the containers of the groups
	imagesDone      uint64                // images loaded (or not), counted
	// (zimagekeep.go) docFrame is the frame the document shown was first
	// laid out in: images not used since are the page before's, to be
	// dropped (oldImages); imagesTidy is imagesDone when they were last
	// looked over; imagesMax is for tests.
	docFrame    uint64
	oldImages   bool
	imagesTidy  uint64
	imagesMax   int
	imagesTimer atomic.Bool   // a layout's coming for images that wait
	laidAt      time.Time     // when the page was last laid out afresh
	laidTook    time.Duration // and how long that took (its styles too)
	settling    bool          // Settle's at it: nothing waits
	painting    bool          // the page is being painted
	svgDrawn    []svgDrawn
	svgParts    int         // SVGs drawn in parts (for tests)
	imgGen      int         // counts images arriving: they change the layout
	arrivals    uint64      // all the images that have come (zarrivals.go)
	arrived     *arrivedFor // what of them the task that's running knows of
	// animating says an animated image was painted, at now.
	animating bool
	// What the pointer's event found under it (hitThere).
	hitKept  *hitHere
	hitKeeps bool
	// merged are the moves the pointer's event is of (doMoves).
	merged []zp.WebPointer
	// A meta refresh: where to, when, and whether it's a redirect.
	refreshTo    string
	refreshAt    time.Time
	refreshQuick bool
	now          time.Time

	placed placement // where the view is (Place)

	// UI thread only.
	w, h, scale float32 // the view's size and scale, as the page sees them (zoomed)
	// rawW, rawH and rawScale are the view's as Resize gave them; zoom
	// is the page's zoom (SetZoom; 0 or 1 none).
	rawW, rawH, rawScale float32
	zoom                 float32
	icon                 image.Image // the page's favicon (Icon)
	downloadFn           func(*Download) string
	stays                int     // how often scripts have called off where it was going (document.open, stop)
	sender               *sender // the window sending this one elsewhere now (nil: itself)
	pushSame             bool    // the navigation begun is one navigation.navigate had pushed, though it's to where the page is
	pushNav              bool    // window.open's: it has an entry of its own though the page hasn't loaded
	savedInstead         bool    // a navigation became a download, for the frame's page to know
	menuItems            func(MenuOn) []MenuItem
	pdfs                 []*pdfDoc // the PDFs shown (mu)
	pdfSeq               int
	pdfShown             pdfView
	iconsOn              bool
	iconLinks            []string      // the icon links last loaded from (iconLinks)
	zoomGen              atomic.Uint64 // counts zoom changes, for ControlsGen
	cur                  *zeroDoc      // the document laid out
	page                 *layout.Page
	laid                 laidFor     // what page was laid out for
	viewed               laidFor     // the view as the last frame had it: what a script's layout is for
	laidOnce             atomic.Bool // it has been laid out (for goroutines that load)
	scrollY              float32
	// scrollX is how far the viewport's scrolled across (from the
	// left); fromRight, on a page whose start is at the right
	// (vertical-rl), how far that is from the right end, kept as the page
	// grows (zviewx.go).
	scrollX, fromRight float32
	restoreAt          [2]float32 // where Back or Forward will scroll to, once the page is long enough
	restoreSet         bool
	reader             bool     // the reader view is showing
	readChecked        *zeroDoc // the document readOK is for
	readOK             bool
	scrolls            map[*dom.Node][2]float32 // the page's scroll containers'
	steadies           map[*dom.Node]*steady    // what stays where it shows in them (nil: the viewport; zsteady.go)
	steadyOlds         map[*dom.Node]*style.Computed
	scrollSaid         [2]float32 // where the viewport was as the page last heard it scrolled
	// snapping is the wheel's scrolling, to snap when it stops (snapGen
	// counts its turns; snapDue is the turn a timer found it stopped at,
	// for the UI thread to snap without a page thread).
	snapping *snapGesture
	// snaps is how containers snapped (nil: the viewport) when snapsOf
	// was last laid out.
	snaps   map[*dom.Node]*layout.Snap
	snapsOf *zeroDoc
	resnaps int // how often any has changed how it snaps
	// moved are the containers scrolled since the page came, by its reader
	// or its scripts: they don't start at scroll-initial-targets any more.
	moved map[*dom.Node]bool
	// The wheel's gesture and what's scrolling on its way (zwheel.go,
	// zglide.go).
	gesture    *gesture
	gestureGen int
	gestureDue atomic.Int64
	glides     []*glide
	scrollWait *scrollWait // the script's call that's scrolling
	// scrolledWay is the way each container (nil: the viewport) was last
	// scrolled by so much, snappedTo what each was last seen snapped to
	// (scroll-state()).
	scrolledWay map[*dom.Node]uint8
	snappedTo   map[*dom.Node][2]*dom.Node
	zoomBy      float32 // Ctrl and the wheel, not yet a notch
	smoothing   bool    // a script's scrolling takes its time
	moveX       float32 // how far the pointer's last move went
	moveY       float32
	presses     presses            // those one soon after another
	dblOn       *dom.Node          // a control whose next click is a double click's second
	behind      bool               // the link being followed opens behind the page
	menuTaken   bool               // the page took the right click: no menu of ours
	menuImage   string             // the picture the menu was opened on
	menuApps    []MenuItem         // and the app\'s items in it
	tellsMove   bool               // that's what the page is being told of
	still       bool               // the pointer's told of again where it was
	scrollTold  map[*dom.Node]bool // scroll is on its way to them
	snapGen     int
	snapDue     atomic.Int64
	px, py      float32   // the pointer, in the view
	tl          *Timeline // nil: no timings kept
	held        int       // the buttons held down, as MouseEvent.buttons has them
	bar         *barHold  // the scrollbar the pointer holds
	barHot      barHot    // the one it's on
	hover       string
	pressed     string
	hoverEl     *dom.Node // under the pointer (:hover)
	hoverHit    *dom.Node // hoverEl, or the select's picker that is
	pick        pickState // the select picker that's open
	keyDown     bool      // the last key's keydown wasn't cancelled
	// statusDodge is where the pointer moves the link's status, as it
	// was last painted (statusDodges).
	statusDodge [2]float32
	activeEl    *dom.Node // pressed (:active)
	activeHit   *dom.Node // activeEl, as hoverHit is hoverEl
	// The scroll markers and buttons (dom.Carousel's nodes, of hoverEl,
	// activeEl and focusEl) that are hovered, pressed and focused.
	hoverPart, activePart, focusPart *dom.Node
	focusGive                        *dom.Node // what setPartFocus has setFocus make focusPart
	focusEl                          *dom.Node // with the focus
	// frames are the document's iframes' (zeroframe.go): the one the
	// pointer's over, the one a button was pressed in, the one with the
	// keyboard. host is the engine this one is a frame of, or nil.
	drag        pageDrag // over the page (pagedrag.go)
	topDrag     topDrag
	grip, carry *carrying // a press that may be a drag; one under way (the top page's)
	mousePass   int       // which of an event's two mouse fires (0: both)
	// A press or release is being told of, of button edgeBy and with
	// edgeMods: what's left and come over by it is so by that (hovered).
	edging   bool
	edgeBy   zp.MouseButton
	edgeMods zp.Mods
	locks    zp.Locks // what's locked on the keyboard, as input last said
	// inside says the pointer's over the view (repoint); hoverFor is what
	// the event it last sent is for, as it was before the page heard of it
	// coming there.
	inside                           bool
	hoverFor, hoverGone              *dom.Node // (hoverGone: what it was taken out of)
	keyHeld                          *dom.Node // what Space is pressing (spaceDown)
	frames                           map[*dom.Node]*zframe
	printing                         bool                  // laid out for paper (Print)
	vector                           bool                  // painted as outlines, in a page that's printed
	drawScale                        float32               // the pixels to a CSS pixel, painting
	floatDown                        map[*dom.Node]float32 // printing: layout.Paged.Down
	frameOver, frameHeld, frameFocus *zframe
	// Of the top page (winfocus.go): not the one the keyboard's for, by the
	// app; nor by that or for being unseen, as it's been told; and which of
	// it and its frames was last told it has the focus (nil: it).
	inactive, asleep      bool
	toldFocus             *Zero
	focusSeen             bool      // focusEl shows that it has the focus
	focusShow             *dom.Node // to be scrolled to once it has the focus
	host                  *frameHost
	opening               bool                  // a popup whose first load is still to begin
	openerBoxes           boxes                 // a popup's: those it was opened from
	boxNow                atomic.Pointer[boxes] // its document's
	waits                 waits
	seenDoc               *zeroDoc    // (the timeline's: the last document painted with something in it)
	ownScriptsOff         atomic.Bool // (a frame sandboxed without allow-scripts: its own scripts don't run, but its window's there for its parent's)
	sessMu                sync.Mutex
	certErr               *CertError             // why what was asked for isn't shown, if it's that
	postNav               int                    // the last navigation that sent a form
	postURL               string                 // and to where
	sessions              map[string]*webStorage // sessionStorage by storage key (the top level's)
	stops                 int                    // how many times the page has stopped its loading
	formTurn              int                    // how many forms have been sent to it
	moves                 int                    // changes of its address by scripts since movesSince (mayMove)
	movesSince            time.Time
	focusMoves            int                          // how many times the focus has moved
	refPolicy             atomic.Pointer[string]       // its page's referrer policy ("" the default)
	featPolicy            atomic.Pointer[featPolicies] // its page's Permissions-Policy (capture.go's features')
	pageHints             atomic.Pointer[hintPrefs]    // the top page's client hints
	viewNow               atomic.Pointer[hintView]     // what they say of its window
	prefDark, prefReduced atomic.Bool                  // dark and reduced motion, for client hints
	pastCache             atomic.Bool                  // a hard reload is loading (ReloadPastCache)
	linkEl                *dom.Node                    // the link last found under the pointer (its rel and referrerpolicy)
	frameAnc              atomic.Pointer[[]*url.URL]   // the pages its frame's in, nearest first (frameFetcher)
	// gone is its having been closed: painted once more, before the app
	// takes it from its window, it doesn't start the page's scripts again.
	gone bool
	// swNav is the service worker client its navigation's made; swDoc its
	// document's (serviceworker.go).
	swNav, swDoc   atomic.Pointer[swClient]
	related        *dom.Node                               // the pointer's going there, or came from there (hovered)
	activeUntil    time.Time                               // transient user activation
	audioOut       *audio.Mixer                            // (ZeroOptions.Audio)
	capture        CaptureDevices                          // (ZeroOptions.Capture)
	rtcLoopback    bool                                    // (ZeroOptions.RTCLoopbackOnly)
	noRTC          bool                                    // (ZeroOptions.NoWebRTC)
	pipOpen        func(*PiP)                              // (ZeroOptions.PictureInPicture)
	chooseFn       func(context.Context, FileAsk) []string // (ZeroOptions.ChooseFiles)
	choosing       *choosing                               // a dialog open (the top page's)
	filesIn        []func()                                // (postFiles; under mu)
	dialogs        dialogs                                 // (dialogs.go)
	toldLeave      bool                                    // the page's been told of the navigation coming (mayLeave)
	nowPlaying     func(*Zero, *Playing)                   // (ZeroOptions.NowPlaying)
	nowWas         *Playing                                // what it was last told
	nowEnv         atomic.Pointer[scriptEnv]               // the document that's playing it
	noWindows      bool                                    // (ZeroOptions.NoWindows)
	perms          Permissions                             // (ZeroOptions.Permissions)
	clipboard      ClipboardReader
	notifier       Notifier          // (ZeroOptions.Notifier)
	gamepads       Gamepads          // (ZeroOptions.Gamepads)
	speech         SpeechSynthesizer // (ZeroOptions.Speech)
	recognizer     SpeechRecognizer  // (ZeroOptions.Recognizer)
	credStore      CredentialStore   // (ZeroOptions.Credentials)
	credPrompt     CredentialPrompt  // (ZeroOptions.CredentialPrompt)
	logins         loginState
	autoplay       bool                     // (ZeroOptions.Autoplay, for frames)
	autoplayPolicy atomic.Int32             // an AutoplayPolicy (SetAutoplay)
	mediaRects     map[*dom.Node][4]float32 // media elements' content boxes in the view, as last painted
	handle         uint64                   // its window's, for other windows' scripts (zscriptframe.go)
	popup                                   // the windows window.open made, and the one it is (zeropopup.go)
	unseenSet      atomic.Bool              // SetVisible's last
	unseen         bool                     // the page isn't seen (its goroutine's; the top's)
	unseenAt       time.Time                // since when it's been so, or seen
	heardAt        time.Time                // when it last made a sound, unseen
	frameFocusReq  string                   // a frame's control to give the focus to
	embedScan      struct {
		doc   *zeroDoc
		shape uint64
		els   []*dom.Node
		told  map[*dom.Node]string // whose picture has come, or not: EmbedKey
		bad   map[*dom.Node]string // which policies refused
		// waiting: some shown haven't come
		waiting bool
	}
	frameScan struct {
		doc   *zeroDoc
		shape uint64
		els   []*dom.Node
	}
	form      *zform // the document's form fields
	sel       selState
	findQ     string    // what Find marks
	finding   bool      // the find bar is open
	menuLink  string    // the link the context menu was opened on
	menuVideo *dom.Node // the video it was over, if it may go into a window of its own
	menuID    string    // its items' IDs' prefix
	menuOnce  sync.Once
	cursor    zp.Cursor
	curAt     curAt  // what the pointer's over, for its shape (zcursor.go)
	pending   string // a #fragment to scroll to once laid out
	// target is what its address points at in it (textfragment.go).
	target textTarget
	// recs are the page's pictures recorded (zrecord.go), recN counts
	// them: one's recorded while the window may be painting another, and
	// a third's the last committed (freeRec).
	recs [3]*pageFrame
	recN int
	// th is the page's own goroutine, if it has one (zthread.go).
	th *pageThread
	zscript
}

// ZeroOptions configure a Zero engine.
type ZeroOptions struct {
	Fetcher Fetcher // nil: a NetFetcher
	// Dark tells pages the app is dark (prefers-color-scheme).
	Dark bool
	// Theme, if set, colours what pages leave to the browser: their
	// background when they set none, and text in the browser's default
	// colours where it would be hard to read on the theme's background.
	Theme *zp.Theme
	// Follow decides whether a link clicked loads in the view (true), or
	// is handed to the app as a WebOpenRequested (false). nil follows
	// http, https and file links. Anchors in the page are always
	// followed.
	Follow func(url string) bool
	// Scripts runs pages' scripts (A8's light scripting).
	Scripts bool
	// Console, if set, has what scripts log (and the errors they throw).
	Console func(level, msg string)
	// StorageDir is where pages' localStorage is kept, by origin; "" keeps
	// it for the engine's life only. (MemoryStorage makes one that's in
	// memory, for private windows.)
	StorageDir string
	// Timeline, if not nil, records how pages load (its frames' too).
	Timeline *Timeline
	// Audio plays pages' <audio> and <video>: the app's sound output
	// (audio.Device). nil plays them with nothing to hear (their time
	// passes as it would).
	Audio *audio.Mixer
	// Autoplay lets pages' media play with sound before the user has
	// interacted with them (as test runners' browsers do): AutoplayPolicy
	// AutoplayAllowed.
	Autoplay bool
	// AutoplayPolicy is when pages' media may play by themselves
	// (AutoplayMuted, browsers' default, unless Autoplay).
	AutoplayPolicy AutoplayPolicy
	// Capture are the cameras and microphones pages may capture from
	// (getUserMedia), with Permissions' say; nil: none.
	Capture CaptureDevices
	// Permissions decide what pages may use (camera, microphone); nil:
	// nothing that needs asking.
	Permissions Permissions
	// Clipboard is what pages may read of the clipboard (a zeropoint App
	// is one), with Permissions' say ("clipboard-read"); nil: they may not.
	// (What the user pastes they're given anyway.)
	Clipboard ClipboardReader
	// Notifier shows pages' notifications (the Notifications API), with
	// Permissions' say ("notifications"); nil: pages may not.
	Notifier Notifier
	// Gamepads are the game controllers pages may read (the Gamepad
	// API); nil: none.
	Gamepads Gamepads
	// Speech speaks text for pages (speechSynthesis, which pages see
	// only when it's set and has voices; SystemSpeech is the system's).
	Speech SpeechSynthesizer
	// Recognizer recognizes speech for pages (SpeechRecognition, which
	// pages see only when it's set; FindWhisper finds a go-whisper
	// server's). What it hears is the microphone, with Permissions' say.
	Recognizer SpeechRecognizer
	// Credentials keep pages' saved passwords and passkeys, and
	// CredentialPrompt asks the person before they're kept or used
	// (navigator.credentials and WebAuthn, which pages see only when
	// both are set; SystemCredentials is the desktop keyring's). A
	// LoginPrompt has ordinary login forms' passwords kept too.
	Credentials      CredentialStore
	CredentialPrompt CredentialPrompt
	// ProtocolHandlers keep the pages that handle links of schemes
	// (navigator.registerProtocolHandler); nil: pages' registrations
	// are ignored.
	ProtocolHandlers ProtocolHandlers
	// RTCLoopbackOnly keeps WebRTC to this machine, its addresses
	// shown: for tests (pages' peers otherwise see mDNS names, as
	// browsers' do).
	RTCLoopbackOnly bool
	// NoWebRTC leaves WebRTC out of pages (they see no RTCPeerConnection):
	// for an app that keeps a page to what its Fetcher lets it have, since
	// WebRTC is the one way to the network that isn't the Fetcher's.
	NoWebRTC bool
	// NoWindows has window.open make no window of the page's: it gives
	// null, and the app is asked to open the address (WebOpenRequested,
	// with no Page).
	NoWindows bool
	// Thread runs the page on a goroutine of its own, the window
	// painting the last picture it recorded (a prototype:
	// docs/page-thread-design.md).
	Thread bool
	// turn is the opener's, for a popup of a page with a thread (see
	// pageThread).
	turn *sync.Mutex
	// Download is asked where to save a file the page downloads (see
	// Download): a path (a file there is replaced), or "" not to save it.
	// It's called on a goroutine of the engine's, and may take a moment
	// (to ask), and the app keeps d to show its progress. nil: no
	// downloads (files the engine can't show are errors).
	Download func(d *Download) (path string)
	// MenuItems are the app's own items for a page's context menu, for
	// what it's opened on (a search for the selected text). It's called
	// on the page's goroutine, as each item's Do is.
	MenuItems func(on MenuOn) []MenuItem
	// Blocker decides what pages may ask for, and hides parts of them
	// (ads and trackers: block.Lists); nil: nothing's blocked. What page
	// the user goes to is never asked of it.
	Blocker block.Blocker
	// Icons fetches pages' icons (their favicons: Icon, and the
	// WebIconChanged effect), as a browser's tabs show them.
	Icons bool
	// NowPlaying hears what the page is playing (sound, or video with it),
	// for the desktop's player controls, when that changes: nil, nothing
	// now. It's called on the page's goroutine and mustn't block, or call
	// the engine but for MediaAction. (Package nowplaying has one.)
	NowPlaying func(*Zero, *Playing)
	// PictureInPicture opens a window for a page's video (package web/pip
	// has one); nil: pages are told there's no picture-in-picture. It's
	// called on the page's goroutine and mustn't block.
	PictureInPicture func(*PiP)
	// ChooseFiles asks the user for files (<input type=file>, the file
	// pickers), and gives their paths: none, if they'd rather not. It's
	// called on a goroutine of its own, and returns once the user has
	// chosen or the context's done (package web/filepick has the desktop's
	// dialogs); nil: pages can't ask.
	ChooseFiles func(context.Context, FileAsk) []string
	// Dialogs asks the user what a page's alert, confirm and prompt ask,
	// and whether to leave a page that may lose what they've done
	// (beforeunload), and gives their answer; the page waits for it. It's
	// called on a goroutine of its own, with the window's page, and is to
	// end when the context's done (the page is gone, or stopped). Only a
	// page with a thread (Thread) has dialogs; nil, or without: alert
	// logs, confirm says no, and pages are left without asking.
	Dialogs func(context.Context, *Zero, Dialog) DialogAnswer
}

// NewZero is a Zero engine showing nothing yet.
func NewZero(o ZeroOptions) *Zero {
	f := o.Fetcher
	if f == nil {
		f = &NetFetcher{}
	}
	if ff, ok := f.(*frameFetcher); ok {
		f = ff.f
	}
	z := &Zero{dark: o.Dark, followFn: o.Follow, hist: NewHistory(), images: map[string]*zeroImage{},
		scripts: o.Scripts, consoleFn: o.Console, storageDir: o.StorageDir, tl: cmp.Or(o.Timeline, idleTimeline()), audioOut: o.Audio, autoplay: o.Autoplay,
		capture: o.Capture, perms: o.Permissions, clipboard: o.Clipboard, notifier: o.Notifier, gamepads: o.Gamepads, speech: o.Speech, recognizer: o.Recognizer, credStore: o.Credentials, credPrompt: o.CredentialPrompt, protoHandlers: o.ProtocolHandlers, rtcLoopback: o.RTCLoopbackOnly, noRTC: o.NoWebRTC, noWindows: o.NoWindows, downloadFn: o.Download, menuItems: o.MenuItems, iconsOn: o.Icons, nowPlaying: o.NowPlaying, dialogs: dialogs{fn: o.Dialogs}, pipOpen: o.PictureInPicture, chooseFn: o.ChooseFiles, blockerState: blockerState{blocker: o.Blocker}}
	z.hist.top = true
	z.hist.join(newJointHistory())
	z.hist.joint.plain = !o.Scripts
	z.fetch = &frameFetcher{f: f, z: z}
	z.prefDark.Store(o.Dark)
	if o.Autoplay {
		o.AutoplayPolicy = AutoplayAllowed
	}
	z.autoplayPolicy.Store(int32(o.AutoplayPolicy))
	z.SetTheme(o.Theme)
	if o.Thread {
		z.startThread(o.turn)
	}
	if o.Scripts {
		go builtinBase() // (ready, with luck, when the first page is)
	}
	return z
}

var _ Engine = (*Zero)(nil)

type zeroDoc struct {
	sizesHost   bool                       // its iframe may be sized by it (zframesize.go)
	notSizing   map[*dom.Node]bool         // the <meta>s that came too late to say so
	refresh     *docRefresh                // where it asked to go, once it's loaded (zrefresh.go)
	modified    string                     // its Last-Modified header
	refreshHead string                     // its Refresh header
	loadOver    bool                       // its scripts have had its load event (z.mu held)
	ends        map[string]string          // its Reporting-Endpoints
	boxes       *boxes                     // the sandboxes it's in (nil: not shown yet)
	pol         atomic.Pointer[pagePolicy] // its policies now, for any goroutine (cspload.go)
	printed     bool                       // it's heard beforeprint, and not afterprint yet
	chosen      map[*dom.Node][]chosenFile // the files its file inputs have
	pdf         *pdfText                   // a PDF's, over its pages
	hider       *pageHider                 // what's hidden in it (nil: nothing, or it's not been asked)
	smil        *smilDoc                   // its SVG animations (nil: none yet)
	acts        int                        // how often they have
	autoDone    bool                       // autofocus has had its turn
	autoAll     bool                       // the parser's done, and what it made has been looked through for it
	autoQ       []*dom.Node                // what has it, by when it came
	autoNot     map[*dom.Node]bool         // what's been in that, or isn't to be
	wrote       map[*dom.Node]bool         // the fields and editors the user's typed in (sleep.go)
	sticky      bool                       // the user has interacted with it (sticky activation)
	blank       bool                       // an empty about:blank (blankNow's)
	initial     bool                       // the blank a window or frame begins with
	histDoc     int                        // the document number of its session history entries
	came        *cameBy                    // how it was come to (nil: it's the blank a window begins with)
	referrer    string                     // document.referrer: the Referer its navigation sent
	csp         []*cspPolicy               // its response's Content Security Policies
	memo        *layout.Memo               // what its layouts measured, for the next
	url         *url.URL
	here        *url.URL // what history.pushState made its URL (nil: url)
	outer       *url.URL // the base of the page that made it, if it's a frame's or pop-up's blank or srcdoc (nil: not one)
	base        *url.URL
	title       string
	dom         *dom.Document
	styler      *style.Styler
	sheets      *sheetLoader
	// nav is the navigation that made it: a later document of the same
	// one (the whole page after a part of it) keeps the view's place.
	nav int
	// restore is where to scroll to (Back and Forward), if restoreSet.
	restore    [2]float32
	restoreSet bool
	// readerOf is the page this is the reader view of.
	readerOf *zeroDoc
	// partial says it's what had come of the page so far.
	partial bool
	// feed is what its parser has still to put in (nil: nothing), on the
	// page's thread; coming says there is some.
	feed   *docFeed
	coming atomic.Bool
	// body is what it's being read from (nil: it was all there).
	body *pageBody
	// timing is when its navigation's parts happened (nil: not fetched,
	// as a page given as text).
	timing *navTiming
	// fonts are its web fonts.
	fonts *fontSet
	// stylePolicies are the policies the page came with, if they have a
	// say in styles; importsBad the @imports refused, to report, and
	// importsTold those that were.
	stylePolicies []*cspPolicy
	links         []string // its response's Link headers
	importsBad    []styleCheck
	importsTold   map[string]bool
	// motion is its transitions and animations.
	motion *motion
	// needs is what's to be done before it's shown again (zdue.go).
	needs needs
}

// ------------------------------------------------------------ loading --

func (z *Zero) doLoad(loc string) {
	if h, ok := protocolHandled(z.protoHandlers, strings.TrimSpace(loc)); ok {
		loc = h
	}
	u, err := ParseLocation(loc)
	if err != nil {
		z.failed(&url.URL{Scheme: "about", Opaque: "blank"}, err)
		return
	}
	if !z.mayLeave(false) {
		return
	}
	u = wurl.Tidy(u)
	z.planFor(u.String(), false)
	z.hist.byUser(z)
	// (an address the user gave: Sec-Fetch-User, as when it's typed in
	// Chrome's address bar)
	z.navigate(u, "", false, navOpts{user: true})
}

func (z *Zero) doLoadHTML(src, base string) {
	u, err := url.Parse(base)
	if err != nil || base == "" {
		u = &url.URL{Scheme: "about", Opaque: "blank"}
	}
	z.planFor(u.String(), false)
	z.hist.byUser(z)
	z.start(u, src, true)
}

// loadSrcdoc shows an iframe's srcdoc: its URL about:srcdoc, its origin
// and base URL base's (the parent's).
func (z *Zero) loadSrcdoc(src, base string) {
	outer := z.makerBase()
	z.navPost(func() {
		u, err := url.Parse(base)
		if err != nil || base == "" {
			u = &url.URL{Scheme: "about", Opaque: "srcdoc"}
		}
		z.planFor("about:srcdoc", z.nowAt("about:srcdoc") || z.stillLoading())
		z.navigate(u, src, true, navOpts{srcdoc: true, outer: outer, csp: z.hostPolicies()})
	})
}

// (the back and forward buttons: the user's, Sec-Fetch-User)
func (z *Zero) doBack() { z.goBy(-1) }

func (z *Zero) doForward() { z.goBy(1) }

// goNav moves z through its own history by delta entries, back to where
// that page was scrolled; fromStep is the joint history's step it's from.
// Between entries of the shown document it stays in it: the page is told
// (popstate, and hashchange when the fragment's another), and scrolled.
// user: the person asked (not a script); quiet: the page has had the
// navigate event. went: it did; left: to another document.
func (z *Zero) goNav(delta, fromStep int, user, quiet bool) (went, left bool) {
	z.mu.Lock()
	fresh := func(to *HistoryEntry) bool { return !(z.doc != nil && z.doc.histDoc == to.Doc && z.settledIn()) }
	if to := z.hist.Peek(delta); to != nil && fresh(to) { // (beforeunload, then navigate)
		z.mu.Unlock()
		if z.leavingNow() || !z.mayLeave(false) {
			return false, false
		}
		z.mu.Lock()
	}
	if to := z.hist.Peek(delta); to != nil && !quiet && (!fresh(to) || z.doc == nil || to.originHere() == z.doc.entryOrigin()) { // (another origin's isn't told of)
		ev := navEv{kind: "traverse", url: to.URL, user: user, key: to.Key, id: to.ID,
			sameDoc: z.doc != nil && z.doc.histDoc == to.Doc && z.settledIn()}
		z.mu.Unlock()
		if a := z.navFire(ev); a == "defer" || a == "cancel" && ev.sameDoc {
			return false, false // (the first: not yet)
		}
		z.mu.Lock()
	}
	var from string
	if e, ok := z.hist.Current(); ok {
		z.keepScroll(e)
		from = e.URL
	}
	e := z.hist.Go(delta)
	if e == nil {
		z.mu.Unlock()
		return false, false
	}
	z.hist.fromStep = fromStep
	to, at, doc, dir, key := e.URL, [2]float32{e.ScrollX, e.ScrollY}, e.Doc, e.Directive, e.Key
	sent := e.sentBy()
	leftAt := at
	if e.OwnScroll {
		at = [2]float32{}
	}
	z.effects = append(z.effects, zp.WebNavigated{URL: to})
	same := z.doc != nil && z.doc.histDoc == doc && z.settledIn()
	z.mu.Unlock()
	u, err := url.Parse(to)
	if err != nil {
		return false, false
	}
	if same && z.cur != nil && z.page != nil {
		z.mu.Lock()
		came := z.hist.came
		z.hist.Arrive()
		z.hist.came = came
		z.mu.Unlock()
		f, _ := url.Parse(from)
		gen := z.scrollGen
		z.scrollKeep = func() { z.scrollBackTo(key, leftAt, gen) }
		taken := z.sameDocMoved(u, f != nil && f.Fragment != u.Fragment, from, to, "traverse")
		z.backToFragment(u.EscapedFragment(), dir)
		if !taken { // (else as it says: navigation.go)
			z.scrollBack(key, at)
		}
		return true, false
	}
	o := navOpts{directive: dir, restore: at, restoreSet: true, user: user, past: true, again: true, from: sent.from, policy: sent.policy}
	z.navigateAgain(u, o)
	return true, true
}

// navigateAgain goes to u, where z's been: a frame's about: address as its
// iframe has it now.
func (z *Zero) navigateAgain(u *url.URL, o navOpts) {
	src, given := "", false
	if h := z.host; h != nil && h.parent != nil && u.Scheme == "about" {
		o.outer = z.makerBase()
		if d := z.docHere(); d != nil && d.outer != nil && o.reload {
			o.outer = d.outer // (as it was)
		}
		if from, err := url.Parse(h.parent.docURL()); err == nil {
			if o.from == nil || u.Opaque == "srcdoc" { // (reloading itself, it's as it was)
				o.from = from
			}
			if u.Opaque == "srcdoc" {
				u, src, given, o.srcdoc, o.csp = from, h.el.Attr("srcdoc"), true, true, z.hostPolicies()
			}
		}
	}
	z.navigate(u, src, given, o)
}

// settledIn says whether the document there is is the last navigation's,
// if it's still coming too (z.mu held).
func (z *Zero) settledIn() bool {
	return !z.loading || z.doc != nil && z.doc.body != nil && z.doc.nav == z.gen
}

// setDoc makes d the document (z.mu held): the rest of the one before it
// isn't waited for.
func (z *Zero) setDoc(d *zeroDoc) {
	if old := z.doc; old != nil && old != d && old.body != nil {
		old.body.cancel()
	}
	if d != z.doc {
		// (what the page before was let have, or refused, goes with it)
		p := d.pol.Load()
		strict := p != nil && governs(p.ps, "img-src")
		for u, im := range z.images {
			if im.refused || strict && im.done {
				delete(z.images, u)
				z.imgGen++
			}
		}
	}
	z.doc = d
	z.box(d)
}

func (z *Zero) loadingNow() bool {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.loading
}

func (z *Zero) doReload() { z.reloadNav(false, false) }

// pageReload is a reload the page's script asks for (location.reload,
// history.go(0)).
func (z *Zero) pageReload() {
	z.mu.Lock()
	coming := z.loading
	z.mu.Unlock()
	if z.leavingNow() || z.onFirst() && coming {
		return // (nothing's been loaded: what's to be still is)
	}
	z.mu.Lock()
	h, ok := z.hist.Current()
	at := ""
	if ok {
		at = h.URL
	}
	z.mu.Unlock()
	if ok && z.navFire(navEv{kind: "reload", url: at}) == "" {
		z.reloadSoon()
	}
}

// reloadSoon has the page loaded anew a task from now, unless it's told to
// stop before.
func (z *Zero) reloadSoon() {
	stops := z.stops
	z.post(func() {
		z.navPost(func() {
			if z.stops == stops {
				z.reloadNav(true, false)
			}
		})
	})
}

// reloadNav is doReload; quiet: the page has had the navigate event;
// hard: ReloadPastCache.
func (z *Zero) reloadNav(quiet, hard bool) {
	if z.leavingNow() {
		return
	}
	z.mu.Lock()
	if quiet {
		z.hist.Stay() // (the page asks: it's itself it means, not what was asked for)
	}
	at := z.hist.Asked()
	var sent sender
	if e, ok := z.hist.Current(); ok && e.URL == at {
		sent = e.sentBy()
	}
	z.mu.Unlock()
	if at == "" {
		return
	}
	if !quiet && z.navFire(navEv{kind: "reload", url: at, user: true}) != "" {
		return // (cancelled, or the page took it)
	}
	if u, err := url.Parse(at); err == nil {
		if !z.mayLeave(true) {
			return
		}
		o := navOpts{reload: true, hard: hard, restore: z.scrollKept(), restoreSet: true}
		if quiet {
			o.from = z.refURL() // the page's own (location.reload)
		} else {
			o.user = true // (Sec-Fetch-User, as Chrome's reload button)
			o.from, o.policy, o.again = sent.from, sent.policy, true
		}
		z.navigateAgain(u, o)
	}
}

func (z *Zero) Stop() {
	if z.th != nil {
		z.interruptScripts() // (the page's stopped: so is what it's running)
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.cancel != nil {
		z.cancel()
		z.cancel = nil
	}
	if z.doc != nil && z.doc.body != nil {
		z.doc.body.cancel() // (it ends as far as it's come)
	}
	if z.doc != nil {
		z.hist.Stay()
	}
	z.loading = false
	z.notify()
}

func (z *Zero) doClose() {
	z.gone = true
	if z.host == nil {
		z.StopRecording() // (its sampling is for all tabs)
	}
	z.leavePage()
	z.leavePopups()
	z.closeFrames(nil)
	z.windowGone()
	z.Stop()
	if z.cur != nil {
		z.dropFonts(z.cur, z.viewed.ts)
	}
	z.closeScripts()
	z.waits.stop()
	if z.host == nil && z.cur != nil {
		tidySoon()
	}
	z.closePDF(nil)
	// (a document with no runtime is a service worker client still)
	for _, c := range []*swClient{z.swNav.Swap(nil), z.swDoc.Swap(nil)} {
		if c != nil {
			swDrop(c)
		}
	}
}

func (z *Zero) notify() {
	if z.wake != nil {
		z.wake()
	}
}

// start loads u (or shows src as u) in the background: the page, then
// its style sheets.
func (z *Zero) start(u *url.URL, src string, given bool) { z.load(u, src, given, nil) }

// failed shows why a page couldn't load.
func (z *Zero) failed(u *url.URL, err error) { z.failedAt(z.navNow(), u, err) }

// failedAt is failed for navigation gen.
func (z *Zero) failedAt(gen int, u *url.URL, err error) {
	z.showFailure(gen, u, "Can't load the page", err)
}

// navNow is the last navigation's number.
func (z *Zero) navNow() int {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.gen
}

// showFailure shows a page saying what (in a few words) went wrong with
// u, and err, in its place.
func (z *Zero) showFailure(gen int, u *url.URL, what string, err error) {
	z.showInstead(gen, u, fmt.Sprintf(`<!doctype html><title>%[1]s</title><body style="font-family:sans-serif;margin:3em">
<h1 style="font-size:1.4em">%[1]s</h1><p style="color:#555">%[2]s</p><p>%[3]s</p>`,
		html.EscapeString(what), html.EscapeString(u.String()), html.EscapeString(err.Error())), err)
}

// showInstead shows the page src in the place of u, which failed with err,
// if navigation gen, to it, is still the last.
func (z *Zero) showInstead(gen int, u *url.URL, src string, err error) {
	z.mu.Lock()
	w, h, dark := z.w, z.h, z.dark // Resize can run meanwhile
	z.mu.Unlock()
	d, _ := z.parse(context.Background(), strings.NewReader(src), u, "text/html", "", w, h, dark)
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.gen != gen {
		return // (gone elsewhere since, or told to stay)
	}
	if z.host != nil {
		d.boxes = &boxes{"allow-scripts allow-forms allow-popups allow-top-navigation"} // (of no origin the page knows)
	}
	z.setDoc(d)
	z.certErr = nil
	errors.As(err, &z.certErr)
	z.pdfsDone()
	z.hist.Arrive()
	z.atEntry(d)
	z.loading = false
	z.effects = append(z.effects, zp.WebLoaded{URL: u.String(), Err: err.Error()})
	z.notify()
}

// parse reads a document (HTML; plain text and images are shown in one)
// and its style sheets.
func (z *Zero) parse(ctx context.Context, body io.Reader, u *url.URL, ctype, cs string, w, h float32, dark bool) (*zeroDoc, error) {
	return z.parseWith(ctx, body, u, ctype, cs, w, h, dark, newSheetLoader(ctx, z.fetch, u, sheetWait))
}

// parseWith is parse, getting style sheets through l.
func (z *Zero) parseWith(ctx context.Context, body io.Reader, u *url.URL, ctype, cs string, w, h float32, dark bool, l *sheetLoader) (*zeroDoc, error) {
	defer z.tl.span("parse", u.String(), time.Now())
	var doc *dom.Document
	var feed *docFeed
	xmlName := "" // (an XML document's encoding)
	if xmlType(ctype) {
		// XML: its own parser; one that's not well-formed is shown as
		// before (XHTML as HTML, other XML as text).
		data, err := io.ReadAll(body)
		if err != nil {
			return nil, err
		}
		xmlName = cmp.Or(bomEncoding(data), xmlCharset(cs))
		var rd io.Reader = bytes.NewReader(data)
		parse := dom.ParseXML
		if n := xmlCharset(cs); wenc.Multi(n) {
			rd, parse = strings.NewReader(wenc.DecodeAll(n, data)), dom.ParseXMLText
		} else if cs != "" {
			if r, err := charset.NewReader(rd, ctype+"; charset="+cs); err == nil {
				rd, parse = r, dom.ParseXMLText
			}
		}
		if doc, err = parse(rd, ctype); err != nil {
			doc = nil
		}
		body = bytes.NewReader(data)
	}
	switch {
	case doc != nil:
	case strings.HasPrefix(ctype, "image/"):
		body = strings.NewReader(fmt.Sprintf(`<!doctype html><body style="margin:0"><img src="%s">`, html.EscapeString(u.String())))
	case ctype != "" && !strings.Contains(ctype, "html"):
		if !strings.HasPrefix(ctype, "text/") && !strings.Contains(ctype, "json") && !strings.Contains(ctype, "xml") {
			return nil, fmt.Errorf("can't show %s", ctype)
		}
		data, err := io.ReadAll(body)
		if err != nil {
			return nil, err
		}
		body = strings.NewReader(`<!doctype html><pre style="word-wrap:break-word;white-space:pre-wrap">` +
			html.EscapeString(string(data)) + "</pre>")
		if strings.Contains(ctype, "json") {
			cs = "utf-8" // (JSON is, whatever its type's charset says)
		}
	}
	if doc == nil {
		data, err := io.ReadAll(body)
		if err != nil {
			return nil, err
		}
		name := cmp.Or(xmlName, z.documentEncoding(data, cs, u))
		enc, err := htmlindex.Get(name)
		if err != nil {
			enc, name = unicode.UTF8, "utf-8"
		}
		// a BOM says the encoding; it isn't text (but a second one is)
		switch {
		case name == "utf-8" && bytes.HasPrefix(data, []byte("\xef\xbb\xbf")):
			data = data[3:]
		case name == "utf-16le" && bytes.HasPrefix(data, []byte("\xff\xfe")),
			name == "utf-16be" && bytes.HasPrefix(data, []byte("\xfe\xff")):
			data = data[2:]
		}
		var rd io.Reader = bytes.NewReader(data)
		switch {
		case wenc.Multi(name):
			rd = strings.NewReader(wenc.DecodeAll(name, data))
		case name == "utf-16le" || name == "utf-16be":
			text, _, _ := decodeUTF16(data, false, name == "utf-16be")
			rd = strings.NewReader(text)
		case name != "utf-8":
			rd = enc.NewDecoder().Reader(rd)
		}
		l.inEncoding(name) // (its sheets may be asked for as it's parsed)
		if l.live && z.scripts && scriptableURL(u) {
			doc, feed, err = parseFeed(rd)
		} else {
			doc, err = dom.ParseScripting(rd, z.scripts)
		}
		if err != nil {
			return nil, err
		}
		doc.Charset = name
	} else if doc.Charset == "" {
		doc.Charset = cmp.Or(xmlName, xmlCharset(cs))
	}
	if doc.ContentType == "" && ctype != "" && ctype != "text/html" {
		doc.ContentType = ctype // (an image or text, shown in a page)
	}
	if l.srcdoc {
		doc.Quirks = false
	}
	return z.newDoc(doc, feed, u, w, h, dark, l), nil
}

// newDoc is the document doc, what's to come in its feed (nil: nothing).
func (z *Zero) newDoc(doc *dom.Document, feed *docFeed, u *url.URL, w, h float32, dark bool, l *sheetLoader) *zeroDoc {
	d := &zeroDoc{url: u, dom: doc, feed: feed, csp: l.csp, outer: l.outer}
	if z.host != nil {
		doc.FrameEl = z.host.el
	}
	d.coming.Store(feed != nil)
	if len(l.csp) > 0 {
		doc.HideNonces = true
		doc.HideNoncesIn(doc.Root)
	}
	d.letBase(l.csp)
	d.base = style.DocumentBase(doc, d.ownBase())
	d.title = cmp.Or(doc.Title(), feed.titleAhead())
	if d.title == "" {
		d.title = pathBase(u)
	}
	d.links = l.links
	d.stylePolicies = guardStyles(doc, l.csp, u, d.base)
	if d.setPol(l.csp, nil); !z.scripts {
		d.setPol(d.stylePolicies, nil) // (with its <meta>s')
	}
	doc.SheetOK = func(n *dom.Node, at *url.URL, src string) bool { return sheetIntact(n, u, at, src) }
	doc.Address = func() string { return d.url.String() }
	doc.EmbedOK = func(n *dom.Node) bool { return z.embedOK(d, n) }
	l.parseInline(doc)
	l.prefetch(doc, d.base, z.env(w, h, dark))
	feed.asks(l, d, z.env(w, h, dark))
	d.styler, d.sheets = z.newStyler(d, w, h, dark, l), l
	d.fonts = newFontSet(&d.needs, d.styler.FontFaces, z.env(w, h, dark))
	return d
}

// metaRE finds a <meta> declaring a charset, as far as the prescan for
// one looks (the first 1024 bytes).
var metaRE = regexp.MustCompile(`(?i)<meta\b[^>]*?charset\s*=\s*(?:"([^">]*)"|'([^'>]*)'|["']?\s*([^"'\s;>/]+))`)

// encodingName is the name of label's encoding (htmlindex's), or "".
func encodingName(label string) string {
	enc, err := htmlindex.Get(strings.ToLower(strings.Trim(label, "\t\n\f\r ")))
	if err != nil {
		return ""
	}
	name, _ := htmlindex.Name(enc)
	return name
}

// documentEncoding is the encoding of an HTML document (HTML's
// "determining the character encoding"): its BOM's, else its type's
// charset's (cs), else what a <meta> says, else (in a frame) its
// parent's, if that's of the same origin. Otherwise it's windows-1252,
// but a local file that's valid UTF-8 is read as that (as Firefox's
// detection does; on the web, browsers don't guess UTF-8, so pages
// don't come to rely on it).
func (z *Zero) documentEncoding(data []byte, cs string, u *url.URL) string {
	if n := bomEncoding(data); n != "" {
		return n
	}
	if n := encodingName(cs); n != "" {
		return n
	}
	for _, m := range metaRE.FindAllSubmatch(data[:min(len(data), 1024)], -1) {
		switch n := encodingName(string(m[1]) + string(m[2]) + string(m[3])); n {
		case "":
			continue
		case "utf-16le", "utf-16be":
			return "utf-8"
		case "x-user-defined":
			return "windows-1252"
		default:
			return n
		}
	}
	if h := z.host; h != nil && h.origin == origin(u) && h.origin != "null" &&
		h.charset != "utf-16le" && h.charset != "utf-16be" {
		if h.charset == "" {
			return "utf-8"
		}
		return h.charset
	}
	if u.Scheme == "file" && utf8.Valid(data) {
		return "utf-8"
	}
	return "windows-1252"
}

// bomEncoding is the encoding data's byte order mark says, or "".
func bomEncoding(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte("\xef\xbb\xbf")):
		return "utf-8"
	case bytes.HasPrefix(data, []byte("\xfe\xff")):
		return "utf-16be"
	case bytes.HasPrefix(data, []byte("\xff\xfe")):
		return "utf-16le"
	}
	return ""
}

// xmlCharset is an XML document's encoding's name: the one its type
// gave, else UTF-8 (a declaration's isn't known here).
func xmlCharset(cs string) string {
	if e := wurl.LookupEncoding(cs); e != nil {
		return e.Name
	}
	return "utf-8"
}

// xmlType says documents of type ctype are XML ones, read by the XML
// parser: XHTML, SVG and other XML.
func xmlType(ctype string) bool {
	switch ctype {
	case "application/xhtml+xml", "application/xml", "text/xml":
		return true
	}
	return strings.HasSuffix(ctype, "+xml")
}

func (z *Zero) env(w, h float32, dark bool) css.Env {
	sg := z.screen()
	if z.host == nil || !z.laidOnce.Load() { // (a frame's may be of no size)
		w, h = max(w, 1), max(h, 1)
	}
	return css.Env{Width: float64(w), Height: float64(h), DeviceWidth: float64(sg.W), DeviceHeight: float64(sg.H),
		Scale: 1, Print: z.printing, Dark: dark && !z.printing, ReducedMotion: z.reduced, Scripting: z.scripts && !z.ownScriptsOff.Load()}
}

// scanEnv is imageEnv for a page not parsed yet.
func (z *Zero) scanEnv(w, h float32, dark bool) css.Env {
	env := z.env(w, h, dark)
	env.Scale = float64(z.pixelRatio())
	return env
}

// pixelRatio is the device's pixels per CSS pixel (the window sets it).
func (z *Zero) pixelRatio() float32 {
	z.mu.Lock()
	defer z.mu.Unlock()
	return max(z.scale, 1)
}

// imageEnv is what d's images choose their sources (srcset) for: its
// viewport, and the device's pixels per CSS pixel.
func (z *Zero) imageEnv(d *zeroDoc) css.Env {
	env := d.styler.Env()
	env.Scale = float64(z.pixelRatio())
	return env
}

// SetTheme sets the theme pages' unset colours come from (nil: the
// browser's, white and black).
func (z *Zero) SetTheme(t *zp.Theme) {
	var th *layout.Theme
	if t != nil {
		th = &layout.Theme{Canvas: styleColor(t.Window), Text: styleColor(t.Text), Link: styleColor(t.Accent)}
	}
	z.mu.Lock()
	z.theme, z.uiTheme = th, t
	z.mu.Unlock()
}

func styleColor(c zp.Color) style.Color { return style.Color{R: c.R, G: c.G, B: c.B, A: c.A} }

// SetDark tells pages whether the app is dark.
func (z *Zero) doSetDark(dark bool) {
	z.mu.Lock()
	z.dark = dark
	z.mu.Unlock()
	z.prefDark.Store(dark)
	z.need(dueLayout)
}

// ------------------------------------------------- zp.WebContent ------

func (z *Zero) Notify(wake func()) {
	if th := z.th; th != nil {
		th.mu.Lock()
		th.uiWake = wake
		th.mu.Unlock()
		z.drivenBy.Store(nil) // (as below)
		return
	}
	z.mu.Lock()
	z.wake = wake
	z.mu.Unlock()
	z.drivenBy.Store(nil) // a view shows it: no longer its opener's to run
}

func (z *Zero) Update(s *zp.WebState) {
	if z.th != nil {
		z.threadUpdate(s)
		return
	}
	z.recursor()
	z.mu.Lock()
	defer z.mu.Unlock()
	if u := z.hist.Asked(); u != "" {
		s.URL = u
	}
	s.Title = ""
	if z.doc != nil {
		s.Title = z.doc.title
	}
	s.Loading, s.Progress = z.loading, z.prog
	s.CanBack, s.CanForward = z.hist.CanBack(), z.hist.CanForward()
	s.Cursor = z.cursor
	if f := z.frameOver; f != nil {
		s.Cursor = f.cursor
	}
	if z.form != nil && z.form.focusReq != "" {
		s.FocusControl, z.form.focusReq = z.form.focusReq, ""
	} else if z.frameFocusReq != "" {
		s.FocusControl = z.frameFocusReq
	}
	z.frameFocusReq = ""
	s.Editing = z.textInput()
	z.awake(s)
	s.Effects = append(s.Effects, z.effects...)
	z.effects = z.effects[:0]
}

// Status is where the engine is: its page, title, loading and history
// (for an app's toolbar; safe from any goroutine). Effects aren't in it:
// they're the view's.
func (z *Zero) Status() zp.WebState {
	z.mu.Lock()
	defer z.mu.Unlock()
	var s zp.WebState
	if u := z.hist.Asked(); u != "" {
		s.URL = u
	}
	if z.doc != nil {
		s.Title = z.doc.title
	}
	s.Loading, s.Progress = z.loading, z.prog
	s.CanBack, s.CanForward = z.hist.CanBack(), z.hist.CanForward()
	return s
}

func (z *Zero) Resize(w, h, scale float32) {
	z.mu.Lock()
	z.rawW, z.rawH, z.rawScale = w, h, scale
	k := z.zoomed()
	pw, ph, ps := w/k, h/k, scale*k
	changed := z.w != pw || z.h != ph || z.scale != ps
	z.w, z.h, z.scale = pw, ph, ps
	z.mu.Unlock()
	z.placed.view(w, h)
	if th := z.th; th != nil && changed {
		th.kick(true)
	}
}

// SetZoom zooms the page by k (1 its own size; held between 0.25 and
// 5), as a browser's Ctrl+plus does: it's laid out in a viewport k times
// narrower and drawn k times larger, and devicePixelRatio is k times
// more.
func (z *Zero) SetZoom(k float32) {
	k = max(0.25, min(k, 5))
	z.mu.Lock()
	if z.zoomed() == k {
		z.mu.Unlock()
		return
	}
	z.zoom = k
	w, h, s := z.rawW, z.rawH, z.rawScale
	z.mu.Unlock()
	z.Resize(w, h, s)
	z.zoomGen.Add(1)
}

// Zoom is the page's zoom (SetZoom).
func (z *Zero) Zoom() float32 {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.zoomed()
}

// zoomed is the page's zoom (under mu).
func (z *Zero) zoomed() float32 {
	if z.zoom <= 0 {
		return 1
	}
	return z.zoom
}

// layout styles and lays out the document when it, the view's size or
// the images it shows have changed.
func (z *Zero) layout(p *zp.Painter) {
	w, h := p.Size()
	z.layoutIn(canvasx.Of(p).Text, w, h)
}

// layoutIn is layout, with a text system and the view's size.
func (z *Zero) layoutIn(ts *text.System, w, h float32) {
	if z.inYield() {
		return // painted as it is till the task's done
	}
	z.takeFiles()
	z.refreshDue()
	z.mu.Lock()
	d, imgGen, dark := z.doc, z.imgGen, z.dark
	late := d != nil && d.needs.take(dueLate)
	z.mu.Unlock()
	if d == nil {
		z.page = nil
		return
	}
	if z.blocker != nil {
		z.collapse(d)
	}
	v := laidFor{ts, w, h, imgGen}
	if late {
		// The sheets that came late: style it again with all of them.
		d.styler = z.newStyler(d, w, h, dark, d.sheets.arrived())
		z.mergeFonts(d, z.env(w, h, dark))
		d.needs.add(dueLayout)
	} else if w == z.laid.w && h == z.laid.h {
		var wait time.Duration
		if v.img, wait = z.imagesDue(d, imgGen); wait > 0 {
			z.wakeForImages(wait)
		}
	}
	z.viewed = v
	z.viewNow.Store(&hintView{w: float64(w), h: float64(h), scale: float64(z.pixelRatio())})
	z.laidOnce.Store(true)
	z.placed.view(w, h)
	z.scriptsFor(d)
	z.layoutDoc(d, v)
	z.scrollStates(d, v)
	if d.pdf != nil {
		z.layoutPDF(d, v)
	}
	if !z.worksOutside() {
		z.pumpScripts(d, v)
	}
	if z.scriptsOn() == nil {
		z.autofocus(d)
	}
	z.syncFrames(ts)
	if len(z.popups) > 0 {
		z.drivePopups(ts, w, h)
	}
}

// forced is kind, or for a layout a script asked for (reading where
// something is), "forced " kind: the timeline tells them apart.
func (z *Zero) forced(kind string) string {
	if z.laying {
		return "forced " + kind
	}
	return kind
}

// forcedBy is, for the timeline, where the script is that has the page
// laid out in the middle of it ("": none does).
func (z *Zero) forcedBy() string {
	if !z.laying || z.js == nil || z.js.closed || !z.tl.recording() {
		return ""
	}
	_, at := z.js.callerSource()
	return at
}

// frameName is, for the timeline, the frame's page ("" for the page's
// own engine).
func (z *Zero) frameName() string {
	if z.host == nil || !z.tl.recording() {
		return ""
	}
	return "frame " + z.pageURL().String()
}

// mark records a milestone of the page's load (the page's own, not its
// frames').
func (z *Zero) mark(name string) {
	if z.host == nil {
		z.tl.mark(name)
	}
}

// layoutDoc brings d's page up to date with all it needs (due): what's
// said of the document first, then its styles, and its layout if they
// can't be taken into the page laid out.
func (z *Zero) layoutDoc(d *zeroDoc, v laidFor) {
	if z.jsOf(d) == nil && (d.smil != nil || d.dom.HasAnimations()) {
		z.smilTick(d)
	}
	afresh := z.takeNeeds(d, v.ts)
	if !afresh && z.due(d, v)&dueOther == 0 && z.restyleDoc(d) {
		return
	}
	z.changed() // laid out afresh
	if d != z.cur {
		z.turnTo(d, v.ts)
	}
	z.mu.Lock()
	v.img = z.genHere() // (it's laid out with all that have come)
	z.mu.Unlock()
	z.steadyBefore(d)
	z.cur, z.laid, z.viewed.img = d, v, v.img
	t := time.Now()
	page := z.styleDoc(d, v)
	z.tl.span(z.forced("style"), z.forcedBy(), t)
	t1 := time.Now()
	if page == nil {
		page = z.lay(d, v.ts, v.w, v.h)
	}
	z.page = page
	z.tl.span(z.forced("layout"), z.forcedBy(), t1)
	z.laidOut(d, v)
	z.laidAt = time.Now()
	z.laidTook = z.laidAt.Sub(t)
}

// takeNeeds does what's said to be needed of d itself: its sheets, its
// fields and its fonts brought up to date with it. It reports whether d
// must then be laid out.
func (z *Zero) takeNeeds(d *zeroDoc, ts *text.System) (afresh bool) {
	afresh = z.scriptDirty(d)
	afresh = d.needs.take(dueLayout) || afresh
	if d != z.cur {
		return afresh // (turnTo)
	}
	if z.addFonts(d, ts) {
		afresh = true // a font came: lay the text out again
		if d.styler != nil {
			d.styler.FontsCame(d.dom) // (what's sized in ch is another size)
		}
		d.memo.Reset()
	}
	if d.fonts != nil && d.fonts.scan && !d.partial {
		z.startFonts(d, false)
	}
	return afresh
}

// restyleDoc styles what's marked in d, the page laid out, steps its
// animations, and takes both into the page: false if it must be laid out
// for them.
func (z *Zero) restyleDoc(d *zeroDoc) bool {
	defer z.tl.span(z.forced("restyle"), z.forcedBy(), time.Now())
	if d.dom.Root.Dirty&dom.ChildStyleDirty != 0 || len(d.styler.Changes) > 0 {
		z.changed() // (restyled: perhaps to the same, but shown again)
	}
	ok := z.restyle(d)
	z.motionStyled(d)
	if !ok || d.styler.ContainersUnlaid() {
		return false
	}
	if !z.laying {
		z.takeProgress(d)
	}
	changes, moving := z.motionTick(d)
	z.moving = moving || d.smil.runs()
	if d.motion != nil && len(d.motion.unlaid) > 0 {
		// (steps scripts read since the last frame, first)
		changes = append(d.motion.unlaid, changes...)
		d.motion.unlaid = nil
	}
	// (seen as it was, or as it is now)
	seen := z.showsAny(changes)
	if len(changes) > 0 && !z.page.Restyle(changes) || d.styler.ContainersUnlaid() {
		return false
	}
	if seen || z.showsAny(changes) {
		z.changed()
	}
	if len(changes) > 0 { // (what's transformed may have been what made the page as big)
		if most := max(0, z.page.Height-z.laid.h); z.scrollY > most {
			z.scrollTo(most)
		}
		z.syncX()
		z.holdScrolls()
	}
	z.motionWants()
	return true
}

// turnTo makes d the document shown, in place of the one that is: its
// fonts and fields, and where it's scrolled.
func (z *Zero) turnTo(d *zeroDoc, ts *text.System) {
	if z.cur != nil {
		z.dropFonts(z.cur, ts)
	}
	z.addFonts(d, ts) // those it had, shown again
	d.memo.Reset()
	z.reader = d.readerOf != nil
	z.hoverEl, z.hoverHit, z.activeEl, z.activeHit, z.focusEl = nil, nil, nil, nil, nil
	z.hoverPart, z.activePart, z.focusPart = nil, nil, nil
	z.pick = pickState{}
	if z.cur != d {
		if z.host == nil {
			tidySoon()
		}
		z.forget(d)
	}
	gen := uint64(0)
	if z.form != nil {
		gen = z.form.gen + 1 // the toolkit's controls go
	}
	z.stopChoosing()
	z.form = parseForm(d)
	z.form.logins = &z.logins
	z.watchSelects(d)
	z.form.dates = z.dateLocale()
	z.form.gen = gen
	// The whole page after what had come of it keeps the place.
	if z.cur == nil || d.nav == 0 || d.nav != z.cur.nav {
		z.docFrame, z.oldImages = z.frames0, z.cur != nil
		z.scrollY, z.scrollX, z.fromRight = 0, 0, 0
		z.scrolls = map[*dom.Node][2]float32{}
		z.steadies, z.pins = nil, nil
		z.glides, z.gesture = nil, nil
		z.scrolledWay, z.snappedTo, z.moved = nil, nil, nil
		z.pending = d.url.EscapedFragment()
		z.target = textTarget{frag: z.pending, gen: z.target.gen + 1}
		if t := d.timing; t != nil {
			z.target.directive, z.target.may = t.directive, t.may
		}
		z.restoreAt, z.restoreSet = d.restore, d.restoreSet
	}
}

// forget drops what z remembers of pages other than d, which would keep
// them (and all their scripts have) while d is shown.
func (z *Zero) forget(d *zeroDoc) {
	if z.frameScan.doc != d {
		z.frameScan.doc, z.frameScan.els = nil, nil
	}
	if z.seenDoc != d {
		z.seenDoc = nil
	}
	if z.readChecked != d {
		z.readChecked = nil
	}
	z.dblOn, z.linkEl, z.menuVideo, z.related, z.grip, z.hoverFor, z.keyHeld = nil, nil, nil, nil, nil, nil, nil
	z.top().ins.forgetOf(z) // (made again soon, if it's wanted)
	z.forgetAria()
	z.logins.open, z.logins.used, z.logins.typed, z.logins.want = nil, nil, nil, nil
	clear(z.scrollTold)
	clear(z.mediaRects)
}

// styleDoc styles d for v, its animations stepped. A page styled by its
// containers' sizes is laid out to know them: it's returned, if that's
// how it's to be shown.
func (z *Zero) styleDoc(d *zeroDoc, v laidFor) *layout.Page {
	z.mu.Lock()
	dark := z.dark
	z.mu.Unlock()
	if env := z.env(v.w, v.h, dark); d.styler.EnvMoves(env) {
		d.styler = z.newStyler(d, v.w, v.h, dark, d.sheets.arrived())
		z.mergeFonts(d, env)
	} else {
		d.styler.SetEnv(env)
	}
	z.motionOf(d)
	z.targetStyled(d)
	d.styler.Compute(d.dom)
	z.vtStyle(d)
	page := z.settleContainers(d, v)
	clear(d.styler.Changes) // restyling scripts asked for: laid out now
	d.styler.Changes = d.styler.Changes[:0]
	z.motionStyled(d)
	var moved []style.Change
	moved, z.moving = z.motionTick(d)
	if d.styler.ContainersUnlaid() { // (a keyframe's by a container's size)
		z.settleContainers(d, v)
		z.motionStyled(d)
		m, moving := z.motionTick(d)
		moved, z.moving = append(moved, m...), moving
	}
	z.moving = z.moving || d.smil.runs()
	if len(moved) > 0 || z.moving {
		page = nil // (moved since)
	}
	if d.motion != nil {
		d.motion.unlaid = nil // (laid out afresh)
	}
	return page
}

// laidOut brings what goes by where things are up to date with d's page,
// just laid out: scripts, timelines, controls, and where it's scrolled.
func (z *Zero) laidOut(d *zeroDoc, v laidFor) {
	snaps := z.snapsWere(d)
	d.dom.Root.ClearLayout() // laid out: changes from here on are new
	d.dom.FreshCarousels(func(m *dom.Node) bool { return z.page.PartBox(m) != nil })
	if e := z.scriptsOn(); e != nil && e.d == d {
		e.flow, e.flowOver, e.measure = nil, false, nil
		e.laidOut()
	}
	z.pickerLaid()
	z.topTo(z.page) // (fullscreen elements, popovers, pickers)
	if !d.partial {
		z.startFonts(d, false)
	}
	z.page.Scroll = z.scrolls
	z.settleProgress(d, func() {
		z.page = z.lay(d, v.ts, v.w, v.h)
		z.page.Scroll = z.scrolls
		z.topTo(z.page)
	})
	z.page.Eyes()
	if z.scriptsOn() == nil {
		z.showOption()
	}
	if z.barHot.on && z.barHot.grip == 0 {
		z.page.HotBar = z.barHot.node
	}
	z.form.controlModes(z.page)
	z.form.gen++
	z.sel.dragging = false
	if z.findQ != "" {
		z.findMarks()
	}
	z.placeScroll(d, v.h)
	z.startAt()
	z.resnap(d, snaps)
	if z.scriptsOn() == nil {
		z.nearTargets()
	}
}

// placeScroll scrolls the page to where it's to be, now that it's laid
// out: where it was left, the address's fragment, or where it is, if
// it's still that long.
func (z *Zero) placeScroll(d *zeroDoc, h float32) {
	if was := z.scrolledTo(nil); z.js != nil {
		defer func() {
			if e := z.scriptsOn(); e != nil && z.scrolledTo(nil) != was {
				e.post(func() {
					if z.cur != d {
						return
					}
					// (what's put back by now hasn't moved, for the page)
					if z.scriptLayout(); math.Abs(larger(sub2(z.scrolledTo(nil), z.scrollSaid))) > 1.0/64 {
						z.scrolled()
						z.shifted(nil)
					}
				})
			}
		}()
	}
	switch {
	case z.restoreSet:
		if z.page.Height-h >= z.restoreAt[1] || !d.partial && !d.coming.Load() {
			z.scrollY, z.restoreSet = z.restoreAt[1], false
			z.mu.Lock()
			if e, ok := z.hist.Current(); ok && e.Doc == d.histDoc {
				e.waiting = false
			}
			z.mu.Unlock()
			if x := z.restoreAt[0]; z.rightOrigin() {
				z.fromRight = -x
			} else {
				z.scrollX = x
			}
			z.syncX()
		}
		z.pending, z.steadies = "", nil
		if !d.partial && !d.coming.Load() && z.target.directive != "" {
			z.findTarget() // (marked, but it stays where it was)
			z.target.may = false
		}
	case (z.target.directive != "" || z.target.show != nil) && !d.partial && !d.coming.Load() && z.placeTarget():
		z.pending = ""
	case z.pending != "":
		if n := fragmentElement(d, z.pending); n != nil {
			if z.arrive(n, func(at [2]float32) ([2]float32, [4]float32, bool) {
				return z.page.IntoView(n, atStart, at)
			}, atStart) {
				z.pending = ""
				if ok, _ := focusable(n); ok && z.focusEl == nil {
					z.post(func() {
						if z.cur == d && z.focusEl == nil && n.Connected() {
							z.setFocus(n, true)
						}
					})
				}
			}
		}
		if !d.partial && !d.coming.Load() {
			z.pending = ""
		}
	}
	z.steadyAfter(d)
	d.styler.Reflowed = nil
	z.scrollY = max(0, min(z.scrollY, z.page.Height-h))
	z.syncX()
}

// containerRounds is how many times a page is laid out for its query
// containers, at most: one further in may only have its size once those
// it's in have.
const containerRounds = 8

// settleContainers lays d out, and styles and lays it out again, until
// its query containers have the sizes it was styled with: the page as it
// was last laid out (nil: no style asks about containers).
func (z *Zero) settleContainers(d *zeroDoc, v laidFor) *layout.Page {
	st := d.styler
	if !st.UsesContainers() && !style.ColumnsSaid.Load() {
		return nil
	}
	defer z.tl.span(z.forced("containers"), "", time.Now())
	pend := 0
	if d.motion != nil {
		pend = len(d.motion.pending)
	}
	for i := 0; ; i++ {
		page := z.lay(d, v.ts, v.w, v.h)
		again := style.ColumnsSaid.Load() && z.columnsCount(page)
		if st.UsesContainers() && st.ContainersLaid(page.Containers(), page.Tried()) {
			again = true
		}
		if i == containerRounds || !again {
			st.ContainersSettled()
			if d.motion != nil && i > 0 && pend < len(d.motion.pending) {
				d.motion.joinPending()
			}
			return page
		}
		st.Compute(d.dom)
		z.vtStyle(d)
	}
}

func (z *Zero) Paint(p *zp.Painter) {
	if z.th != nil {
		z.threadPaint(p)
		return
	}
	t := canvasx.Of(p)
	w, h := p.Size()
	z.mu.Lock()
	k := z.zoomed()
	z.mu.Unlock()
	z.vector = t.List.Vector
	f := z.record(t.Text, w/k, h/k, t.Scale*k, p.Now(), p.ReducedMotion())
	f.put(t)
	if f.animate {
		p.Animate()
	}
}

// paint is what Paint did before it recorded: the page laid out (if it
// must be) and drawn into p.
func (z *Zero) paint(p *zp.Painter) {
	defer z.eventsPainted()
	defer z.noteScroll()
	if r := p.ReducedMotion(); r != z.reduced {
		z.reduced = r // prefers-reduced-motion changed
		z.need(dueLayout)
		z.prefReduced.Store(r)
	}
	z.frameNow = p.Now()
	if g := z.snapDue.Swap(0); g != 0 {
		z.endSnap(int(g))
	}
	if !z.worksOutside() {
		z.workGesture()
	}
	z.stepGlides(p.Now())
	z.mu.Lock()
	z.frames0++
	z.mu.Unlock()
	if z.js != nil {
		z.js.frameStep(true)
	}
	z.layout(p)
	z.tidyImages()
	z.frameNow = time.Time{}
	if z.page == nil {
		if z.host == nil {
			w, h := p.Size()
			p.Rect(0, 0, w, h, zp.RGB(255, 255, 255))
		}
		return
	}
	z.page.Host = z.hostStyle()
	z.page.SelectedHolds = z.selectionHolds
	z.now, z.animating = p.Now(), false
	z.page.Clock = func() time.Time { z.animating = true; return z.now }
	z.mu.Lock()
	z.page.Theme = z.theme
	z.mu.Unlock()
	t0 := time.Now()
	pt := time.Now()
	z.scriptHighlight()
	z.customHighlights()
	z.placeCaret(p.Now())
	z.painting, z.drawScale = true, p.Scale()
	z.paintPage(p)
	z.painting = false
	if z.bareCaret != nil {
		z.bareCaret(p)
	}
	z.paintCarried(p)
	z.tl.span("paint", "", pt)
	if z.tl.recording() && z.host == nil && z.cur != z.seenDoc && z.showsSomething() {
		z.seenDoc = z.cur
		z.mark("first paint") // (of something to see)
	}
	if z.form != nil && z.form.moved(z.page.Placed) {
		z.form.gen++
	}
	z.paints++
	z.paintTime += time.Since(t0)
	z.mu.Lock()
	if z.logPaints {
		z.paintLog = append(z.paintLog, t0)
	}
	z.mu.Unlock()
	if z.animating || len(z.glides) > 0 || z.moving && (!z.ticks() || z.motionShows()) {
		p.Animate()
	} else {
		z.motionWants()
	}
	_, h := p.Size()
	pinX, pinY := z.pinned()
	if rs := z.page.RootStyle(); z.page.Height > h && !pinY && (rs == nil || rs.ScrollbarWidth != "none") { // where the view is in the page
		w := z.laid.w
		th := max(24, h*h/z.page.Height)
		ty := (h - th) * z.scrollY / (z.page.Height - h)
		bw, c := layout.BarLook(rs, z.barHot.on && z.barHot.node == nil, z.page.Canvas())
		p.Box(w-2-bw, ty+2, bw, th-4, zp.BoxStyle{Fill: c, Radius: [4]float32{bw / 2, bw / 2, bw / 2, bw / 2}})
	}
	if rs := z.page.RootStyle(); (z.page.Width > z.laid.w || z.page.Left > 0) && !pinX && (rs == nil || rs.ScrollbarWidth != "none") { // and across
		w := z.laid.w
		all, left := z.page.Width+z.page.Left, z.page.Left
		tw := max(24, w*w/all)
		tx := (w - tw) * (z.scrollX + left) / (all - w)
		bw, c := layout.BarLook(rs, false, z.page.Canvas())
		p.Box(tx+2, h-2-bw, tw-4, bw, zp.BoxStyle{Fill: c, Radius: [4]float32{bw / 2, bw / 2, bw / 2, bw / 2}})
	}
	if z.host == nil {
		z.paintInspected(p)
		z.paintStatus(p)
	}
}

// linkAt is the link at (x, y) in the view, or "".
func (z *Zero) linkAt(x, y float32) string {
	if z.page == nil || z.cur == nil {
		return ""
	}
	n, b := z.hitAt(x, y)
	if z.pressable(layout.PartAt(b)) != nil {
		return ""
	}
	for n = element(n); n != nil; n = dom.FlatParentElement(n) {
		if href, ok := n.Link(); ok {
			z.linkEl = n
			return z.resolve(href)
		}
	}
	return ""
}

// linkHref is where link n leads ("" if it's none).
func linkHref(n *dom.Node) string { href, _ := n.Link(); return href }

// movedTo is d's URL changed to u within the document (pushState, or a
// move to another of its history entries): what it asks for is asked
// from there, and its links are relative to it.
func (d *zeroDoc) movedTo(u *url.URL) {
	if d == nil || u == nil || d.url == nil || u.Scheme != d.url.Scheme || u.Host != d.url.Host ||
		u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "file" {
		return
	}
	d.here = u
	if d.dom != nil {
		d.base = style.DocumentBase(d.dom, d.ownBase())
	}
}

// ownBase is what d's relative addresses go by but for a <base> of its own.
func (d *zeroDoc) ownBase() *url.URL { return cmp.Or(d.outer, d.hereURL()) }

// baseNow is what the shown page's relative addresses go by, for a blank
// or srcdoc document it makes (nil: not known).
func (z *Zero) baseNow() *url.URL {
	if e := z.liveScripts(); e != nil {
		if b := e.baseOf(e.d.dom); b != nil {
			if u, err := url.Parse(b.String()); err == nil {
				return u
			}
		}
	}
	if d := z.docHere(); d != nil {
		return d.base
	}
	return nil
}

// hereURL is d's URL now.
func (d *zeroDoc) hereURL() *url.URL {
	if d.here != nil {
		return d.here
	}
	return d.url
}

// refURL is the shown document's URL as the referrer of what it asks for
// (or nil), on the UI thread.
func (z *Zero) refURL() *url.URL {
	if z.js != nil && !z.js.closed && z.js.d != z.cur {
		return z.js.d.hereURL()
	}
	if z.jsDue != nil {
		return z.jsDue.hereURL()
	}
	if z.cur != nil {
		return z.cur.hereURL()
	}
	return nil
}

// lineEnds takes tabs and line ends out of a URL, as browsers do.
var lineEnds = strings.NewReplacer("\t", "", "\n", "", "\r", "")

// resolve is a link's address against the document's base, or "".
func (z *Zero) resolve(href string) string {
	href = lineEnds.Replace(strings.TrimSpace(href))
	d := z.cur
	if d == nil && z.js != nil {
		d = z.js.d // (a frame just made: not shown yet)
	}
	if d == nil || d.base == nil {
		return href
	}
	if u, err := d.ref(href); err == nil {
		s := u.String()
		if u.Fragment == "" && strings.HasSuffix(href, "#") && !strings.Contains(s, "#") {
			s += "#" // (href="#" is the page's top, not the page again; net/url drops it)
		}
		return s
	}
	return ""
}

func (z *Zero) doPointer(e zp.WebPointer) {
	z.locks = e.Locks
	if z.inYield() {
		z.afterYield(func() { z.Pointer(e) })
		return
	}
	if z.host == nil && z.lock.el != nil {
		z.lockedPointer(e)
		return
	}
	if z.keepsBack(e) {
		return
	}
	z.mu.Lock()
	k := z.zoomed()
	z.mu.Unlock()
	e.X, e.Y = e.X/k, e.Y/k // into the page's pixels
	if z.host == nil && e.Action != zp.WebLeave && !z.still {
		defer z.tl.span("event", map[zp.WebPointerAction]string{zp.WebMove: "pointer moved", zp.WebPress: "press", zp.WebRelease: "release"}[e.Action], time.Now())
	}
	if z.hover != "" && z.statusDodges(z.px, z.py) != z.statusDodges(e.X, e.Y) {
		z.redraw() // the link's status moves
	}
	if z.host == nil && z.inspectPointer(e) {
		return
	}
	if z.host == nil && z.carry != nil {
		z.carryPointer(e)
		return
	}
	z.moveX, z.moveY = e.X-z.px, e.Y-z.py
	z.px, z.py = e.X, e.Y
	z.inside = e.Action != zp.WebLeave
	if e.Action == zp.WebPress || e.Action == zp.WebRelease {
		z.userActivated()
	}
	if e.Action == zp.WebPress {
		z.countPress(e)
		z.dblOn = nil
		if z.host == nil {
			z.menuTaken = false
		}
	}
	z.keepHits(true) // (till the page's told: hoverAt)
	defer z.keepHits(false)
	if z.barPointer(e) {
		return
	}
	if z.grip != nil && e.Action == zp.WebMove && e.Held && z.frameAt(e.X, e.Y) != nil && z.gripMoved(e) {
		return // (dragged straight onto a frame)
	}
	if e.Action == zp.WebPress {
		z.keysHere()
	}
	if z.framePointer(e) {
		return
	}
	link := ""
	if e.Action != zp.WebLeave {
		link = z.linkAt(e.X, e.Y)
	}
	z.edgeMods = e.Mods
	switch e.Action {
	case zp.WebPress:
		z.held |= buttonBit(e.Button)
		z.edging, z.edgeBy = true, e.Button
	case zp.WebRelease:
		z.held &^= buttonBit(e.Button)
		z.edging, z.edgeBy = true, e.Button
	}
	defer func() { z.edging = false }()
	z.takeCapture()
	z.hoverAt(e.X, e.Y, e.Action == zp.WebLeave)
	z.spinHover(e.Action == zp.WebLeave)
	over := link
	if z.cur != nil && z.cur.pdf != nil && strings.HasPrefix(link, pdfAct) {
		over = "" // (a PDF's bar's: not an address to show)
	}
	z.mu.Lock()
	told := over != z.hover
	if told {
		z.hover = over
		z.effects = append(z.effects, zp.WebLinkHovered{URL: over})
	}
	z.mu.Unlock()
	if told {
		z.redraw() // (its address is shown: paintStatus)
	}
	switch e.Action {
	case zp.WebMove:
		if g := z.hoverGone; g != nil && z.hoverFor != nil && !z.hoverFor.Connected() {
			z.hoverFor = g
			was := z.mousePass
			z.mousePass = mouseOnly // (its pointermove went with what it was for)
			defer func() { z.mousePass = was }()
		}
		z.hoverGone = nil
		if js := z.scriptsOn(); js != nil && js.wantsMouse("mousemove") && !z.top().still && z.hoverFor != nil && z.hoverFor.Connected() {
			z.tellsMove = true
			z.mouse(z.hoverFor, "mousemove", e.X, e.Y, zp.ButtonLeft, e.Mods) // (a move's button is 0)
			z.tellsMove = false
		}
		if e.Held && e.Button == zp.ButtonLeft && !z.gripMoved(e) {
			z.selectDrag(e.X, e.Y)
		}
	case zp.WebPress:
		z.pressed = link
		z.pickerDismiss(z.hoverHit)
		z.setActive()
		var on []*dom.Node
		for n := z.hoverHit; n != nil && e.Button == zp.ButtonLeft; n = dom.FlatParentElement(n) {
			on = append(on, n)
		}
		ok := z.mouse(z.pointerOn(), "mousedown", e.X, e.Y, e.Button, e.Mods)
		if e.Button == zp.ButtonRight && !z.mouse(z.hoverEl, "contextmenu", e.X, e.Y, e.Button, e.Mods) {
			z.fsTop().menuTaken = true // (the page's own menu, or none)
		}
		if js, r := z.scriptsOn(), z.hoverHit; ok && js != nil && e.Button == zp.ButtonLeft && r.Is(atom.Input) &&
			strings.EqualFold(r.Attr("type"), "range") && js.capture == nil && r.Connected() && !dom.Disabled(r) {
			js.capture = r // (a slider's dragged from anywhere)
		}
		z.grip = nil
		if ok && e.Button == zp.ButtonLeft && z.activePart == nil {
			z.grip = z.gripAt(e.X, e.Y, on)
		}
		if f := focusIn(z.hoverHit); ok && e.Button == zp.ButtonLeft && f != nil {
			z.loginOffer(z.fieldAt(f))
		}
		if ok && e.Button == zp.ButtonLeft {
			z.spinPress()
		}
		if !ok || e.Control != "" {
			return // the page took it: no selecting or focusing (or the control does it)
		}
		if e.Button == zp.ButtonLeft {
			if z.activePart != nil {
				z.dropSelection()
			} else if z.grip != nil && z.grip.sel {
				// (what's selected stays so, till it's let go)
			} else if link == "" && (z.grip == nil || z.grip.n.Is(atom.Img)) {
				if z.pressSelects(e.X, e.Y) {
					z.selectPress(e.X, e.Y)
					z.editPress(e.X, e.Y)
				}
			} else {
				z.setSelection(layout.TextRange{})
			}
			if z.pickerPress(z.hoverHit) {
				break
			}
			f := focusIn(z.hoverHit)
			z.takeFocus()
			if p := z.activePart; p != nil {
				if !p.Pseudo.Off {
					z.setPartFocus(p, false)
				}
				break
			}
			if f != nil || dom.PickerIn(z.hoverHit) == nil { // (a picker keeps it)
				z.setFocus(f, false)
			}
			if fl := z.fieldAt(f); fl != nil && z.page.Controls[f] != 0 {
				z.form.focusReq = fl.id // its control takes the focus
			}
		}
	case zp.WebRelease:
		z.sel.dragging = false
		if g := z.grip; g != nil {
			if z.grip = nil; g.sel && e.Button == zp.ButtonLeft { // a click on what's selected
				z.selectPress(e.X, e.Y)
				z.editPress(e.X, e.Y)
				z.sel.dragging = false
			}
		}
		pressed, part := z.activeEl, z.activePart
		if part != nil {
			z.setState(part, dom.Active, false)
			z.activePart = nil
		}
		if z.activeHit != nil {
			z.setChain(z.activeHit, nil, dom.Active)
			z.activeEl, z.activeHit = nil, nil
			z.restyled()
		}
		on, upOn := z.hoverHit, z.pointerOn()
		had := z.capturing()
		if up := z.mouse(upOn, "mouseup", e.X, e.Y, e.Button, e.Mods); up && e.Button == zp.ButtonLeft {
			z.pickerRelease(on, pressed)
		} else if up && (e.Button == zp.ButtonBack || e.Button == zp.ButtonForward) {
			defer z.top().sideUnused(e.Button)
		}
		z.spinRelease()
		if js := z.scriptsOn(); js != nil && js.captured != nil && js.capture == nil {
			z.takeCapture()
			defer z.hoverAt(e.X, e.Y, false) // (after its click)
		}
		if pressed != nil && !pressed.Connected() {
			pressed = nil // (taken out as it was let go)
		}
		if had != nil && pressed != nil && pressed != had {
			link = "" // (what had the pointer has the click)
		}
		clicked := pressed != nil && pressed == upOn && part == z.pressable(z.hoverPart)
		if pressed != nil && !clicked {
			z.traceNote("pressed " + describeNode(pressed) + ", released on " + describeNode(upOn) + ": no click")
		}
		if clicked && e.Button == zp.ButtonLeft && z.presses.n == 2 {
			if f := z.fieldAt(pressed); e.Control != "" && f != nil && f.tellsClick() {
				z.dblOn = pressed // (after its click)
				z.pressed = ""
				return
			}
			defer z.mouse(pressed, "dblclick", e.X, e.Y, e.Button, e.Mods)
		}
		if e.Control != "" {
			z.pressed = ""
			if f := z.fieldAt(pressed); clicked && e.Button == zp.ButtonLeft && (f == nil || !f.tellsClick()) {
				z.mouse(pressed, "click", e.X, e.Y, e.Button, e.Mods)
			} else if clicked && e.Button != zp.ButtonLeft {
				z.mouse(pressed, "auxclick", e.X, e.Y, e.Button, e.Mods)
			}
			return
		}
		done, path := false, pathOf(pressed)
		if clicked && e.Button == zp.ButtonLeft {
			var ok bool
			if ok, done = z.clickThen(pathOf(pressed), func() bool { return z.mouse(pressed, "click", e.X, e.Y, e.Button, e.Mods) }); !ok {
				z.pressed = ""
				return // the page handled it
			}
			if part != nil {
				z.pressed = ""
				z.partClicked(part)
				return
			}
		}
		if e.Button != zp.ButtonLeft && pressed != nil {
			in := pressed
			if had != nil && had.Connected() {
				in = had
			} else if !clicked {
				in = commonElement(pressed, upOn)
			}
			if !z.mouse(in, "auxclick", e.X, e.Y, e.Button, e.Mods) {
				z.pressed = ""
				return // (the page handled it)
			}
		}
		if !clicked && e.Button == zp.ButtonLeft && pressed != nil {
			// Pressed on one element and let go on another: it's a click on
			// what they're both in.
			in := commonElement(pressed, upOn)
			if had != nil && had.Connected() {
				in = had
			}
			if in != nil {
				if ok, _ := z.clickThen(pathOf(in), func() bool { return z.mouse(in, "click", e.X, e.Y, e.Button, e.Mods) }); !ok {
					z.pressed = ""
					return
				}
			}
		}
		if e.Button == zp.ButtonLeft && clicked {
			if done || isMediaEl(pressed) && z.mediaClick(pressed) {
				link = ""
			} else if at := slices.Index(path.path, z.linkEl); link == "" || at >= 0 {
				// (what's in the link may take the click before it does)
				if follows := false; !z.activate(path, true, func(*dom.Node) { follows = true }) || !follows {
					link = ""
				}
			}
		}
		if link != "" && link == z.pressed && (e.Button == zp.ButtonLeft || e.Button == zp.ButtonMiddle) {
			// (in a new tab, behind this one unless Shift's held too)
			aside := e.Button == zp.ButtonMiddle || e.Mods&(zp.ModCtrl|zp.ModSuper) != 0
			z.behind = aside && e.Mods&zp.ModShift == 0
			if aside || z.linkEl == nil {
				z.follow(link, aside)
			} else {
				z.followTarget(link, z.targetOf(z.linkEl))
			}
			z.behind = false
		}
		z.pressed = ""
	}
}

// presses counts presses in one place, one soon after another: a double
// click's, a triple's (MouseEvent.detail).
type presses struct {
	n    int
	b    zp.MouseButton
	x, y float32
	at   time.Time
}

// countPress counts press e.
func (z *Zero) countPress(e zp.WebPointer) {
	at := e.Time
	if at.IsZero() {
		at = time.Now()
	}
	p := &z.presses
	if p.n > 0 && p.b == e.Button && at.Sub(p.at) < 500*time.Millisecond && abs32(e.X-p.x) < 5 && abs32(e.Y-p.y) < 5 {
		p.n = min(p.n+1, 3) // (as Chrome, which counts to three)
	} else {
		p.n = 1
	}
	p.b, p.x, p.y, p.at = e.Button, e.X, e.Y, at
}

// follow follows a link: in the page for an anchor, here, or (a new
// window, or a scheme the engine doesn't load) by asking the app.
func (z *Zero) follow(link string, newWindow bool) { z.followNav(link, newWindow, false) }

// followNav is follow; quiet: the page has had the navigate event.
func (z *Zero) followNav(link string, newWindow, quiet bool) {
	if z.jsLink(link) || z.pdfDo(link) {
		return
	}
	if h, ok := protocolHandled(z.protoHandlers, link); ok {
		link = h // (a scheme a page handles: to that page)
	}
	asked := link
	link, dir := cutDirective(link)
	u, err := parseLink(link)
	if err != nil {
		return
	}
	if _, saves := z.linkDownload(asked); !(saves && u.Scheme == "data") && z.notForPages(u) {
		return
	}
	if !newWindow && z.leavingNow() {
		return
	}
	kind := "push"
	if !z.pushSame && z.nowAt(asked) {
		kind = "replace" // (the same again)
	}
	if !newWindow && !quiet {
		ev := navEv{kind: kind, url: asked, user: z.activated()}
		if n := z.linkEl; n != nil && z.resolve(linkHref(n)) == asked {
			ev.source = n
		}
		if name, ok := z.linkDownload(asked); ok {
			ev.download = &name
		}
		if z.navFire(ev) != "" {
			return // (cancelled, or the page took it)
		}
	}
	if name, ok := z.linkDownload(link); ok && z.downloadFn != nil {
		z.linkEl = nil
		if !z.noDownloads() {
			z.downloadLink(u, name)
		}
		return
	}
	z.mu.Lock()
	if e, ok := z.hist.Current(); ok && !newWindow {
		if cur, _ := url.Parse(e.URL); cur != nil && sameDoc(cur, u) && strings.Contains(asked, "#") {
			z.keepScroll(e)
			old := e.URL
			how := "push"
			if old == link && e.Directive == dir || z.onFirst() { // (there already: no entry of its own)
				how = "replace"
				z.hist.ReplaceSame(asked)
			} else {
				z.hist.PushSame(asked)
			}
			z.effects = append(z.effects, zp.WebNavigated{URL: link})
			z.mu.Unlock()
			z.goToFragment(u.EscapedFragment(), dir)
			// (a fragment navigation: popstate, and hashchange if it's
			// another fragment, or the first: "#")
			z.sameDocMoved(u, cur.Fragment != u.Fragment || dir != "" || !strings.Contains(old, "#"), old, asked, how)
			return
		}
	}
	if !newWindow && z.host != nil {
		z.mu.Unlock() // (recursiveFrame may log, which locks)
		if z.recursiveFrame(link) {
			return
		}
		z.mu.Lock()
	}
	here := u.Scheme == sourceScheme || u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "file" || u.Scheme == "blob" || blankURL(link) || u.Scheme == "data" && z.host != nil
	if z.followFn != nil && u.Scheme != "blob" && u.Scheme != "data" && !blankURL(link) { // (the engine's own)
		here = z.followFn(link)
	}
	if newWindow || !here {
		z.effects = append(z.effects, zp.WebOpenRequested{URL: asked, NewWindow: newWindow, Background: newWindow && z.behind})
		z.notify()
		z.mu.Unlock()
		return
	}
	z.mu.Unlock()
	if !z.mayLeave(false) {
		return
	}
	z.planFor(asked, kind == "replace")
	z.navigate(u, "", false, z.sentOpts(navOpts{directive: dir, from: z.refURL(), user: z.activated(), policy: z.linkPolicy(link)}))
}

// scrollToID scrolls to the element with an id (or name).
func (z *Zero) scrollToID(id string) {
	if z.cur == nil || z.page == nil {
		return
	}
	if id == "" {
		z.scrollTo(0) // (the top of the document)
		return
	}
	n := fragmentElement(z.cur, id)
	if n == nil {
		if strings.EqualFold(decodeFragment(id), "top") {
			z.scrollTo(0)
		}
		return
	}
	z.scrolling(nil, "", func() { z.intoView(n, atStart) })
}

func (z *Zero) scrollTo(y float32) bool {
	if z.page == nil {
		return false
	}
	y = max(0, min(y, z.page.Height-z.laid.h))
	if y == z.scrollY {
		return false
	}
	z.scrollY = y
	z.scrollGen++
	z.scrolled()
	z.mu.Lock()
	wake := z.wake
	z.mu.Unlock()
	if wake != nil {
		wake() // a frame for it, however it was scrolled
	}
	return true
}

func (z *Zero) doKey(e zp.WebKey) bool {
	z.keysHere()
	if z.inYield() {
		z.afterYield(func() { z.Key(e) })
		return true
	}
	if z.host == nil {
		defer z.tl.span("event", "key", time.Now())
	}
	if z.host == nil && (z.carryKey(e) || z.lockKey(e) || z.fsKey(e)) {
		return true // (Escape leaves fullscreen; it's no activation)
	}
	if e.Pressed && !(e.Mods == zp.ModAlt && (e.Key == zp.KeyLeft || e.Key == zp.KeyRight)) {
		z.userActivated() // (not Back and Forward: they're the browser's)
	}
	var was *dom.Node // (what had the focus as the key went down)
	if handled, ok := z.frameKey(e); ok {
		if handled || !e.Pressed || z.host != nil {
			return handled
		}
		// The browser's keys still work with a frame focused.
		if e.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) == 0 && e.Key != zp.KeyF5 {
			return false
		}
	} else {
		at := z.focusEl
		if !z.keyEvent(e) {
			if e.Pressed && z.keyDown && !z.pickerKey(e) { // (only the keypress was cancelled)
				z.spaceDown(e, at)
			} else if !e.Pressed {
				z.spaceUp(e, false)
			}
			return true // the page took it
		}
		if e.Pressed && z.movedKey(at, e) {
			return true
		}
		was = at
	}
	if !e.Pressed {
		return z.spaceUp(e, true)
	}
	if z.pickerKey(e) || z.editKey(e) {
		return true
	}
	if e.Pasting { // (not in an editing host: the page may still take it)
		if js := z.scriptsOn(); js != nil {
			js.pasted(e)
			return true
		}
	}
	if z.accessKeyPressed(e) {
		return true
	}
	if z.host != nil && (e.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) != 0 || e.Key == zp.KeyF5 || e.Key == zp.KeyF3) {
		return false // the browser's keys are the top page's
	}
	if e.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) == zp.ModCtrl {
		switch e.Key {
		case zp.Key('a'), zp.Key('A'):
			z.SelectAll()
			return true
		case zp.Key('c'), zp.Key('C'):
			if e := z.scriptsOn(); e != nil {
				return z.clipCopy(e, "copy")
			}
			return z.copySelection()
		case zp.Key('f'), zp.Key('F'):
			z.openFind()
			return true
		case zp.Key('r'), zp.Key('R'):
			z.traceNote("reload, from the keyboard")
			z.Reload()
			return true
		case zp.Key('g'), zp.Key('G'):
			if z.finding {
				z.FindNext(false)
				z.form.gen++
				return true
			}
		}
		return false
	}
	// A browser's keys: Alt+Left and Right for Back and Forward, F5 (and
	// Ctrl+R, above) to load the page again.
	if e.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper|zp.ModShift) == zp.ModAlt {
		switch e.Key {
		case zp.KeyLeft:
			z.Back()
			return true
		case zp.KeyRight:
			z.Forward()
			return true
		}
	}
	if e.Key == zp.KeyF5 {
		z.traceNote("reload, from the keyboard")
		z.Reload()
		return true
	}
	if e.Key == zp.KeyF3 && z.finding {
		z.FindNext(e.Mods&zp.ModShift != 0)
		z.form.gen++
		return true
	}
	if e.Mods&(zp.ModCtrl|zp.ModAlt|zp.ModSuper) != 0 {
		return false
	}
	if z.partKey(e) {
		return true
	}
	switch e.Key {
	case zp.KeyTab:
		return z.tab(e.Mods&zp.ModShift != 0)
	case zp.KeyEnter:
		if z.enterOn(was) {
			return true
		}
	case zp.Key(' '):
		if z.spaceDown(e, was) || spaced(z.focusEl) {
			return true
		}
	case zp.KeyLeft, zp.KeyRight, zp.KeyUp, zp.KeyDown:
		if z.radioKey(z.focusEl, e.Key) {
			return true
		}
	case zp.KeyEscape:
		if z.focusEl != nil {
			z.setFocus(nil, false)
			return true
		}
	}
	page := max(40, z.laid.h-40)
	switch e.Key {
	case zp.KeyDown:
		z.keyScroll(0, 40)
	case zp.KeyUp:
		z.keyScroll(0, -40)
	case zp.KeyRight:
		z.keyScroll(40, 0)
	case zp.KeyLeft:
		z.keyScroll(-40, 0)
	case zp.KeyPageDown, zp.Key(' '):
		if e.Mods&zp.ModShift != 0 {
			z.keyScroll(0, -page)
		} else {
			z.keyScroll(0, page)
		}
	case zp.KeyPageUp:
		z.keyScroll(0, -page)
	case zp.KeyHome:
		z.keyScroll(0, -z.scrollEnd())
	case zp.KeyEnd:
		z.keyScroll(0, z.scrollEnd())
	default:
		return false
	}
	return true
}

func (z *Zero) Focus(focused bool) {} // (SetActive says)

// WaitLoaded waits up to d for the page (not its images) to load; it
// reports whether it did.
func (z *Zero) WaitLoaded(d time.Duration) bool {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		z.mu.Lock()
		l := z.loading
		z.mu.Unlock()
		if !l {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

// dataURL decodes a data: URL's bytes.
func dataURL(s string) ([]byte, error) {
	_, b, err := processDataURL(s)
	return b, err
}

// Frames and Painted count the page's paints (for benchmarks: Zero draws
// a frame whenever it paints).
func (z *Zero) Frames() int64  { return z.paints }
func (z *Zero) Painted() int64 { return z.paints }

// PaintTime is how long the page's paints have taken in all.
func (z *Zero) PaintTime() time.Duration { return z.paintTime }

// resolveSrc makes an image's src absolute, against the document's base.
func (d *zeroDoc) resolveSrc(s string) string {
	if d.base == nil {
		return s
	}
	if r, err := d.ref(s); err == nil {
		return r.String()
	}
	return s
}

// ref is s, an address in d's markup, against its base, any query in d's
// encoding.
func (d *zeroDoc) ref(s string) (*url.URL, error) {
	return wurl.RefIn(d.base, s, docEncoding(d.dom))
}

// newLayout is a layout of d's boxes with ts.
// lay lays d out as it's styled now, in a viewport w by h. The page
// before is of no use after.
func (z *Zero) lay(d *zeroDoc, ts *text.System, w, h float32) *layout.Page {
	return z.newLayout(d, ts).Lay(d.dom, d.resolveSrc, z.imageEnv(d), z.shownValue, w, h)
}

func (z *Zero) newLayout(d *zeroDoc, ts *text.System) *layout.Layout {
	if d.memo == nil {
		d.memo = layout.NewMemo()
	}
	l := &layout.Layout{Late: true, Text: ts, Images: z.image, Unsized: z.unsizedImage, Defaulted: z.defaulted, Broken: z.brokenImage, Wants: z.wantsPicture, ShapeImage: z.shapeImage, Quirks: d.dom.Quirks, LineQuirks: d.dom.LimitedQuirks(), Memo: d.memo, FloatDown: z.floatDown}
	if d.dom.ImageWidth = nil; z.widthWanted() {
		d.dom.ImageWidth = z.noteWidth
	}
	if d.fonts != nil {
		l.WebFont = d.fonts.webFont
	}
	l.DateWidth = z.dateWidth
	if z.page != nil && d == z.cur {
		l.Scroll, l.ScrollX, l.ScrollY = z.page.Scroll, z.scrollX, z.scrollY
	}
	l.ImplicitAnchor = func(n *dom.Node) *dom.Node {
		if dom.IsPicker(n) {
			return n.Pseudo.Of
		}
		if e := z.scriptsOn(); e != nil && e.d == d {
			return e.implicitAnchor(n)
		}
		return nil
	}
	return l
}
