# Canvas in the web engine: 2D and WebGL

Status: the 2D canvas is built through phase 3; WebGL through phase 4a,
on Linux. This covers the 2D canvas, WebGL, and the parts they share.

What's built:

- `web/internal/canvas2d`: the bitmap (premultiplied RGBA8 with a dirty
  rectangle), the bounded scanline rasteriser, the Porter–Duff ops and
  `lighter`, solid, gradient (linear, two-circle radial, conic) and image
  paints, and the context: state stack, transforms, paths, fills,
  strokes with dashes, clips, `drawImage`, hit tests.
- `internal/icon/polys.go`: paths flattened for filling and stroking.
- Layout: a canvas is a replaced element whose image is `canvas:%p`
  (`layout/canvas.go`); paint asks the engine for its pixels.
- `web/zcanvas.go`: the element (`width`/`height`, `getContext`,
  `toDataURL`, `toBlob` encoding off the UI thread), image sources and
  tainting. `web/zcanvas2d.go`: `CanvasRenderingContext2D`, `Path2D`,
  `CanvasGradient`, `CanvasPattern`, `ImageData`, `TextMetrics`; text
  from the glyph outlines of the fonts layout uses.

Phase 3 is built too (`web/internal/canvas2d/effects.go` and
`blend.go`, `web/zimagebitmap.go`): shadows, `filter` and the blend
modes; `letterSpacing`/`wordSpacing` (px only); `createImageBitmap`
and `ImageBitmap` (from images, canvases, `ImageData`, Blobs and other
bitmaps, with crop, resize and `flipY`); and `<img crossorigin>`
images, which a CORS request checks and which don't taint a canvas
when the server allows the page. `testdata/canvasfx` compares them
with Chrome.

Not yet: `OffscreenCanvas`, `createImageBitmap` in workers, `url()`
filters, and `letterSpacing` in units other than px. Path fills over
large areas are slow (a few ms for a canvas-sized path).

WebGL phase 4a is built (Linux only; elsewhere `getContext("webgl")`
is null, as in a browser without it):

- `web/internal/angle`: ANGLE loaded at run time (`ZEROPOINT_ANGLE_DIR`,
  beside the executable, `../lib/zeropoint`, or the cache directory
  `scripts/angle/fetch.sh` fills), its GL ES entry
  points generated (`gen/`), and a context per canvas, all on one locked
  GL thread. Calls that answer wait (`Sync`); the rest queue (`Do`).
- `web/internal/webgl`: Khronos's IDL, from which `gen/` writes
  `web/zwebgl_gen.go` (each mixin's constants and methods with their
  lengths). A test checks every method has an implementation.
- `web/zwebgl*.go`: `WebGLRenderingContext` and
  `WebGL2RenderingContext` (WebGL 1 is a GLES 2 webgl-compatibility
  context; WebGL 2, GLES 3), their objects, `getParameter` and the other
  typed queries, uploads from views, pixel unpack buffers and
  `TexImageSource`s (images, canvases, `ImageBitmap`, `ImageData`) with
  `UNPACK_FLIP_Y_WEBGL` and `UNPACK_PREMULTIPLY_ALPHA_WEBGL`, and the
  extensions that are only constants and capabilities (`OES_texture_float`,
  `EXT_color_buffer_float`, `EXT_texture_filter_anisotropic`,
  `WEBGL_debug_renderer_info` and others). Client memory goes through
  ANGLE's robust entry points, with the sizes of the views.
- Frames: a draw marks the canvas changed; painting, `drawImage`,
  `toDataURL` and `toBlob` read the drawing buffer back (`readPixels`)
  into the canvas's bitmap.

Not yet (4b): zero-copy frames (dmabuf), the extensions with methods
(`ANGLE_instanced_arrays`, `OES_vertex_array_object`,
`WEBGL_draw_buffers`, `WEBGL_lose_context`…), context loss and its
events, `preserveDrawingBuffer: false` clearing after a frame is shown,
and video as a texture source.

The libraries are built once per pinned revision, not with each build:
`scripts/angle/pin` names the revision and a release of this repository
whose assets are the builds (`angle-linux-amd64.tar.gz`,
`angle-darwin-arm64.tar.gz`, `angle-darwin-amd64.tar.gz`) with their
SHA-256s. The ANGLE workflow (`.github/workflows/angle.yml`) builds them
with `build.sh` and `package.sh` and makes the release; `fetch.sh`
downloads and checks the one for this system. Packages put them in
`lib/zeropoint` beside the binary's `bin`.

## Why

Real pages fail without a canvas:

