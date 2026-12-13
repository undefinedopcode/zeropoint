# Realms: same-origin windows in one runtime

Status: proposed (2026-12-13). New JS engine only; sobek keeps today's
model.

## The problem

Each window (the page, each frame) has its own `js.Runtime`. A
same-origin window's document is reached as Go `dom.Node`s, and each
runtime wraps those nodes with **its own** prototypes (`e.wrap`,
`carry` in `web/zscriptrealm.go`). Its other objects (`contentWindow.JSON`,
its functions) cross as Proxies whose traps act in the other runtime.

Browsers do it differently. A node's JavaScript object belongs to one
realm: the realm of its node document's window when it was made. Every
window that reaches the node gets that same object. A method runs in
its own function's realm, so what it creates and throws (a
`DOMException`, a `NodeList`, an `Event`) is that realm's. So:

```js
const d = frame.contentDocument;
Object.getPrototypeOf(d.body) === frame.contentWindow.HTMLBodyElement.prototype // true in browsers, false here
try { d.querySelector("") } catch (e) { e.constructor === frame.contentWindow.DOMException } // likewise
d.body instanceof HTMLElement // false in browsers (another realm's), true here
```

web-platform-tests check this everywhere they use a frame's document.

- 407 subtests fail with "threw an exception from the wrong global".
  240 of them are in `dom/nodes/ParentNode-querySelector-All.html`, 120
  in `Element-matches` and `webkitMatchesSelector`, and 46 in `url/failure.html`.
- About 530 failing subtests have realm-flavoured messages (prototype,
  constructor, instanceof, realm). They're in tests that use frames,
  across dom, cssom, custom-elements registries, domparsing and url.
- Pages see it in `instanceof` and `constructor` checks on frame
  content. Every access to a frame's *globals* goes through a Proxy
  trap with a time-limit timer (`across`). A frame's *nodes* never did,
  since they were wrapped locally, so editors that work on a frame's
  document don't get faster. That was measured in phase 4: about 90 ms,
  before and after, for 20,000 node edits from the parent.

## Options

**A. Nodes cross as Proxies too.** In `carry`, a node becomes a Proxy of
its owning runtime's wrapper instead of a local wrapper. This is small
to write, but it's the wrong direction:

- Every property access on another window's node costs a trap, a
  Reflect call in the other runtime, and a `guardErr` timer. Editors
  that work in a frame's document would get much slower.
- Brand checks break. A node, Event or Blob passed into the other
  window's methods arrives as a Proxy. Every `nodeOf`, `eventOf` and
  prelude `$$slot` check would have to see through it, and the prelude's
  `x instanceof Blob` checks never would.
- Each runtime still has its own microtask queue. The spec has one per
  agent, so promise ordering between frames still differs from
  browsers.
- It keeps and extends the layer that option B would delete.

**B. One runtime per agent, a realm per window (proposed).** This is
what browsers do (V8: one isolate, a context per window). Same-origin
windows of a page share one runtime, and each window is a realm in it:
its own global object, intrinsics, prelude and DOM prototypes. Objects
are shared directly, with no proxies. Identity, `instanceof`, constructors
and the realm of thrown errors all come out right by construction.

