# Iframes in the web engine

Status: design. Today an `<iframe>` is laid out as an empty 300×150
replaced box (`web/internal/layout/box.go`, with canvas, embed and
object) and nothing loads in it.

## Why

| Page | Uses | What happens today |
|---|---|---|
| Google's "unusual traffic" page, any site with reCAPTCHA or hCaptcha | a cross-origin frame for the checkbox, another for the challenge | an empty box; the check can't be passed |
| Video embeds (YouTube, Vimeo), maps embeds, social embeds | cross-origin frames | empty boxes |
| Payment forms (Stripe Elements, PayPal, Braintree) | a cross-origin frame per card field | the card fields are missing |
| Sign-in with Google/Microsoft, OAuth popovers | cross-origin frames talking to the page by `postMessage` | sign-in never completes |
| Rich-text editors (TinyMCE, older CKEditor), print helpers, some ad and analytics code | a same-origin `about:blank` or `srcdoc` frame the page writes into | an empty box, or a script error that stops the page |

Cross-origin frames that talk by `postMessage` are most of the value,
and they're what reCAPTCHA needs. Same-origin frames that the parent's
script reaches into are the second half.

## Goals and non-goals

Goals:
- Frames load, lay out, paint, scroll and take input like the top page.
- Each frame has its own document, script environment and origin.
  Cross-origin frames are isolated: they can only message each other.
- The window graph browsers have: `window.parent`, `top`, `frames`,
  `frames[i]`, `frames["name"]`, `iframe.contentWindow`, `window.length`,
  `frameElement` (same-origin only), and `postMessage` between any two of
  them, with `origin` and `source` right.
- Same-origin parents can reach into a frame's document
  (`iframe.contentDocument`), including the `about:blank` document an
  iframe has as soon as it's inserted.
- `srcdoc`, `about:blank`, `sandbox` (scripts and same-origin), `name`,
  `loading=lazy`, and the iframe element's `load` event.

Non-goals, at least at first:
- A same-origin parent reading or calling the frame's JavaScript globals
  (`iframe.contentWindow.someFunction()`). See "Same-origin script
  access" below for why, and the later option.
- Joint session history: a frame's navigations don't add Back entries
  to the top page.
- `<frameset>`, `<object>` and `<embed>` showing documents, `window.open`
  popups, `allow=` feature policy beyond ignoring it, `credentialless`,
  fenced frames, site isolation in separate processes.

## The shape: a child engine per frame

Each frame is a child `Zero` engine. The top-level `Zero` already owns
everything a browsing context needs: a document (`zeroDoc`), its
styles, images, fonts, form fields, focus, scroll, motion and a
`scriptEnv` with its own sobek runtime. A frame needs all of that, so a
frame reuses it rather than splitting `Zero` into "page" and "frame"
halves.

```
Zero (top)                       the WebView's content
 ├─ cur zeroDoc, scriptEnv A     runtime A
 └─ frames map[*dom.Node]*frame  one per <iframe> element
      └─ frame{el, child *Zero}  child: its own zeroDoc, scriptEnv B (runtime B)
           └─ frames ...         nested frames, the same again
```

A child is made with `ZeroOptions{Frame: &frameHost{...}}`. Its frame
host is how it reaches its parent: wake the view, give its origin and
name, deliver messages, ask for the focus. The parts of `Zero` that
only the top level uses (History's Back and Forward, the find bar,
reader view, the status bubble, the context menu) stay off in a child.

Why not one runtime for everything: sobek has one global object per
runtime, and every frame needs its own `window`. Separate runtimes give
cross-origin isolation for free: there's no way for one frame's script
to hold another runtime's objects.

### Loading

- An iframe gets its child when it's connected to a document. The child
  starts with an `about:blank` document, at once, so a parent script that
  inserts an iframe and writes into it on the next line works.
- Then `srcdoc` if present, else `src` resolved against the parent's base,
  loads in the child through the same `Fetcher`. Cookies come from the
  same jar. The child's requests carry the frame's own URL as their
  referrer and `Sec-Fetch-Dest: iframe`.
- Setting `src` again, or the frame navigating itself (links, forms,
  `location`), navigates the child, not the top page. `target=_top` and
  `_parent` go to those engines.
- The iframe element's `load` event fires in the parent when the child's
  document has loaded.
- An iframe removed from its document closes its child (scripts, timers,
  network), and its descendants.
- Limits: frames nest at most 10 deep. A frame isn't loaded if its URL is
  already loaded by an ancestor frame (a loop). `loading=lazy` waits until
  the frame is near the view.

### Layout and painting

- Layout keeps the iframe as a replaced box: 300×150 by default, or as
  styled. The child is laid out at the box's content size, as its
  viewport. The child's content never changes the parent's layout.
- `layout.Page.Paint` gets a frame hook next to `Images`
  (`web/internal/layout/decor.go`): for an iframe box it calls
  `Frames.PaintFrame(n, painter, rect)`. The engine paints the child
  there.