| Page | Uses | What happens today |
|---|---|---|
| A React dashboard's map | Mapbox GL (WebGL) | "Failed to initialize WebGL"; the map area stays empty |
| Chart libraries (Chart.js, ECharts' canvas renderer, uPlot) | 2D | an empty box |
| Image carousels, signature pads, sparklines, avatars | 2D | empty, or the widget throws and an error boundary takes the page down |
| Feature checks (`canvas.getContext("2d")` to sniff support, fingerprinting) | 2D | mostly fine since the stub; some libraries assume a context exists |

The 2D context is what most sites need, and it can be built from parts
already in the tree. WebGL is a separate, much larger project; only maps
and 3D need it.

## Goals and non-goals

Goals:
- A `CanvasRenderingContext2D` close enough to the spec that chart and
  carousel libraries draw correctly, and fast enough for a few thousand
  draw calls a frame on a 1000×1000 canvas.
- A canvas that paints, resizes and repaints without a page layout.
- WebGL 1 (then 2) good enough for Mapbox GL, with the safety that
  running GPU code from arbitrary web pages needs.

Non-goals, at least at first:
- `ctx.filter`, `OffscreenCanvas` in workers, `captureStream`, the
  `"bitmaprenderer"` context, or WebGPU.
- Pixel-identical output to Chrome. We aim for close; the tests compare
  with a tolerance.

## What's there to build on

These come from a survey of the tree; the file:line references are as of
`3429ac8`.

| Need | Already in the tree |
|---|---|
| A bitmap the GPU shows, updated cheaply | `zp.ImageData.UpdateRGBA(w, h, pix, dirty)` (`image.go:59`): `Live` texture, no mipmaps, and only the dirty rectangles uploaded with `glTexSubImage2D` (`gles.go:235`, `drawSource` `gles.go:376`). `pix` can be the same slice, changed in place on the UI thread. CEF's software path already uses it (`web/cef/cef.go:332`). |
| Painting an image in a replaced box | `painter.replaced` → `painter.image` (`web/internal/layout/paint.go:853, 1047`) handles object-fit, radii and clipping. It gets pixels through the `PaintImages` interface by URL (`decor.go:21`, implemented by `zeroPaint` in `web/zeroimage.go:311`). Inline `<svg>` already goes through it under a synthetic URL (`box.go:430`). |
| Paths, fills, strokes | `internal/icon`: `Seg` (move, line, cubic, close), `Affine`, an arc-to-cubic helper (`path.go:254`), and strokes with every cap and join, miter limit and dashes (`canvas.go:232, 297`). |
| Gradients | stops and interpolation in `web/internal/svg/gradient.go` and `web/internal/layout/gradient.go` |
| Text | `text.System.Shape` / `Metrics` (`internal/text/text.go:271, 979`) with web fonts already registered. Glyph outlines come from `Face.GlyphData(id)` (as in `internal/text/raster.go:56`) and convert straight to `icon.Seg`. |
| Decoded images | `z.images[url].data` (premultiplied RGBA) and `z.painted(url, w, h)` for SVG and GIF frames (`web/zeroimage.go:20, 255`), readable synchronously once loaded |
| Typed arrays sharing Go memory | sobek's `vm.NewArrayBuffer(goBytes)` wraps a Go slice without copying (`web/internal/sobek/typedarrays.go:131`). `vm.ExportTo(v, &[]byte)` aliases any typed array's bytes, and `Export()` gives `[]float32` and similar. |
| Raw GL in the middle of a frame | `zp.Painter.Custom(x, y, w, h, func(GLTarget))` (`canvas.go:189`): the window's GLES 3 context, the target FBO (possibly a layer's), viewport and scissor, with state restored afterwards. `web/cef/accel.go:137` uses it. |
| Repaint without layout | `z.restyled()` (`web/zerostate.go:114`) asks for a frame. Nothing is laid out again unless the DOM's shape, image sizes (`imgGen`) or the view changed. |

What's missing or not good enough:
- **The rasteriser is O(canvas area) per operation.** `icon.fill`
  (`internal/icon/raster.go:191`) scans every row of the whole canvas, 16
  sub-rows each, against every edge. `scratch()` clears a full W×H float32
  buffer, and `composite` walks every pixel. Pixels are float32 (16 bytes
  each). That's fine for icons drawn once and cached; at canvas rates it's
  milliseconds per `fillRect`.
- Only source-over compositing. There are no composite operations or
  blend modes, no image or pattern paint, and no shadows.
- **The canvas `width`/`height` attributes are wrong.** They become CSS
  `width`/`height` hints (`web/internal/style/hints.go:154, 164`). They
  should set the bitmap's size, which is the natural size, plus an
  `aspect-ratio` hint. `<canvas>` is `Replaced{DefaultW: 300, DefaultH: 150}`
  with no URL (`box.go:455`), so it paints nothing.
