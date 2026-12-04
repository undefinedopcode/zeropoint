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
interfaces.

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

## 2. Names only we have

Left:

- members with underscores: `_fire`, `_state` and `_headers` on
  `XMLHttpRequest`, `_buf` on `Response`, `_query` on `URL`,
  `_contents` on `Range`, `_flush` on `MessagePort`;
- Animation's `onfinish`, `oncancel` and `onremove` are its own data
  properties.

## 3. Wrong or broken behaviour

Left:

- **`CSS.supports()` always says false**, even for `display: grid`,
  which we lay out. Sites feature-detect with it and fall back to old
  layouts.
- **`performance.getEntriesByType("navigation")` is empty.** There's
  no navigation timing entry.
- **`performance.now()` resolves to 1µs.** Chrome coarsens it to 100µs
  outside cross-origin isolation, a Spectre defence.
- **Error messages:** `null.x` says "of undefined".
- **`Request` has none of its members** (`url`, `method`, `headers`,
  `text()`, and the rest).
- **`Blob` lacks `size` and `type`** on its prototype.
- **`HTMLInputElement` lacks** `selectionStart`/`End`/`setRangeText`,
  `min`/`max`/`step`, `valueAsNumber`, `labels`, `files` and
  `willValidate`.
- **Elements lack** the `aria*` reflections and many legacy members.
- **JS built-ins** (sobek):
  - the legacy `RegExp.$1`…`$9`, `lastMatch` and the rest (Annex B);
  - resizable `ArrayBuffer`;
  - `Symbol.dispose`;
  - `Atomics`.

## 4. Missing features (real work, each its own card)

- **Canvas 2D**: `getContext("2d")` is null (`docs/canvas-design.md`).
  It brings `CanvasRenderingContext2D`, `Path2D`, `ImageData`,
  `TextMetrics` and `DOMMatrix`.
- **MutationObserver**: present, never reports a change.
- **Streams**: `ReadableStream`, `WritableStream` and
  `TransformStream`. `fetch` bodies and `TextDecoderStream` depend on
  them.
- **WebSocket**.
- **IndexedDB**.
- **Workers**: `Worker` and `SharedWorker`.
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
