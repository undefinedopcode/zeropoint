# The page on its own thread

Status: steps 1 and 2 done; a prototype of 3 to 6 in `web/zthread.go`,
behind `ZeroOptions.Thread` (zpbrowse: `ZP_PAGE_THREAD=1`). The
prototype differs from the design below in these ways:

- The page records only the view, as it was painted before. The window
  doesn't scroll by itself. The wheel goes to the page, and runs in a
  long task's yields (on the page's thread), with the page recorded
  again as it was last laid out. So scrolling during a task works as it
  did unthreaded.
- Keys on the page are always "used" (Tab doesn't leave the page yet).
  A key in a form field goes to the control at once, and to the page
  after, except Tab. A `keydown`'s `preventDefault` can't stop the
  key, so Enter in a textarea that submits still types a newline.
- There are no sequence numbers on controls yet. A script that rewrites
  a field while someone types can lose keys.
- The context menu waits up to 150ms for the page; if the page is busy,
  there's no menu.
- `Zero` keeps its API: the window's calls post to the page or read the
  last frame. There's no separate `View` type yet.
- Hover and the cursor lag the page.

## Why

A page's scripts, styling and layout run on the window's thread today.
Whatever the page does, the window waits for it:

- A long task (a framework rendering, a results page inserting its
  placeholders) freezes the window. Since `zerowork.go`, a task yields
  every 16ms after its first 50ms. In a yield the window can scroll and
  paint, but it can't take keys, clicks or the console: it holds them
  for after the task.
- A layout a script forces (reading a box after changing the page) is
  a full styling and layout on the window's thread. On a heavy page one
  took 3.2s.
- The DevTools console is the window's too. On a slow page, what's typed
  into it waits for the page, and `ConsoleEval` itself runs on that
  thread. So the console is least usable when it's most needed.
- Painting reads the live page: its boxes, styles and DOM nodes. That's
  why painting in a yield can't lay out, and why form controls' places
  are only known after a paint (`Page.Placed`). The typing bug fixed in
  439ce01 came from that: a script's layout between frames left the
  controls nowhere.

The aim: the window never waits for the page. Scrolling, typing into
form fields, the address bar, the console and the window's own controls
stay live while a script runs. When a script runs too long, the window
can stop it.

## The shape of it

Each top-level page gets a goroutine of its own, the page thread. Its
iframes run on it too: they share the top page's event loop today, and
reach into each other synchronously.

The page thread owns everything a page is: the DOM, the script
environment, styles, layout, animations, the form fields' state, history
and loading. The window's thread owns what's on screen: the last frame
the page sent, the viewport's scroll position, and the toolkit's
controls.

The two meet in two places:

```
                     input, resize, scroll, begin-frame, console
  window thread  ───────────────────────────────────────────────▶  page thread
  (zp, toolkit)  ◀───────────────────────────────────────────────  (DOM, JS, layout)
                     committed frames, effects, state
```

1. **A mailbox to the page.** The window posts messages: input, resizes,
   scrolls, "begin a frame at t", navigation, console input. The page
   thread takes them between tasks, in order, as its event loop's task
   sources. Nothing the window does waits for an answer.

2. **A committed frame from the page.** After layout, the page thread
   records a `Frame` and hands it over by swapping an atomic pointer. The
   window paints and hit-tests only from the latest `Frame`. A `Frame` is
   immutable once committed, and holds no DOM nodes, boxes or styles. It
   has:
   - the display list (below), for the whole page, in page coordinates;
   - the scroll tree: the viewport's and every scroll container's
     extent, clip and offset, so the window can scroll them itself;
   - hit regions: links (with their URLs), text runs (for the cursor and
     selection start), form controls, and which areas have wheel or
     touch listeners;
   - the form controls and their places (`Controls()` reads them from
     here, so they're always where the frame drew them);
   - the cursor, title, URL, loading state, back/forward and effects
     (what `Update` fills today);
   - when the page next changes by itself (animations), and its own
     frame number.

The window keeps painting the last frame while the page is busy. A slow
page looks stuck in the same way a browser's does: it doesn't animate,
but it scrolls and the window works.

## The display list

The engine paints through a small part of `zp.Painter`: `Rect`, `Box`,
`Shadow`, `Clip`, `Within`, `Text`, `Line`, `Polyline`, `Image` and
`Size`/`Scale`/`Now`. `layout.Page.Paint` and the decorations in
`decor.go` take that as an interface, `layout.Canvas`. It has two
implementations:

- `zp.Painter`, as now (for the window thread, and tests), and
- a recorder, which appends each call to a list of ops: a rect, a box, a
  clip push/pop, an image by `*render.ImageSource`, a text run.

Replaying a list on the window thread is one `Painter` call per op, with
the viewport's scroll as a translation and the visible rectangle as a
clip. Ops outside it are skipped by a coarse index (ops grouped into
bands of the page's height).

Text is the hard part. Layout shapes text with the window's
`text.System`, and that isn't safe across threads: it holds the
shaper's caches and the glyph atlas. So:

- The page thread gets a `text.System` of its own, used only to shape
  and measure. It shares the window's font maps and face cache, read
  only: the faces are loaded once.
- A text op holds the shaped block. Glyph keys are (font face, glyph,
  size), and faces come from the shared cache. The window's
  `text.System` can then rasterize and place them into its atlas when it
  replays. Shaping happens once, on the page thread; rasterizing happens
  on the window's thread, as now.

Which keys are used for glyphs, and whether a `font.Font` is safe to
read from two threads, is the first thing to check (step 2).

Canvas (2D) pixels are copied into the frame at commit (double
buffered), as images are. Inline SVGs are recorded like the rest.

## Input

Input is the biggest change for the toolkit, because three calls answer
at once today:

| Call | Answers | After |
|---|---|---|
| `Key(e) bool` | whether the page used the key (if not, Tab moves the focus) | the window always sends keys on the page to the page. If a key wasn't used, the page sends it back as a `WebKeyUnused` effect, and the toolkit does what it would have done (moves the focus on, or runs the window's shortcut). |
| `Wheel(dx, dy) bool` | whether the page scrolled | the window scrolls the scroll tree itself, at once: the innermost container under the pointer that can move that way, then its ancestors. The page is told the new offsets and fires `scroll`. Wheel listeners are passive, as browsers make them by default. A frame's hit regions say where non-passive listeners are; there the window asks the page and waits one frame at most. |
| `ControlKey(id, e) bool` | whether the page used a key in a form field | a key in a field goes to the toolkit's control at once (typing never waits). The page gets the key and the field's new value as events. `keydown`'s `preventDefault` can't undo a key already typed. See "Form fields". |

`Pointer` and `ControlEvent` already return nothing. They become posts.
Hover feedback comes from the frame's hit regions on the window thread:
the cursor, and the link in the status line. `:hover` styles still wait
for the page.

`ContextMenu(t)` builds its menu from the frame's hit regions (the link,
image or selection under the pointer), so it opens at once too.

## Form fields

The window's controls (text inputs and areas, selects) hold what's being
typed, and the page holds the fields' values. With two threads, both
can change a value at once: someone typing, and a script setting
`value`. The rule that keeps typing from being lost:

- Every event the window sends for a control carries a sequence number,
  counting up per control.
- The page applies events in order. Each control in a frame carries the
  last sequence number the page had applied when the frame was recorded.
- The window takes a control's value (and caret) from a frame only if
  that number is the last one it sent. Otherwise the page hasn't caught
  up yet, and what's on screen is newer.

A script that rewrites the field on every key (autocomplete, formatting)
still wins once it has seen the latest key. In between, the window
doesn't jump back to older text. Focus moves (a script's `focus()`,
`FocusControl` today) carry the same number, so a stale request can't
take the focus away from where it's been put since.