- Script image loads: a parsed `<img>` whose `src` no script set reports
  `complete` while still loading (`web/zscriptwin.go:499`). `drawImage`
  depends on `complete` being true only once the image has loaded.
- No GL bindings outside the internal `gles` package; no depth or stencil
  buffers anywhere; the GL context is current only during
  `renderer.Draw`, after scripts have run.

## Shared foundation (phase 0)

Everything here is needed by both contexts.

**Canvas state.** `scriptEnv` gets `canvases map[*dom.Node]*canvasState`.
Each state holds:
- the bitmap size (from the attributes; 300×150 by default);
- `pix []byte`, premultiplied RGBA8 that is drawn into in place, plus a
  `*zp.ImageData` that shows it;
- a dirty rectangle, gathered as drawing happens;
- the context, which is nil until `getContext`, and its kind (a canvas
  keeps the first kind it was asked for, so a second, different kind gets
  null, as the spec says);
- `origin-clean` (see "Tainting").

**Sizing.** Setting `width` or `height`, even to the same value, resets
the bitmap and the context's state (the spec's "set bitmap dimensions").
The `AttrChanged` hook (`web/zscriptce.go:136`) sees it. A new size
changes the natural size, so it bumps `imgGen` to lay out again; same-size
resets only repaint.

**Layout and paint.**
- `<canvas>` becomes `Replaced{URL: "canvas:<id>"}`, with the canvas as
  its natural size. `layout.Build` gets the id from a callback (like
  `resolve`), so layout doesn't need to know about scripts.
- `zeroPaint.Natural` and `Pixels` serve `canvas:` URLs from
  `canvases`. They must never reach `fetchImage`, which would fail on the
  scheme and mark the canvas as a broken image.
- Remove the CSS width/height hints for canvas; add the `aspect-ratio`
  hint. CSS `width`/`height` then scale the bitmap as with an `<img>`,
  including `object-fit` and `image-rendering`.

**Showing changes.**
- Drawing marks dirty rectangles.
- At the end of each task and after the rAF callbacks, each dirty canvas
  calls `UpdateRGBA(w, h, pix, dirty)` and then `z.restyled()`: there's no
  layout, and only the changed pixels are uploaded.
- Flushing per task, not per draw call, keeps the upload cost per frame.
- A canvas that isn't in the document draws normally and is simply not
  shown (images draw from such canvases; Chart.js draws offscreen and
  then `drawImage`s).

**Element API.**
- `getContext(kind, options)`:
  - `"2d"` gives the 2D context (phase 1).
  - `"webgl"` and `"experimental-webgl"` give WebGL 1, and `"webgl2"` gives WebGL 2 (phase 4a), or null where ANGLE isn't found.
  - Any other kind gives null.
- `toDataURL(type, quality)`: PNG with `image/png` (the default), JPEG with
  `image/jpeg`. WebP isn't encodable with the stdlib, so it falls back to
  PNG, which the spec allows.
- `toBlob` encodes off the UI thread (a goroutine, then a posted task).
- A zero-sized canvas gives `"data:,"` and a null blob.

**Tainting.**
- Drawing a cross-origin image (no CORS approval) clears `origin-clean`.
- From then on, `getImageData`, `toDataURL`, `toBlob` and WebGL
  `readPixels` throw `SecurityError`, and WebGL texture uploads from such
  images fail.
- This is what stops a page from reading another site's images. Image
  loads must record whether they passed CORS (`crossOrigin` attribute plus
  the response headers); the fetch layer already checks CORS for
  `fetch`/XHR.

**Fix image `complete`.** Every `<img>`, parsed or scripted, takes part
in `imgLoads`, so `complete` is true only once it has loaded (or failed).
`drawImage` of an incomplete image draws nothing, as in browsers.

**Size:** small to medium (about 2–3 days).

## 2D context (phases 1–3)

### Architecture

The context is a Go object exposed with raw
`func(sobek.FunctionCall) sobek.Value` methods. Those take sobek's fast
call path (`runtime.go:1941`), not the reflect path. The `canvasState`
is captured in the closures instead of being looked up through `nodeOf`
on each call. Draw calls come in their thousands a frame, so the per-call
cost matters more than anything else. We set a budget and benchmark it:
under 1µs of binding overhead per `lineTo`.

State that `save`/`restore` push and pop:
- the transform (an `icon.Affine`) and the clip (a coverage mask, or nil);
- `fillStyle` / `strokeStyle` (a colour, gradient or pattern);
- `globalAlpha` and `globalCompositeOperation`;
- line styles: `lineWidth`, `lineCap`, `lineJoin`, `miterLimit`, the dash list and `lineDashOffset`;
- shadow offset, blur and colour;
- text styles: `font`, `textAlign`, `textBaseline`, `direction`, `letterSpacing`, `wordSpacing`, `fontKerning`;
- image smoothing: `imageSmoothingEnabled` and `imageSmoothingQuality`.

