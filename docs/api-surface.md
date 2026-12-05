# API surface: zeropoint compared with Chrome

What a page's scripts can reach in zeropoint, compared with Chrome 151
(headless, Linux), on 2026-12-04. The tool is in `web/apisurface/`:

- `index.html` lists every global, every interface's prototype members
  and statics, the members on common objects, and some values. Open it
  in any browser and save the JSON.
- `TestAPISurface` runs the page in zeropoint:
  `ZP_SURFACE=out.json go test -run TestAPISurface ./web`.
- `compare.py chrome.json zeropoint.json > report.md` writes the
  comparison.

The page only reads, and sends nothing. The JSON and reports carry
machine values (time zone, languages, screen), so they stay out of the
repo.

## The numbers

| | Chrome | zeropoint |
|---|---|---|
| Globals | 1234 | 333 |
| Interfaces | 965 | 199 |

Most of the gap is APIs we shouldn't add yet, or ever. See
[Leave alone](#leave-alone).

## 1. How the interfaces are built: done

Fixed on 2026-12-04 (`TestScriptInterfaceShape`, `TestScriptEventFields`,
`TestScriptPlatformInterfaces`). After the fix: 447 globals and 244
interfaces (449 and 249 after sections 2 and 3).

What was wrong (the first report overstated one point: the prototypes
*were* chained; the constructors weren't):

- **Constructors not chained.** `Object.getPrototypeOf(HTMLElement)`
  wasn't `Element`. The same was true for every interface. They're
  chained now, as their prototypes are.
- **No `Symbol.toStringTag`.** `String(navigator)` gave
  `[object Object]`. Every interface the platform adds is tagged now.
  The window lost sobek's own `[object global]`, and the document is
  an `HTMLDocument`.
- **Event fields lived on each event.** Script-made events had no
  `clientX`, `key` and the like. Every kind's fields are now accessors
  on its interface: from what the engine gave, from the dictionary,
  else the defaults. `isTrusted` is the event's own.
  - Kinds added: `WheelEvent` constants, `DragEvent`,
    `CompositionEvent`, `TouchEvent`, `AnimationEvent`,
    `TransitionEvent`, `PageTransitionEvent`, `PromiseRejectionEvent`,
    `StorageEvent`, `BeforeUnloadEvent`, `CloseEvent`,
    `ClipboardEvent`, `ToggleEvent`, `FormDataEvent`,
    `MediaQueryListEvent`.
  - `MessageEvent` moved from the prelude into the same table.
  - The legacy `init*Event` methods are back.
- **Core interface objects were missing.** Now:
  - `Window`, `Navigator` (with empty `PluginArray`/`MimeTypeArray`
    and `pdfViewerEnabled: false`), `NavigatorUAData`, `Screen`,
    `History`, `Performance`, `Location` (its members its own, as
    they're unforgeable), `DOMImplementation`;
  - `Storage`, with methods on its prototype and items as its own
    properties;
  - `NodeList`, `HTMLCollection` (named items too),
    `HTMLFormControlsCollection`, `HTMLOptionsCollection`,
    `RadioNodeList`. Lists are no longer Arrays;
  - `NamedNodeMap` and `Attr`, with one `Attr` per attribute;
  - `DOMRect`/`DOMRectReadOnly`/`DOMRectList`, `AbstractRange`/
    `StaticRange`;
  - `Selection`, the script's ranges, with the user's text as before;
  - `MediaQueryList`, whose `addListener`, `onchange` and events now
    work;
  - `ValidityState` (`valueMissing` only, so far), and prototypes for
    `CSSStyleDeclaration` and `DOMStringMap`.
- **Constants were missing.** Added: all of `Node`'s,
  `Event`'s phases on the constructor, `KeyboardEvent` and
  `WheelEvent`'s, and `DOMException`'s 25 codes. `DOMException` now
  has `name`, `message` and `code` on its prototype and a stack of its
  own.
- **Window members were data properties.** They're getters now. The
  [Replaceable] ones take a script's value; `window.location = url`
  navigates.
- **Hidden internals.** sobek has private symbols, and the node, event,
  list, attribute and media tags are private. They aren't among an
  object's keys.
- **Handlers.** `on*` properties are on `HTMLElement`, `SVGElement`,
  `Document` and `Window` (GlobalEventHandlers, the full list), not on
  `EventTarget`. So `XMLHttpRequest` (via a new
  `XMLHttpRequestEventTarget`) and `AbortSignal` have their own, and
  there's no `ontouchstart` on desktop.
- **Also fixed along the way:**
  - `GoError` is no longer global;
  - `document.getSelection()` returned the function, not a selection;
  - `screenX`/`screenY` exist (0: the window's place isn't known);
  - timers due at the same time run in the order they were set. They
    raced before, and a media test was flaky because of it.

Not done here: `StyleSheetList` and `CSSRuleList` are still arrays.

## 2. Names only we have: done

Fixed on 2026-12-04 (`TestScriptPlatformGaps`):

- The prelude's own state (`_fire`, `_state`, `_headers`, `_buf`,
  `_query`, `_contents` and 36 more) is in private symbols.
- The fields of `XMLHttpRequest`, `Request`, `Response`, `URL`, `Blob`,
  `File`, `Range` and the performance entries are accessors on their
  prototypes, over a private slot, not their own properties. No
  platform object has keys of its own now.
- Prototypes given as object literals (`Response`, `URL`, `Headers`,
  `FormData`, `XMLHttpRequest`) have their `constructor` back.
- Every interface the engine made in Go had `.name` "constructor", and
  printed as `function constructor()`. It has its own name now. Its
  `prototype` is fixed and its global isn't enumerable, so
  `Object.keys(window)` lists no interfaces.
- `DOMException` no longer inherits `Error` as a constructor (only its
  prototype does). `DOMParser`'s method is on its prototype.
- `Range`'s boundary points are on `AbstractRange`.

Left: Animation's `onfinish`, `oncancel` and `onremove` are its own
data properties.

## 3. Wrong or broken behaviour

Fixed on 2026-12-04:

- **`CSS.supports()`** answers as `@supports` does, from what the
  styler accepts: both forms, and `selector()`.
- **Navigation Timing.** There's a `PerformanceNavigationTiming` entry
  with the response's times, the load milestones, the size and the
  navigation type (navigate, reload or back_forward). The legacy
  `performance.timing` and `performance.navigation` read the same
  times. `timeOrigin` is now the navigation's start, as in browsers,
  not when scripts began. DNS and connection times aren't known
  separately, so they're the fetch's start, as a reused connection
  reports.
- **`performance.now()`** and event timestamps are coarsened to
  100µs.
- **`null.x`** says "of null".
- **`Request`** has its body methods, `bodyUsed`, `body`, `signal`
  (always one), `keepalive`, `integrity`, `referrerPolicy`,
  `destination`, `duplex` and the rest. A GET with a body throws.
  `Blob` and `Response` have `bytes()`, and there's `URL.parse`.
- **`HTMLInputElement` and `HTMLTextAreaElement`:**
  - selection: `selectionStart`, `selectionEnd` and
    `selectionDirection`, `setSelectionRange`, `select`, and
    `setRangeText` with its four modes. It's the script's selection: a
    value set puts the caret at its end; the user's caret in the
    toolkit's field isn't read back yet;
  - `valueAsNumber`, `valueAsDate`, `stepUp` and `stepDown`, for
    number, range and the date and time types;
  - `labels`, `list`, `files` (an empty `FileList`: a page can't be
    given files yet), `indeterminate`, `textLength`;
  - `min`, `max`, `step`, `accept`, `dirName`, the `form*`
    overrides;
  - `willValidate`, `validationMessage`, and `checkValidity` that
    fires `invalid`. Validity knows only `valueMissing` (now for check
    boxes and radio groups too).

Left:

- **Elements lack** the `aria*` reflections and many legacy members.
  Many members are on `HTMLElement` where browsers have them on one
  element's interface (`"alt" in div` is true).
- `Node.lookupNamespaceURI`, `lookupPrefix`, `isDefaultNamespace`.
- **JS built-ins** (sobek):
  - the legacy `RegExp.$1`…`$9`, `lastMatch` and the rest (Annex B);
  - resizable `ArrayBuffer`;
  - `Symbol.dispose`;
  - `Atomics`.
- V8's messages differ from sobek's ("Cannot read properties of null
  (reading 'x')"). That's the engine's own wording, left as it is.

## 4. Missing features (real work, each its own card)

- **Canvas 2D**: built (`docs/canvas-design.md`), with shadows, blend
  modes, filters and `createImageBitmap`; not `OffscreenCanvas`. WebGL
  is still null.
- **MutationObserver**: built (`web/zscriptmut.go`): childList,
  attributes and characterData records with old values, filters and
  subtrees, delivered at a microtask. One script call's changes to one
  parent merge into one record, as browsers' do. Changes the HTML parser
  makes while loading aren't recorded.
- **Streams**: built (in the prelude): `ReadableStream` (byte streams
  and BYOB readers too), `WritableStream`, `TransformStream`, the text
  codecs' streams, and `fetch` bodies that stream as they arrive.
- **WebSocket**.
- **IndexedDB**.
- **Workers**: dedicated workers built (`web/zscriptworker.go`): each a
  runtime of its own on a goroutine of its own, classic or module, from
  same-origin, `blob:` or `data:` URLs, with `importScripts`, messages
  (ports and buffers transferred), errors, `close` and `terminate`.
  Messages cross threads serialized (sobek's `StructuredSerialize`).
  `blob:` URLs are real (`web/zblob.go`). Not yet: `SharedWorker`,
  service workers, and Blobs holding binary data whole (a Blob keeps
  text, so bytes that aren't UTF-8 don't survive it).
- **DataTransfer** and the clipboard and drag events firing (paste,
  drag and drop), and `unhandledrejection` firing. Their interfaces
  are there now.

## Leave alone

These aren't gaps a browser like ours should fill, or not yet:

- **WebGL and WebGPU.** Chrome without a GPU has neither. A fake would
  be mimicry.
- **Hardware:** USB, HID, Serial, Bluetooth, MIDI, XR, sensors and
  gamepads.
- **Payments, credentials, the ad auction and topics APIs, and
  `window.chrome`.** These are Chrome's own.
- **Media playback, WebRTC and speech.** `canPlayType` saying `""` is
  honest while we can't play them.
- **V8 specifics:** `Error.captureStackTrace` and the stack trace
  format. Firefox differs here too.

## Values that differ for honest reasons

- The user agent and client hints name zeropoint.
- Headless Chrome reports an 800×600 screen and no pointer. Compare
  with a desktop Chrome for those.