The engine already has most of this: `interp/realm.go` (`NewRealm`,
`WithRealm`, `functionRealm`, `callIn` and `constructIn`, used by
test262's `$262.createRealm`). Compiled code is tagged with its realm.
Native functions are tagged with the realm that was current when they
were made (`runtime.go`, `fnAlt.realm`). Calling a function of another
realm makes its realm current until it returns. The DOM's methods are
Go closures over their window's `scriptEnv`. So once a window is a realm,
`e.domErr` builds that window's `DOMException`, as it should, with no
further change.

## Design (B)

### Agents

An **agent** is a `js.Runtime` and the windows (realms) in it.

- **Joining an agent.** When a window's `scriptEnv` is made, it joins the
  agent of a live, same-origin window of the same page (the top `Zero`
  and its frames, by `docOrigin`). If there is none, it starts a new
  agent. A cross-origin or sandboxed (opaque) window always gets its
  own agent, so isolation between origins is as it is today: messages
  only.
- **Leaving it.** A navigation makes a new document and `scriptEnv`, so
  the new document picks its agent afresh. A frame that navigates from
  cross-origin to same-origin joins the parent's agent.
- **Granularity.** The spec groups windows by *site* (a similar-origin
  window agent). We group by origin. Without `document.domain`, nothing
  can tell the difference.
- **Workers** keep their own runtimes.

### `js` API: a runtime per realm

`js.Runtime` gets a realm field. `(*Runtime).NewRealm() *Runtime` returns
a view that shares the `interp.Runtime` and these with the base:

- the `dynamic` and `indexed` classes;
- the atom table, shapes and symbol registry;
- the job queue.

Every view method enters its realm for the call: `switchRealm` there and
back, which is free when the realm is already current. The web layer's
`e.vm` becomes the window's view. Its many `e.vm.X` call sites stay as
they are.

`runtimeOf(o)` (for `o.Runtime()`) stays the base runtime. Those calls
run in the current realm, which is the realm of the native that is
running.

### The runtime-wide hooks

Each window sets seven hooks today, and with one shared runtime the
last window to set them would win:

| Hook | What it needs in a shared runtime |
|---|---|
| `SetYield` | One per agent: it yields the UI thread, which is the same thread for every window. |
| `SetThrowHook` | Dispatch to the current realm's window (devtools "pause on exceptions" and error stacks). |
| `SetRejectionTracker` | Dispatch to the promise's realm's window: that window's `unhandledrejection`. The engine needs `RealmOf(obj)`, from the object's prototype chain to a realm's intrinsic `Promise.prototype`, or a realm id kept on promises. |
| `SetModuleResolver` / `SetDynamicImporter` / `SetImportMeta` | Dispatch on the realm of the module or script doing the import. `Module` already has `realm`; scripts' functions have `code.Realm`. |
| `SetFinalizationScheduler` | One per agent. It queues a task, which can run on any of the agent's windows. |

The mechanism is a hook per agent that looks up `realm id → scriptEnv`
and calls that window's handler. The `scriptEnv` keeps its handlers as
they are, only registered differently.

### Wrappers: one object per node, per agent

- `e.wrappers` moves from the window to the agent: `map[*dom.Node]*js.Object`.
- `e.wrap(n)` returns the agent's wrapper if there is one. Otherwise it
  makes one in the realm of **n's node document's window** (`docOwner`,
  when that window is in this agent), or else in `e`'s own realm.
- A node keeps its wrapper for life. Adopting it into another document
  doesn't change its prototype, which is what Blink does.
- Documents that no window shows (`DOMParser`, `createHTMLDocument`,
  `XMLHttpRequest` responses) are recorded with the window that made
  them, at creation. `docOwner` falls back to that record. Their nodes
  belong to the realm that made them, as the spec says.
- The per-window proto tables (`e.protos`) stay per realm. That's what
  makes a frame's nodes come out with the frame's prototypes.

### What goes away (new engine)

- **Same-origin Proxies.** `zscriptrealm.go`'s Proxies, `carry` and
  `across` aren't needed between same-origin windows. Those windows are
  now always in the same agent. `frame.contentWindow.JSON` is the
  frame's own `JSON`. The prelude's WindowProxy still checks the origin
  on each access, because a navigated frame's proxy must stop reaching
  it. For a same-agent window, it gives back the window's global, or
  its properties, directly.
- **The guest-listener registry** (`zscriptsame.go`). Phase 3 added it
  because a parent's listener on a frame's node lived in another
  runtime. Now `addEventListener` is the node's realm's method, the
  listener is stored with that realm's window, and calling it switches
  to the listener's realm.
- **Per-window job draining.** The agent's microtask checkpoint drains
  one shared queue, as the spec's single event loop per agent does.

**Windows themselves** are the exception (phase 6). A window can be
navigated, and a page that keeps `iframe.contentWindow` must reach the
frame's *new* window through it: a browser's WindowProxy. So a frame
(or a sibling) is reached through the prelude's per-frame proxy, which
asks for the frame's current window on each access and is cached per
frame, so it stays one object. Its properties are the window's own (its
`postMessage`, its `location`, so their errors are its realm's); only
`window`, `self`, `frames`, `parent`, `top` and indexed frames are the
proxy's. A window's ancestors can't navigate while it lives, so
`parent` and `top` are the ancestors' globals themselves, and
`parent === window` holds. `carry` still turns a window, or one
window's proxy for another, into the receiver's own view of it.

`zscriptrealm.go` stays for sobek, which keeps a runtime per window.
Realm tests are tagged `!sobek`.

### Things that need care

- **Closed windows.** A removed frame's objects stay reachable from the
  parent, and browsers let a page keep using a detached document. Its
  natives still run, as closures over a `scriptEnv` marked `closed`.
  Every path that reaches into `e.z` or `e.d` must tolerate a closed
  window: act on the DOM, and skip layout, navigation and timers.
  Today, `across` turns this into "The window's document has gone.",
  which browsers don't do.
- **Realms that are never freed.** A realm's intrinsics and prelude
  live as long as anything refers to them. When a window closes, its
  realm is retired once no script runs (`RetireRealm`). The table then
  holds it only weakly. Its compiled code, natives, modules and `js`
  view hold it strongly, so code of the realm that's still reachable
  keeps working, and nothing else keeps it. Once it has been collected,
  its id is reused. A node's object is kept on the node
  (`dom.Node.Script`) instead of in a per-agent map, so it lives exactly
  as long as the node. Measured: reloading a same-origin frame cost
  about 9 MB a reload before, and about 12 KB after.
- **Time limits.** `guardErr` interrupts the runtime, which is now
  shared. All of an agent's code runs on one stack, so the outermost
  guard stopping whatever is running is right. A guard's interrupt must
  still not land on a window that isn't running.
- **Time per call.** Switching realms copies `realmState`, a few hundred
  bytes, when the realm changes. That happens on cross-window calls
  only, so it is far cheaper than a Proxy trap.
- **Location.** A frame's `location` (`frame.contentWindow.location = x`)
  is set through the frame's own `Location`. It must throw that realm's
  `SyntaxError` for a URL that doesn't parse. Today the parent
  navigates anything. `wurl` makes the check easy.

## Phases

1. **Realm views in `js`.** Add `NewRealm` views, realm entry per method,
   and `RealmOf(obj)`. Tests:
   - two realms: a native throws its own realm's errors;
   - objects keep identity across realms;
   - `instanceof` is false across realms;
   - the job queue is shared.

   test262 still passes (createRealm moves onto the views).
2. **Agents.** Joining or starting an agent per `scriptEnv`, the prelude
   run in each realm, hooks dispatched by realm, one microtask
   checkpoint. Same-origin frames now share a runtime, and nothing else
   should change yet. Tests: `TestFrameSameOrigin` and
   `TestSameOriginWindowObjects` pass unchanged; the suite on both
   engines.
3. **Wrappers per agent.** Move the wrapper map to the agent, make
   wrappers in the node document's realm, and record the creator of
   windowless documents. Tests:
   - `Object.getPrototypeOf(frameDoc.body) === frame.contentWindow.HTMLBodyElement.prototype`;
   - a frame method's error `.constructor` is the frame's `DOMException`;
   - a parent's listener on a frame node gets the frame's `Event`;
   - an adopted node keeps its prototype.

   Then rerun WPT dom, url, cssom and custom-elements against the baseline.
4. **Same-origin Proxies bypassed within an engine** (`carry` passes
   values as they are). Location's `href` setter, `assign` and
   `replace` throw their own realm's SyntaxError. The Proxy layer stays
   for same-origin windows of *other* pages (a `window.open` popup and
   its opener), which are other engines. The guest-listener registry
   stays for a node whose object was made before it moved into another
   window's document. Editor workload: unchanged (see above).
5. **Retiring realms** (done; see "Realms that are never freed").
   Tests: `TestRealmRetire` (collected, id reused, a held function keeps
   its realm and id) and `TestFrameReloadRetiresRealms`.

Phases 1–3 fix the wrong-global failures. Phase 4 is the speed-up and
the cleanup. Phase 5 is needed before this is safe on long-lived pages.

## Not covered

- `document.domain`: windows still group by exact origin.
- Sobek keeps a runtime per window and today's behaviour.
- Cross-origin windows keep separate runtimes, and messages, as now.