The current path isn't part of that state. It's kept in Go as `[]icon.Seg`
in device space, transformed as it's built, as the spec has it: the
transform at each call applies.

### Rasteriser

This is a new package, `web/internal/canvas2d`. It draws into the
premultiplied RGBA8 `pix` in place:

- **Geometry** is reused from `internal/icon`: flattening, stroking into
  polygons (caps, joins, miter limit), dashing and arcs. Those parts get
  exported, or move to a shared package. They're already correct and
  tested; only the scan conversion is too slow.
- **Scan conversion** is bounded and sparse. It works only within the
  shape's device bounding box clipped to the canvas, with an active-edge
  list sorted per row, not every edge checked on every sub-row. It keeps
  16 sub-rows with exact horizontal coverage, so anti-aliasing matches
  what the SVG renderer does today. Coverage goes into a reused 8-bit
  buffer sized to the box.
- **Fast paths:**
  - `fillRect`, `clearRect` and `strokeRect` under an axis-aligned
    transform need no path at all.
  - The same goes for an axis-aligned `drawImage` with no rotation.
  - Solid source-over is the common case.
- **Compositing** happens per pixel within the bounds: source (paint ×
  coverage × globalAlpha × clip) composited onto the destination by the
  operation. Phase 1 has `source-over`, `copy`, `destination-out` and
  `source-in`/`-out`/`-atop` (the Porter–Duff ones carousels and clipping
  tricks use). Phase 3 adds the rest of the 26, including the separable
  and non-separable blend modes (`multiply`, `screen`, `overlay`, `hue`
  and the others).
- **Clipping:** `clip()` intersects a coverage mask the size of the canvas.
  Most canvases never clip, and those that do usually clip once per frame.

### Paint

