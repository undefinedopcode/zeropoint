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

## 1. How the interfaces are built (the largest finding)

These differ from every browser in ways any script can see. They also
break real code that patches or inspects prototypes.

- **No inheritance between interfaces.**
  - `HTMLDivElement`, `HTMLElement`, `Element`, `Node` and
    `EventTarget` aren't chained. Each says it extends nothing.
  - Neither are `Event` → `UIEvent` → `MouseEvent` → `PointerEvent`,
    `CustomEvent`, `CharacterData` → `Text`, or `DocumentFragment` →
    `ShadowRoot`.
  - In Chrome, `Object.getPrototypeOf(HTMLElement) === Element`.
- **Members live on the instance, not the prototype.**
  - An event's `type`, `bubbles` and `timeStamp`, and the
    `IntersectionObserver` and `MutationObserver` methods, aren't on
    their prototypes.
  - So `Event.prototype` lacks `type`, and `"observe" in
    MutationObserver.prototype` is false.
- **No `Symbol.toStringTag` on any interface.**
  `Object.prototype.toString.call(navigator)` gives `[object Object]`,
  not `[object Navigator]`. This is the oldest check there is.
- **Core interface objects missing** while their instances exist:
  - `Window`, `Navigator`, `Location`, `History`, `Screen`,
    `Performance`, `Storage`;
  - `NodeList`, `HTMLCollection`, `NamedNodeMap`, `Attr`, `DOMRect`,
    `DOMRectReadOnly`, `DOMStringMap`;
  - `Selection`, `MediaQueryList`, `CSSStyleDeclaration`,
    `StyleSheetList`, `CSSRuleList`, `ValidityState`,
    `DOMImplementation`.
  - So `x instanceof NodeList` throws a ReferenceError.
- **Constants missing:**
  - `Node.DOCUMENT_POSITION_*` and three node types;
  - `Event.NONE`/`CAPTURING_PHASE`/`AT_TARGET`/`BUBBLING_PHASE`;
  - `KeyboardEvent.DOM_KEY_LOCATION_*`;
  - `DOMException`'s 25 legacy codes, and `code` itself.
- **Window's members are data properties, not accessors.** In Chrome,
  `document`, `location`, `navigator`, `localStorage`, `self` and the
  rest are getters. This is minor, and follows from `Window` missing.

## 2. Names only we have

Each of these is a tell, and some leak internals:

- the global `GoError`;
- members with underscores: `_fire`, `_state` and `_headers` on
  `XMLHttpRequest`, `_buf` on `Response`, `_query` on `URL`,
  `_contents` on `Range`, `_flush` on `MessagePort`;
- `Symbol(node)` and `Symbol(event)` on every node and event;
- `onclick`, `onkeydown` and the other `on*` handlers on
  `EventTarget`, so text nodes and XHRs have `onclick`. In browsers
  they belong to `HTMLElement`, `Document` and `Window`;
- `onfocusin`, `onfocusout` and `ontouch*` on window (Chrome, on
  desktop, has neither).

## 3. Wrong or broken behaviour

- **`new MouseEvent("click")` and `new KeyboardEvent("keydown")` from
  script** have no `clientX`, `button`, `key`, `code`, `ctrlKey` and so
  on. Only events the engine makes itself carry them.
- **`CSS.supports()` always says false**, even for `display: grid`,
  which we lay out. Sites feature-detect with it and fall back to old
  layouts.
- **`localStorage` hides its methods:** `getItem` and `setItem` aren't
  reachable as names on it.
- **`getSelection()` is a stub:** no `anchorNode`, `focusNode`,
  `collapse`, `type` and more.
- **`screenX`/`screenY`** (and `screenLeft`/`screenTop`) are missing:
  a ReferenceError.
- **`navigator.plugins` and `mimeTypes` are missing.** Browsers always
  have them; with no PDF viewer they're empty, and
  `pdfViewerEnabled` is false.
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
- **DataTransfer and ClipboardEvent** (paste, drag and drop),
  `TouchEvent`, `DragEvent`, `PromiseRejectionEvent` and
  `unhandledrejection`.
- **The event handler properties Chrome has on window** (127 `on*`),
  for the events we fire.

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