## Frames, animations and `requestAnimationFrame`

The window drives frames as now: when it paints, it posts "begin a frame
at t" to the page. On that message, the page thread:

1. runs `requestAnimationFrame` callbacks,
2. ticks transitions and animations (`motionTick`),
3. styles and lays out what changed,
4. records and commits a `Frame`.

It commits at most once per begin-frame. If the page's last commit
hasn't been painted yet, the new one replaces it. The window asks for
another frame while the frame says something's moving, or while the
page has asked for one (`Notify`'s wake, as now).

While a task runs, no frames are begun. The shimmering placeholders
stop, and the window still scrolls and works. A later step (step 7) can
run opacity and transform animations on the window thread from the
frame, so they keep moving.

## The console and stopping scripts

`ConsoleEval` becomes a post. If the page is in a task, the console
shows that it's waiting for the page's script, with a **Stop** button.
Stop interrupts the runtime: `RequestInterrupt`/`interruptThrow` are
already atomic and safe from any thread. The console's lines are already
behind their own mutex (`consoleBuf`), so the DevTools read them without
waiting for the page.

The same Stop goes on the "script ran too long" status, and could be
offered by the window for any task over a second or so.

## The API for embedders

`*web.Zero` stays the page. A new `*web.View` is the window's side: it
implements `zp.WebControls` and `zp.WebMenu`, and holds the mailbox and
the latest frame. `NewZero` starts the page thread and returns a page
that has a view.

The calls embedders make (zpbrowse, webshot, PJ's web pane and quick
views) become posts that return at once: `Load`, `LoadHTML`, `Back`,
`Forward`, `Reload`, `Stop`, find and the reader view. What they read
comes from the latest frame or from mutex-held state: the URL, title,
console and timeline. `Close` posts a stop and waits for the page thread
to end. webshot's benchmarks need to wait for a quiet page, so they get
a `Settle` that waits for a commit with nothing pending.

`zp.WebWorker` and the yields (`App.yield`, `yieldTicks`) are no longer
needed for `web.Zero`. They can stay in the toolkit for other content
until nothing uses them.

## Tests

The suite calls into pages synchronously: `relayout`, `eval`, `Settle`,
`Controls` straight after a change. So the page thread is an interface
with two implementations:

- a goroutine with a mailbox (the real one), and
- inline: a post runs at once on the caller's goroutine.

Tests use the inline one, and nothing in them changes. A smaller set of
threaded tests runs real pages on real page threads under `-race`. That
set covers typing against a script that rewrites the field, scrolling
during a long task, the console during a long task, Stop, navigation
during a task, and closing during a task.

## Steps

Each step ships on its own and keeps the suite passing. Steps 1 to 4
are worth having even with one thread.

1. **Record, then replay, on one thread.** Add `layout.Canvas`, the
   recorder and the replayer. `Paint` records and replays at once.
   Check: every screenshot test the same, pixel for pixel. Control
   places come from the recording, so a layout that's never painted
   still has them (439ce01's fallback goes).
2. **Text shaped apart from drawing.** Give the page its own
   `text.System` for shaping, sharing faces. Text ops hold shaped
   blocks. Check: the same screenshots, and a `-race` test that shapes
   on one goroutine while another draws.
3. **Frames.** The page builds a `Frame` at the end of each update, and
   the window's calls (`Paint`, `Controls`, `Update`, hover, the context
   menu) read only the frame. Check: no UI-side code reads `*dom.Node`,
   `layout.Page` or `zeroDoc`. That can be enforced by putting the view
   in its own package that doesn't import them.
4. **Input as messages.** The mailbox, run inline: posts for every
   input; the window scrolls the scroll tree itself; `WebKeyUnused`;
   sequence numbers on controls. Toolkit changes: the effect, and
   `Key`/`Wheel` answering at once.
5. **The page thread.** Swap the inline mailbox for the goroutine in
   zpbrowse, webshot and PJ, behind a flag first
   (`ZP_PAGE_THREAD=1`). The threaded tests and `-race`. Then make it
   the default and remove the yields.
6. **The console and Stop**, as above.
7. **Later: animations on the window thread.** Opacity and transform
   animations and transitions on boxes that are their own layer run from
   the frame, so they keep moving while a task runs.

## Risks and open questions

- **Recording cost.** A frame records the whole page. On long pages
  that's more than painting the screen's worth. If it shows up, record
  per layer or per band, and keep the parts whose boxes didn't change.
  The restyle fast path already knows which those are.
- **Garbage.** The two threads still share one heap. On the slowest
  pages GC is about half the CPU, and a frame per commit adds to it.
  Ops go in reused slices, double buffered (the page records into the
  one the window isn't painting).
- **Fonts across threads.** Step 2 depends on faces being safe to read
  from two goroutines, and on glyph keys not being tied to one
  `text.System`. If they aren't, the fallback is to send text runs as
  strings and styles and shape them again on the window thread. That's
  slower, but still safe.
- **What the window can't know.** Hover styles, `:active`, and a
  `keydown` that prevents typing all lag the page, by a frame on a quick
  page and by the task on a slow one. Browsers behave the same.
- **Selection** stays the page's: dragging a selection on a busy page
  lags.
- **macOS.** The window thread is locked to the main thread. The page
  thread isn't, and never touches AppKit, Metal or GL, so nothing
  changes there.
- **Sobek.** Everything above the engine is shared, so both engines get
  the page thread.