- **Colours** come from the existing CSS colour parser. Setting an
  invalid value is ignored, and the getter serialises the colour the way
  browsers do (`#rrggbb`, or `rgba(...)` when there's alpha). Libraries
  compare these strings.
- **Gradients:** `createLinearGradient`, `createRadialGradient` (two
  circles, which is not CSS's radial gradient) and `createConicGradient`.
  They reuse the stop interpolation code and sample per pixel through the
  inverse transform.
- **Patterns:** `createPattern(image, repetition)` with `setTransform`,
  sampling the source image with wrapping.

### Images

`drawImage` takes 3, 5 or 9 arguments, with these sources:
- `<img>`: from `z.images`, or `z.painted` for SVG and GIF.
- `<canvas>`: its `pix`.
- `ImageData` isn't a `drawImage` source; that's `putImageData`.
- `ImageBitmap`.
- `<video>`: draws nothing until video frames exist.

Sampling goes through the inverse transform, bilinear when
`imageSmoothingEnabled` and nearest when it isn't. Higher
`imageSmoothingQuality` downscales with box filtering first, which makes
thumbnails look less aliased.

`createImageBitmap` (phase 2) decodes or copies to a premultiplied bitmap
and resolves a promise. Many carousels and libraries use it to preload.

### Text

- **`font`:** parsed with the CSS `font` shorthand parser. Relative sizes
  resolve against the canvas element's computed font, or 10px sans-serif.
  The getter serialises the value.
- **`measureText`:** shapes with `text.System.Shape` and fills a
  `TextMetrics`:
  - `width` and `actualBoundingBox*` from the glyph outlines' bounds;
  - `fontBoundingBox*` and the em heights from `Metrics`;
  - the baseline values: `alphabeticBaseline`, `hangingBaseline`, `ideographicBaseline`.
- **`fillText` / `strokeText`:** shape, then turn each glyph's outline
  into `icon.Seg` at the full current transform, then fill or stroke like
  any path.
  - `textAlign`, `textBaseline` and `direction` offset the run.
  - `maxWidth` scales it horizontally.
  - Colour and bitmap emoji are drawn as images. Glyph paths are cached
    by (face, glyph, size).
- Web fonts work once loaded. Canvas text that's drawn before its font
  loads uses the fallback, as in browsers. `document.fonts` (`ready`,
  `load`, `check`) is a related gap (pages await `document.fonts.ready`
  before drawing) and belongs in phase 2.

### Pixels

- **`getImageData(x, y, w, h, settings)`:** copies out and
  un-premultiplies into a new `Uint8ClampedArray`. It can't be a view onto
  `pix`, which is premultiplied and changes as the canvas is drawn on.
- **`putImageData`:** premultiplies in. It ignores the transform, alpha,
  composite operation and clip, as the spec says.
- **`createImageData`** and the `ImageData(data|w, h, settings)`
  constructor go in the prelude, over typed arrays.
- The round trip isn't lossless at low alpha, but neither is it in
  browsers.
- **Colour space:** `colorSpace` is `"srgb"` only. Reject `"display-p3"`
  at first, or treat it as srgb.

### Paths and geometry

- **Paths:**
  - `beginPath`, `moveTo`, `lineTo`, `closePath`;
  - `quadraticCurveTo`, `bezierCurveTo`;
  - `arc`, `arcTo`, `ellipse`;
  - `rect`, `roundRect` (with its radii forms).
- `Path2D` (from SVG path data through `icon.ParsePath`, or by calls,
  `addPath` with a transform) and `fill(path, rule)`, `stroke(path)`,
  `clip(path, rule)`.
- **Hit testing:** `isPointInPath` and `isPointInStroke` test a point
  against the polygons, with no rasterising. Charts use them for hover.
- **Transforms:** `DOMMatrix` and `DOMMatrixReadOnly` in the prelude, with
  `getTransform` and `setTransform(matrix)`. Other libraries use them too.

### Shadows (phase 3)

When `shadowColor` has alpha and a blur or offset is set, the shape's
coverage is rendered to a scratch buffer, offset, blurred (a three-pass
box blur, the usual Gaussian approximation, with sigma = blur/2), tinted
and composited under the shape. Only charts and text effects use them,
but those use them a lot.

### 2D phases

| Phase | Contents | Size |
|---|---|---|
| 0 | shared foundation above | 2–3 days |
| 1 | context and state; paths; the bounded rasteriser; fills and strokes with dashes; colours and linear/radial gradients; `drawImage` for `<img>` and `<canvas>`; text; get/put/createImageData; the Porter–Duff composite ops; `toDataURL`. Enough for Chart.js, carousels and signature pads. | ~2 weeks |
| 2 | Path2D, DOMMatrix, `isPointIn*`, patterns, conic gradients, `createImageBitmap`, `document.fonts`, `roundRect`, `letterSpacing`, image smoothing quality (built) | ~1 week |
| 3 | shadows, the blend modes, `ctx.filter`, CORS-approved images (built); performance work from profiling real pages | ~1 week |

### 2D tests

- **Go unit tests** per operation, on small canvases, against expected
  pixels: exact for axis-aligned fills, with a tolerance for
  anti-aliasing.
- **Reference renders from Chrome.** `scripts/webcorpus.sh` already
  renders pages beside Chrome. A set of local test pages (charts, text,
  gradients, composite ops, clipping) gets compared with Chrome's output
  using a perceptual tolerance.
- **WPT:** a subset of the canvas tests in `html/canvas/element/`. Most of
  them are self-checking script tests that read pixels back, so they run
  through webshot with scripts on and need no images.
- **Benchmarks:** each of these, on a 1000×1000 canvas:
  - 10k `fillRect`;
  - 1k path fills of 100 segments;
  - 1k `fillText` calls;
  - `drawImage` at a scale.

  The rasteriser and bindings get budgets in ms per frame, enforced like
  `TestCodeEditorBigFile`, with the race-detector slack it needs.

## WebGL (phases 4–6)

### The hard parts

1. **Synchronous answers.** WebGL is a synchronous API with answers that
   need the GPU: `getError`, compile and link status (`getShaderParameter`,
   `getProgramParameter`), `getUniformLocation`, `checkFramebufferStatus`,
   `readPixels`. Scripts run before the frame's GL context is current
   (`native.Prepare` runs after layout and scripts). Recording calls and
   replaying them inside `Painter.Custom` can't answer those questions.
2. **Safety.** Raw GL from arbitrary pages can read uninitialised video
   memory, index past buffers, hang or crash the driver. Browsers put
   ANGLE and a validation layer in between. Without one, a hostile page
   can read other GPU memory or crash the app.
3. **Shaders.** WebGL shaders are GLSL ES 1.00 (WebGL 1) or 3.00 (WebGL 2).
   Linux runs GLES 3.0, which accepts both. macOS runs desktop GL 4.1 core,
   which accepts neither as is: `attribute`/`varying`, `texture2D` and
   `gl_FragColor` all need rewriting. The macOS VM has only Apple's
   software renderer, so WebGL there is slow even when correct.

### Recommended route: ANGLE in WebGL compatibility mode

Browsers don't put pages' WebGL straight onto the system GL. Chrome,
Firefox (on Windows) and Safari all go through ANGLE. ANGLE implements
GLES 2/3 over the platform's real API and has a WebGL compatibility mode
(`EGL_ANGLE_webgl_compatibility`). In that mode it does the work the
"validation layer" and "shader translation" sections below would
otherwise make us write:
- shader validation and translation;
- bounds checks on draw calls;
- zeroing of new resources;
- WebGL's stricter error rules.

That's the riskiest part of the plan, because the code runs untrusted
pages on the GPU, and ANGLE's version is tested by every browser's users
and by the Khronos conformance suite.

We already use cgo throughout (FreeType and fontconfig, GLES and EGL, the
Wayland and Cocoa layers, CEF), so cgo itself is nothing new. ANGLE
differs in two ways:
- **We'd build and ship it.** It's C++ built with Chromium's tooling (gn,
  ninja, depot_tools), and Arch doesn't package it. So we'd build
  `libEGL`/`libGLESv2` for each platform we ship (linux-amd64,
  darwin-arm64/amd64) and keep them pinned to an ANGLE revision, with a
  script in `scripts/` that builds them reproducibly.
- **It must not clash with the system GL.** ANGLE's libraries have the
  same names and symbols as the system `libEGL`/`libGLESv2` that the
  renderer links. So they're loaded at runtime with `dlopen(RTLD_LOCAL)`
  from renamed files, with their entry points fetched by
  `eglGetProcAddress` into a function table. Chrome does the same.

How it fits:
- **Contexts:** one ANGLE EGL display per page, a pbuffer or surfaceless
  context per WebGL canvas, made current around script tasks that touch
  WebGL. Calls run immediately, so synchronous answers work exactly as in
  the shared-context design.
- **Getting frames to our renderer:**
  - On Linux, the other way round from what this first said: ANGLE
    can't export a dmabuf, but it imports them
    (`EGL_EXT_image_dma_buf_import`, with modifiers). So the renderer
    allocates the canvas's texture, exports it with Mesa's
    `EGL_MESA_image_dma_buf_export`, and ANGLE draws into it as a
    framebuffer. ANGLE hands back a native fence fd
    (`EGL_ANDROID_native_fence_sync`) that the renderer waits on, on the
    GPU. The spike did this round trip over both backends.
  - On macOS, ANGLE renders into an IOSurface, which our GL context binds
    with `CGLTexImageIOSurface2D`.
  - Either way it's shown by the texture-image primitive described below.
- **First step, and a fallback:** `glReadPixels` into a `Live`
  `zp.ImageData`. It's a CPU copy (3 MB a frame at 1000×800), but it works
  everywhere with no interop, so correctness can come first.
- **Backends:**
  - On Linux, ANGLE runs over native GLES/EGL (or Vulkan). Over GLES is
    simpler for dmabuf export.
  - On macOS, ANGLE prefers Metal. The macOS VM has no Metal, but ANGLE
    can also run over desktop GL, which the VM's software renderer
    provides: slow, but working.
- **What's left for us:**
  - the JS bindings (generated, as described under "Bindings");
  - tracking objects per canvas, enough to map JS objects to GL names and
    to free them;
  - texture sources from our images and canvases;
  - context options and loss;
  - the interop above.

If shipping ANGLE turns out not to be acceptable, the design below is the
fallback. If only the full library is the problem, ANGLE's shader
translator alone can still be linked (a C++ shim compiled by cgo around
`ShaderLang.h`). That removes the largest single piece of the fallback,
the GLSL ES parser and the macOS rewriting, but the runtime checks would
still be ours to write.

### Fallback: a shared context per page, real GL, validated in Go

**A second GL context**, shared with the window's (EGL
`eglCreateContext` with `share_context` on Wayland; an
`NSOpenGLContext` with `shareContext:` on macOS):
- It's made current on the UI thread around script tasks that touch
  WebGL. WebGL calls run immediately, so every synchronous answer is real.