- The toolkit's `Painter` gains `Within(x, y, w, h, f)`: a painter whose
  origin is moved to (x, y) and clipped to w×h (`Painter` already keeps
  an origin, `ox`/`oy`, and has `Clip`). The child's `Paint` runs inside
  it unchanged, scroll bar included.
- A frame that's off-screen or `display:none` loads and runs but isn't
  painted. The child's animations wake the top view through the frame
  host.

### Input

- Pointer: when the parent's hit test lands on an iframe's box, the
  event goes to the child, in the child's coordinates, and nothing in the
  parent hears it (as browsers do). Leaving the box sends the child a
  leave. A press in a frame keeps the pointer there until release.
- Wheel: to the child first; what it doesn't scroll goes on to the
  parent.
- Focus and keys: a click in a frame gives the frame the focus. Keys go
  to the focused frame's engine, which runs its own keydown and default
  actions. Tab out of the last focusable in a frame moves to the parent's
  next. `focus`/`blur` events fire on the window that gains or loses it.
- Form controls: a child's fields are toolkit controls like the top
  page's. The child's `WebControls` are offered through the parent, with
  their IDs prefixed by the frame's and their places offset by the
  frame's box. This is needed for payment fields and the reCAPTCHA
  audio challenge.

### Windows, and messages between them

Each runtime gets a `WindowProxy`-like object for every other frame it
can name: `parent`, `top`, `frames[i]`, `contentWindow`. For a
cross-origin window it allows only what the HTML spec does: `postMessage`,
`location` (set, and `replace`), `closed`, `close`, `focus`, `blur`,
`frames`, `length`, `top`, `opener`, `parent`, `self`, `window`. A
same-origin window additionally gives `document` (see the next section).
These proxies are the same object each time, so `e.source === frame` and
`===` checks work.

`postMessage(data, targetOrigin, transfer)`:
- It checks `targetOrigin` ("*", "/", or an origin) against the target's
  current origin. A mismatch drops the message silently, as browsers do.
- The data is copied across runtimes. Structured clone today
  (`web/internal/sobek/zeropoint_clone.go`) copies within one runtime.
  It gets split into serialize (to a Go value tree: primitives, dates,
  regexps, buffers, maps, sets, errors, arrays, objects, with cycles kept)
  and deserialize (in the target runtime). `structuredClone` and
  `history.state` then use the same pair.
- A `MessageEvent` is queued as a task in the target with `origin` (the
  sender's origin), `source` (the target runtime's proxy for the sender)
  and `ports`.
- Transferred `MessagePort`s connect across runtimes: each side's port
  posts to the other's queue. `ArrayBuffer` transfer copies and detaches
  the source.

### Same-origin documents

A same-origin parent's `iframe.contentDocument` (and the frame proxy's
`document`) returns the child's document. It's wrapped in the parent's
runtime with the parent's DOM prototypes. That works because the DOM is
Go (`dom.Node`), and the JavaScript objects are only per-runtime wrappers
(`e.wrap`). The parent can read, change, `document.write` and
`appendChild` into it. The child engine sees the changes as it sees its
own scripts' changes, and restyles and lays out.

Event listeners are the catch: each `scriptEnv` keeps its own
listeners. A parent's listener on a node in the child's document has to
hear events the child fires. Dispatch on a node in a frame's document
therefore runs the listeners of every runtime that added one to that
node, in the order they were added. It does this by a per-document
registry of listening runtimes, consulted by `fire`.

Nodes that move between documents (`adoptNode`, `importNode`,
`appendChild` of a node from the other document) change owner. Their
wrappers in each runtime stay valid.

### Same-origin script access (later)

`iframe.contentWindow.foo` reaching the child's JavaScript globals
needs a value proxy across runtimes. That would be a Proxy whose
traps call into the other runtime, wrapping results again, with
functions that run in their own runtime. It's possible with sobek's
`Proxy` and is self-contained, but it's a large job of its own. Few of
the sites in "Why" need it: editors use the document, not the frame's
globals. Leave it out until a real page needs it, and fail clearly:
same-origin `contentWindow` property reads that aren't on the window
proxy's list give `undefined`, and the trace says so.

### Origins, sandbox, security

- The frame's origin is its URL's. `about:blank` and `srcdoc` frames
  inherit the parent's origin. `sandbox` without `allow-same-origin`
  gives an opaque origin. `sandbox` without `allow-scripts` runs no
  scripts. Other sandbox flags (forms, popups, top navigation) are
  honoured where the engine has the feature.
- A page that forbids being framed isn't shown in a frame: a response
  with `X-Frame-Options: DENY`, or `SAMEORIGIN` from another origin than
  the top page, or a CSP `frame-ancestors` its ancestors don't match. The
  frame shows an empty document instead, and the trace says why.
