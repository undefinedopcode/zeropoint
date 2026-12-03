# web/cef: Chromium in a WebView (spike)

Package cef is a `web.Engine` over CEF's C API. It is the "Web B0" spike: it
checks that a real browser engine's frames can be shown in a `zp.WebView`, and
it records the choice between CEF and WPE. It builds only with `-tags cef`,
against a CEF binary distribution that is never committed:

```sh
# CEF "minimal" for linux64 from https://cef-builds.spotifycdn.com/index.html
scripts/cef.sh ~/cef/cef_binary_150…_linux64_minimal /tmp/cefrun   # builds webshot beside CEF's files
/tmp/cefrun/webshot -engine cef -o hn.png page.html
WEBSHOT=/tmp/cefrun/webshot scripts/webcorpus.sh shots DIR cef      # the corpus beside Chrome
```

webshot's switches for measuring are `-scroll 10s`, `-scroll-px 40`, `-click X,Y` and `-type TEXT`.
The environment variables `ZP_CEF_TEXTURE=1`, `ZP_CEF_FPS`, `ZP_CEF_PUMP`, `ZP_CEF_NOPOST=1`,
`ZP_CEF_FLAGS` and `ZP_CEF_DEBUG=1` change how CEF runs.

## How it works

- **Processes.** CEF's subprocesses are this program run again.
  `cef.Subprocess()` must come first in `main`. Chromium reads the arguments
  of the browser process as its own switches (for example, `-h` runs `man`), so
  it is given only `argv[0]`.
- **No zygote.** It always runs with `--no-zygote --no-sandbox`. Chromium's
  zygote forks without exec. A forked Go process loses its runtime's threads and
  dies, and then the GPU process fails with "GPU process launch failed:
  error_code=1002". On Linux, not having a zygote also means not having a
  sandbox.
- **Message pump.** The pump is external and runs on the UI thread, where
  `cef_initialize` ran.
  - CEF's `on_schedule_message_pump_work` becomes `App.Post(cef_do_message_loop_work)`
    after the delay it asks for.
  - There is also a 30 Hz fallback, as in cefclient.
  - An idle page costs about 1–2% CPU and draws no frames.
- **CPU frames.** `on_paint` delivers BGRA with dirty rectangles. They are
  converted into one RGBA buffer that is kept, then drawn with the new
  `Painter.Image` and `ImageData.UpdateRGBA`. The GLES backend uploads only the
  dirty rectangles (`glTexSubImage2D`) and builds no mipmaps for live images.
- **Shared textures (Linux).** With `shared_texture_enabled`,
  `on_accelerated_paint` gives a dmabuf. Its fd is duplicated, and at draw time
  inside `Painter.Custom` it is imported with
  `EGL_EXT_image_dma_buf_import` → `glEGLImageTargetTexture2DOES`. Here that
  dmabuf was 1 plane, BGRA, with modifier 0 (linear).
- **Input.** The WebView's pointer, wheel and keys become CEF's mouse, wheel
  and key events. Keys map to Windows VK codes, plus a CHAR event for text.
- **Popups.** These become `WebOpenRequested`, and no window is opened.

## Results (Linux; AMD Radeon 780M, radeonsi; CEF 150)

**Does it work?**
- Yes, on both paths.
- The corpus (12 self-written pages and 6 site snapshots) renders through the
  WebView. It matches headless Chrome except for:
  - scrollbars (the Chrome shots hide them);
  - text antialiasing, a 1–5% pixel difference on the self-written pages;
  - the colour scheme: headless Chrome followed the dark preference on MDN and GitHub.
- On HN, a click on a link navigated.
- Click, typing and Enter into a textarea worked.

**Shared textures.**
- They are supported and they work. The captured frame is byte-identical to
  the CPU path's.
- Caveat: CEF returns the buffer to its pool when the callback returns, and the
  spike imports it later, at draw time. A real version should import it inside
  `on_accelerated_paint`, which runs on the UI thread in `cef_do_message_loop_work`
  (the window's GL context would have to be current there, which is not
  checked), or it should copy.

**Scrolling the Wikipedia snapshot** (10 s, 40 px wheel steps every 16 ms, 1024×768):

| path | page frames/s | CPU, all processes | PSS | RSS (summed) |
|---|---|---|---|---|
| CPU (on_paint) | 37 | 21% of a core | 542 MB | 1120 MB |
| shared texture (dmabuf) | 37 | 16% of a core | 531 MB | 1109 MB |
| Basic engine, for scale | — | 1% | 167 MB | 219 MB |

- CEF uses 6 processes: browser, GPU, network, storage, renderer and one more
  utility process.
- Page frames per second run at about 0.65 of `windowless_frame_rate` (30 → 20,
  60 → 39, 120 → 77). Pumping CEF more often does not change this, so CEF's own
  off-screen frame pacing is the limit.
- The Wikipedia snapshot animates even when idle (43 frames/s).

**Size**

| part | size |
|---|---|
| libcef.so as shipped in "minimal" (with debug info) | 1.34 GB |
| libcef.so stripped | 249 MB (101 MB gzipped) |
| ANGLE and SwiftShader (libGLESv2, libEGL, libvk_swiftshader, libvulkan) | 35 MB |
| Resources | 77 MB, 49 MB of it locales |

That comes to about 300–360 MB on disk per platform, depending on the
locales, and about 140 MB compressed.

## WPE

- Not installed here: there are no `wpewebkit`, `libwpe` or `wpebackend-fdo`
  packages, and no `wpe-webkit-2.0` pkg-config.
- It was not prototyped, because installing system packages would have needed
  asking first.
- WPE is Linux-only, so a Mac still needs another engine.

## macOS (researched, not built)

**Bundle**
- macOS has no single-executable mode.
- The app needs `Contents/Frameworks/Chromium Embedded Framework.framework`
  and a helper app at `Contents/Frameworks/<app> Helper.app/Contents/MacOS/<app> Helper`.
  - The helper has its own Info.plist (LSUIElement, so it gets no dock icon).
  - Current CEF builds also ship `<app> Helper (GPU|Renderer|Plugin|Alerts).app`
    variants. These are not confirmed from the docs read here.
- Both the main executable and the helper must load the framework at run time:
  `cef_load_library` (CefScopedLibraryLoader `LoadInMain` / `LoadInHelper`).
  It cannot be linked with `-lcef`.
- `framework_dir_path` and `main_bundle_path` can point elsewhere.
  `locales_dir_path` is ignored.
- The helper can be a small Go or C program that calls `cef_execute_process`.
- `zeropoint-bundle` would need to assemble all of this.

**Frames**
- On the Mac, `cef_accelerated_paint_info_t` carries `shared_texture_io_surface`
  (an IOSurfaceRef), which is valid only during the callback.
- Our NSOpenGL 4.1 core renderer would bind it with
  `CGLTexImageIOSurface2D(ctx, GL_TEXTURE_RECTANGLE, GL_RGBA8, w, h, GL_BGRA, GL_UNSIGNED_INT_8_8_8_8_REV, surface, 0)`.
- It would draw it with a `sampler2DRect` shader. That needs unnormalised
  texel coordinates, so it needs its own program; the GLES one won't do.
- To keep the frame past the callback, take `IOSurfaceIncrementUseCount` and
  `CFRetain` on the surface, or blit into our own texture inside the callback.
- The CEF header comment still says shared textures are "Currently only
  supported on Windows (D3D11)", but the Mac struct has the IOSurface. That
  comment proved stale on Linux, where it works.
- The CPU `on_paint` path needs nothing new on the Mac.
- The macOS VM has no Metal (software GL). There, the CPU path is what would be
  measured.