- Each canvas draws into its own FBO: a colour texture, plus a
  depth/stencil renderbuffer when asked (`depth`, `stencil`), and MSAA
  with a resolve when `antialias` is true. That's the default, and it's
  done with `glRenderbufferStorageMultisample` and `glBlitFramebuffer`.
- At the end of a frame's scripts, a fence (`glFenceSync`) marks the
  canvas texture ready. The window's context then waits on that fence
  (`glWaitSync`) and samples the texture.

**Showing it.** This needs a new render primitive: an image whose source
is a GL texture in a shared context, not CPU pixels. It's like
`render.Image`, with a texture name and a fence in place of the
`ImageSource`. That keeps object-fit, clipping and layers working through
the same paint path as images. `Painter.Custom` alone would draw it, but
it loses the image path's object-fit and radii.

**Context lifecycle.**
- `preserveDrawingBuffer: false` (the default) means the buffer is cleared
  after it's shown. We present by swapping between two textures, so a
  canvas that isn't redrawn keeps showing its last frame.
- `premultipliedAlpha` (default true) and `alpha` decide how the texture
  is blended.
- Context loss (`webglcontextlost`/`restored`, `WEBGL_lose_context`) is
  needed for the app's own context resets and for a cap on contexts per
  page (browsers allow about 16).