- Cross-origin frames can't reach each other's documents (no proxy gives
  one), and `document.domain` setting is ignored.
- A frame can navigate `top` only with user activation or
  `allow-top-navigation`.
- Cookies: one jar, as now. Third-party cookies are sent, as Chrome
  does today. reCAPTCHA and sign-in frames rely on that.
- Resource limits: each child counts against the page's script time
  limit (`guardFor`), and the number of live frames per page is capped
  (64). Later frames stay empty, and the trace says why.

### Tracing and devtools

Every trace and console line from a frame says which frame it came
from, as `[frame https://host/path]` after the level. Snapshots include
a same-origin frame's document inline, and a cross-origin frame as its
URL. The devtools card (ecb6b52f) lists frames and chooses which one the
console evaluates in.

## Phases

1. **Frames that show.** Child engines with `about:blank`, `srcdoc` and
   `src`. Layout as the viewport, `Painter.Within`, pointer, wheel, focus
   and keys into the frame. The `load` event, removal, limits, and frame
   tagging in traces. Scripts run in frames, each in its own runtime
   (`window.parent` and `top` are still the frame's own window).
   Done: zeropoint `web/zeroframe.go`.
   Test: local test servers on two ports (two origins). A page with a
   cross-origin frame that draws, scrolls, takes clicks and keys, and
   runs a script.
2. **Messages.** Window proxies (`parent`, `top`, `frames`), clone across runtimes, `postMessage` with origin checks,
   `MessageEvent` origin and source, ports across runtimes, `frames["name"]`,
   `contentWindow`, navigation targets (`_parent`, `_top`, named frames).
   Form controls in frames.
   Done: zeropoint `web/zscriptframe.go` (window handles, proxies,
   messages), `web/zeroframeok.go` (X-Frame-Options, `frame-ancestors`),
   frame controls in `web/zeroframe.go`, and sobek's `StructuredCloneTo`.
   Since: MessagePorts are the engine's (`web/zscriptports.go`) and go
   between windows in transfer lists, with the messages waiting at them;
   ArrayBuffers in transfer lists are detached; Blobs and Files go to
   other windows; BroadcastChannel reaches every window of its origin;
   ports hear `close`. Messages now go as packets (`pack`, `unpack`):
   serialized in the sender's runtime and made in the receiver's, as a
   task there, so they can cross to a worker's thread too.
   Not yet: a frame's own context menu.
   Test: a page and two cross-origin frames passing messages through the
   parent, as reCAPTCHA's anchor and challenge frames do
   (`TestFrameSiblings`). Then, by hand, Google's sorry page in PJ.
3. **Same-origin documents.** `contentDocument`, the `about:blank` document
   at insertion, `document.write` into it, listeners across runtimes,
   adopting nodes. `sandbox` flags.
   Test: TinyMCE's demo, and unit tests for each part.
   Done (`web/zscriptsame.go`, `TestFrameSameOrigin`): a frame is made
   as a script reaches its iframe, with its `about:blank` document at
   once; `contentDocument`, a frame proxy's `document` and
   `frameElement`, the window's `frameElement`, for the same origin only
   (a SecurityError or null otherwise); `document.open/write/close` into
   a frame's document, whose scripts run in the frame; a document's
   members, node geometry, `focus` and `click` follow the node's own
   window; nodes move between documents (`adoptNode`, `importNode`,
   appending); listeners and `on<type>` handlers of any window at a
   node run when the node's window dispatches. A `sandbox` without
   `allow-same-origin` gives an opaque origin. The iframe's `load` comes
   after its window's. Since (`web/zscriptrealm.go`,
   `TestSameOriginWindowObjects`): a same-origin window's own globals
   and objects through its window proxy (`frame.contentWindow.JSON`,
   its functions called, its variables set), each object of another
   runtime a Proxy here whose traps act in its own runtime, values
   carried across each way, identity kept, the origin checked on each
   access. Not yet: MutationObservers and custom elements across
   windows, and the TinyMCE demo by hand.
4. **Later.** Same-origin script access, `loading=lazy` tuning,
   devtools frame picker.

Phases 1 and 2 are what reCAPTCHA needs. Phase 2 ends with the user
trying the CAPTCHA in PJ.

## Risks

- **Memory and start-up per frame.** Each runtime runs the prelude
  (`web/zscript_prelude.js`). Pages with dozens of ad frames multiply
  that. The cap, lazy loading, and not painting hidden frames limit it.
  Measure prelude time and size in phase 1. If it hurts, snapshot the
  prelude's compiled program once and share it between runtimes.
- **Two engines' locks.** A child's `mu` is never held while calling
  into the parent, and the parent never calls into a child under its own
  `mu`. Messages are queued tasks, never direct calls.
- **Toolkit controls in frames.** The WebControls interface assumes one
  page. Prefixing IDs and offsetting places keeps the toolkit unchanged.
  Clipping a control to its frame may need a toolkit change.