**Bindings.**
- WebGL 1 is about 150 functions plus constants; WebGL 2 adds about 100.
- They're generated from a table by a small generator, as `cmd/intlgen`
  generates its data: each entry gives the name, argument kinds and the
  validation hook.
- The cgo calls go in a new internal package, `web/internal/webgl`, with
  the same cgo flags as `internal/gpu/gles`.
- Typed-array arguments alias Go memory through `ExportTo(&[]byte)`; there
  are no copies for `bufferData` or `texImage2D`.

**Validation layer** (in Go, in front of every call; this is what makes
it safe):
- Track every object (buffers with their sizes, textures with their
  levels and sizes, renderbuffers, framebuffers, programs with their active
  attributes and uniforms), so handles from another context or deleted
  objects give `INVALID_OPERATION`, not a crash.
- `drawArrays` and `drawElements`: check that every enabled attribute's
  buffer covers the range drawn; for elements, check the index range
  against cached index maxima per buffer and type. This is WebGL's
  out-of-bounds rule.
- Zero-initialise every buffer, texture and renderbuffer before first use,
  so nothing reads stale video memory.
- Limit sizes (texture size, buffer bytes, total memory per page) and
  count resources.
- Validate shaders before compiling. That's a GLSL ES parser that checks
  the WebGL restrictions (identifier lengths, no
  `#extension` for extensions that aren't enabled, loop and index rules for
  GLSL 1.00), plus the rewriting below. It is the largest single piece.
  ANGLE's translator is the reference; linking it via cgo is the
  alternative (a large C++ dependency, but battle-tested).

**Shader translation.**
- On Linux, GLES 3.0 takes `#version 100` and `#version 300 es` shaders as
  they are, apart from the validation above.
- On macOS, rewrite to `#version 410 core`:
  - `attribute` becomes `in`, and `varying` becomes `out`/`in` by stage;
  - `texture2D`/`textureCube` become `texture`;
  - `gl_FragColor` becomes a declared `out`;
  - precision qualifiers are kept (410 ignores them);
  - extension directives are mapped;
  - `gl_FragData` and `EXT_frag_depth` are handled.
- This works only on the token stream after the validating parser, never
  with regular expressions, and it needs a test corpus of real shaders
  (Mapbox's, three.js's).

**Extensions.**
- For WebGL 1, the ones Mapbox and three.js check for first:
  `OES_vertex_array_object`, `ANGLE_instanced_arrays`,
  `OES_element_index_uint`, `OES_standard_derivatives`,
  `OES_texture_float` / `_half_float` (and their `_linear` variants),
  `EXT_texture_filter_anisotropic`, `WEBGL_lose_context`,
  `EXT_blend_minmax`, `WEBGL_depth_texture`.
- Each of these is native in GLES 3.0 / GL 4.1, so most are bindings plus
  validation.

**Texture sources.**
- `texImage2D` takes: typed arrays, `ImageData`, `<img>`, `<canvas>`
  (2D or WebGL), `ImageBitmap`, and `<video>` (no frames yet).
- It honours the `UNPACK_FLIP_Y_WEBGL`, `UNPACK_PREMULTIPLY_ALPHA_WEBGL`
  and `UNPACK_COLORSPACE_CONVERSION_WEBGL` pixel-store parameters.
- Images are premultiplied in our cache, so unpremultiplied uploads
  convert on the CPU.

### WebGL phases

With ANGLE (recommended):

| Phase | Contents | Size |
|---|---|---|
| 4a | build and pin ANGLE for Linux; load it at runtime; a context per canvas; bindings generated for WebGL 2 with WebGL 1 as its subset; frames shown by `readPixels` into a `Live` image | 3–4 weeks |
| 4b | dmabuf/EGLImage interop (no CPU copy), context options and loss, texture sources, the extensions; Mapbox GL 3.13 on the dashboard | 2–3 weeks |
| 4c | macOS: ANGLE build, IOSurface interop, ANGLE over desktop GL for the VM | 2 weeks |

Without ANGLE (the fallback):

| Phase | Contents | Size |
|---|---|---|
| 4 | shared context on Linux, per-canvas FBO, texture-source primitive, WebGL 1 bindings and object tracking, draw-call bounds checks, zeroing, shader validation and pass-through on GLES. Enough for simple three.js scenes. | 4–6 weeks |
| 5 | WebGL 2 (VAOs, UBOs, instancing, MRT, 3D textures, transform feedback), the extensions above, context loss. Required for the dashboard's map: it uses Mapbox GL 3.13, which is WebGL 2 only. | 3–4 weeks |
| 6 | macOS: NSOpenGL shared context, GLSL ES → 410 core translation, the software renderer as a supported (slow) case | 2–3 weeks |

**WebGL tests.**
- A subset of the Khronos WebGL conformance suite (self-checking pages)
  through webshot on Linux in CI. Conformance tests need a real GPU or
  Mesa llvmpipe, which the CI image would need.
- Plus three.js and Mapbox GL example pages compared with Chrome.

### Alternatives considered

- **Record and replay inside `Painter.Custom`.** It's simpler: no second
  context and no fences. But it can't give synchronous answers, and
  libraries depend on them (every one checks compile status). It would
  need faked answers, which break on the first shader error. Rejected.
- **Software WebGL** (a Go rasteriser running translated shaders). It's
  portable and safe by construction, but orders of magnitude too slow for
  maps. Rejected, except perhaps as a last-resort fallback when no shared
  context can be made.
- **Our own validation in Go over the system GL.** This is the fallback
  above. It has no C++ dependency, but a security layer we'd write
  ourselves for untrusted GPU code is the riskiest code in the plan, and
  it's about as big as the rest of WebGL put together.
- **2D on the GPU** (batch to `render.List` quads, glyphs and images).
  That list only does axis-aligned rects, images and text with rounded
  clips. Arbitrary paths, transforms and composite ops would still fall
  back to the CPU, and `getImageData` would need readbacks. The CPU
  rasteriser into a `Live` texture is simpler and fast enough for 2D
  canvases. Revisit if profiling says otherwise.

## Open questions

1. **Settled: which WebGL version.** The dashboard uses Mapbox GL 3.13,
   which needs WebGL 2. So the map needs phases 4 and 5, and on macOS
   phase 6 too. GLES 3.0 is the API WebGL 2 is modelled on, so WebGL 2
   calls map onto it almost one to one. Phases 4 and 5 could even be done
   as WebGL 2 first, with WebGL 1 as the subset, rather than the other way
   round.
2. **Confirmed by a spike (5 Dec 2026): ANGLE, as a whole, in WebGL
   compatibility mode** (see "Recommended route").
   - **Build:** `scripts/angle/build.sh` builds `libEGL_angle.so` and
     `libGLESv2_angle.so` at a pinned revision with the toolchain the
     checkout pins. Two builds from clean gave the same bytes. The
     checkout is about 17 GB; the build takes under 2 minutes on 16 cores.
   - **Size:** 0.4 MB and 10.5 MB (3 MB together with zstd), with the
     GLES and Vulkan backends; they need only glibc.
   - **Loading:** `angle_libs_suffix="_angle"` names them apart from the
     system's, and libEGL finds its libGLESv2 by that name. Loaded with
     `dlopen(RTLD_LOCAL)` into a process linking the system's libEGL,
     both work, before and after each other.
   - **Display:** over GLES it needs Mesa's surfaceless platform
     (`eglGetPlatformDisplay(EGL_PLATFORM_SURFACELESS_MESA, …)` with
     `EGL_PLATFORM_ANGLE_TYPE_ANGLE`). Over Vulkan, ANGLE's own platform.
     Note `eglGetPlatformDisplayEXT` takes `EGLint`s, not `EGLAttrib`s.
   - **WebGL:** a WebGL 2 compatibility context with robust resource
     initialisation. New textures read as zero. Out-of-bounds
     `drawArrays`/`drawElements` and client-side arrays give
     `INVALID_OPERATION`. WebGL-invalid shaders are refused. Characters
     outside GLSL ES's set are the bindings' to refuse, as in Chrome:
     WebGL allows them in comments, so ANGLE takes them.
   - **Frames:** zero-copy works on an AMD Radeon 780M (radeonsi and
     RADV), in the direction given under "Getting frames". An implicit
     modifier (`DRM_FORMAT_MOD_INVALID`) is passed to ANGLE as no
     modifier attributes at all; given as a value, it's refused.
   - **Still to see:** other GPUs (Intel, NVIDIA's proprietary driver),
     and how ANGLE's GLES backend shares the thread's Mesa context with
     the renderer's under load. The spike switched between them freely.
3. **CI GPU:** can the CI image run Mesa llvmpipe with EGL surfaceless
   contexts for WebGL tests?
4. **Memory:** limits per page for canvas bitmaps (a 4096×4096 canvas is
   64 MB) and GL objects, and what happens past them (null context or
   context loss).

## Related small gaps found alongside

- **`HTMLMediaElement` methods.** JW Player (ABC News) calls `video.load()`,
  which doesn't exist, and the page's error boundary takes it down. Stubs
  that behave like a browser that can't play the media (`load`, `play`
  rejecting with `NotSupportedError`, `pause`, `canPlayType` returning
  `""`, `readyState` 0, `networkState` and `error`) would let players show
  their own fallback. This is separate from canvas and about a day's work.
