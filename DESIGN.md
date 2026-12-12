# zeropoint design

zeropoint is a GPU-rendered, declarative widget toolkit for Go with a polished,
modern look. Linux (Wayland) comes first; the structure keeps X11, Windows
and macOS reachable without rewrites.

This document records the decisions made so far, how the pieces fit, and
what comes next. Milestone 1 (below) is implemented.

## Decisions

### Own the toolkit; borrow from Gio rather than build on it

Gio was the obvious base. It solves the hard platform work well (Wayland,
X11, IME, clipboard, text shaping, several GPU backends), but three things
clash with zeropoint's goals:

1. **Programming model.** Gio is immediate mode: the app redraws the UI
   from code every frame. zeropoint wants a declared tree that persists between
   frames, with events on channels, and transitions (fades, smooth resizes)
   are far easier on retained nodes. On Gio we'd replace everything above
   its drawing commands anyway.
2. **Custom rendering is closed.** Gio's GPU layer is internal, so custom
   shaders (blur and backdrop effects, proper soft shadows,
   custom-rendered components) aren't possible.
3. **The renderer is built for arbitrary vector paths.** The UIs we want
   are almost all rounded rectangles, hairline borders, shadows and text.
   Zed's GPUI showed that a few instanced primitive kinds render these
   faster and more simply than a general path renderer, especially with
   thousands of glyphs per frame in terminal panes.

What we take instead:
- **go-text/typesetting** (also used by Gio and Fyne) for HarfBuzz-quality
  shaping and font fallback.
- **Gio's platform code** as a reference. It is MIT/Unlicense, so copying
  pieces (X11, IME, Win32/Cocoa later) is allowed.
- **puddle's layout engine**, a Go port of taffy (flexbox and grid).

### OpenGL ES 3.0 first, behind a narrow backend

GLES 3 through EGL is the quickest path to pixels on Linux, works on every
Mesa and proprietary driver, and covers what the primitive set needs
(instancing, `texelFetch`, R8 textures). The renderer sees only
`render.List`, so a Vulkan, Metal or wgpu backend means porting three small
shader pairs, not the toolkit. cgo is used; it is unavoidable for EGL and
`libwayland-client` (pure-Go Wayland can't hand EGL a `wl_display*`).

### zeropoint draws window borders by default

GNOME has no server-side decorations, so zeropoint has to draw its own borders
anyway, and drawing them is what makes the look consistent. Server-drawn
borders are an option (`WindowOptions.ServerDecorations`), negotiated via
xdg-decoration.

### Channels at the app boundary, one UI thread inside

The app's logic runs in its own goroutine, owns its state, and talks to
windows through values:

- `Window.Show(*El)` hands over an immutable element tree.
- `Window.Events()` is a channel of typed events (`Click`, `KeyPress`,
  `Resize`, `Focus`, `CloseRequest`).

Hover, press, transitions and window chrome are handled in the toolkit
with no round trip. The toolkit never blocks on the channel: it is
buffered (256), and when it is full, events are dropped with a one-time
warning. Everything native (Wayland, EGL, GL) runs on the main OS thread,
which `init` locks; other goroutines reach it only through `Show`,
`SetTitle`, `Close`, `NewWindow` and `App.Post`, which wake the loop
through an eventfd.

## Architecture

```
app code         zeropoint.Row/Col/Grid/Text… → Window.Show;  <-Window.Events()
─────────────────────────────────────────────────────────────────────────
zeropoint (public)    El trees · Style · widgets · theme · window chrome
                 retained nodes: reconcile → restyle → layout → paint
internal/layout  flexbox + grid (taffy port from puddle), physical pixels
internal/text    shaping + fallback (go-text), glyph raster, atlas packing
internal/text/freetype   FreeType rasterizer with fontconfig settings (cgo)
internal/icon            SVG path/document parsing, icon rasterizer and stroker
internal/render  List of Quad / Shadow / Glyph primitives + clips, Atlas
internal/gpu/gles   GLES 3 instanced pipelines, SDF shaders
internal/platform   backend-neutral events, Window interface, Frame
internal/platform/wayland   C shim (wl + xdg-shell + EGL + xkb) + Go side
```

### Frame pipeline

Per window, on the UI thread:

1. **Reconcile.** A new `El` tree (wrapped in zeropoint's chrome, itself built
   from ordinary elements) is matched against the retained `node` tree by
   position and `Key`, so hover and animation state survive updates.
2. **Restyle.** Each node's effective style is computed: base, plus
   `Hover`/`Active` modifiers, plus inherited text properties. Animation
   targets are set here, and text is shaped.
3. **Layout.** Styles become layout nodes in *physical* pixels, so the
   engine's rounding lands edges on device pixels at any fractional scale.
   Borders are laid out as padding.
4. **Paint.** Nodes emit shadows, quads and glyphs into a `render.List`.
   Each primitive carries its rounded clip, so a rounded panel clips its
   contents exactly without a stencil.
5. **Present.** The configure ack, window geometry, input region and
   viewport are set, the GL backend draws, and `eglSwapBuffers` commits
   everything atomically.

Steps 1–3 run only when something changed (new tree, hover or press,
scale, size). Animation frames repaint only.

### Rendering

Three primitive kinds, each one instanced draw per run in paint order:

- **Quad:** a rounded rectangle with per-corner radii, fill and an inside
  border. The fragment shader evaluates a rounded-box SDF; the inner edge
  is the same SDF offset by the border width, which gives the CSS inner
  radius `r - bw`.
- **Shadow:** Evan Wallace's closed-form gaussian-blurred rounded rect
  (erf along x, 4-tap integration along y). It's cheap, with no blur pass.
- **Glyph:** a coverage texel from an R8 atlas tinted by color. Glyphs sit
  on whole pixels, with 4 horizontal subpixel positions baked into the
  atlas.

All output is premultiplied alpha into an RGBA8 surface, so the
compositor blends the window's rounded corners and shadow over the
desktop.

### Text

`internal/text` shapes each line with HarfBuzz (go-text), splitting runs
by script and by which system font covers each rune (fontscan, which
indexes system fonts on first run and caches the index in
`~/.cache/fontscan`). Glyphs go into a 2048² shelf-packed RGBA atlas at
four horizontal subpixel offsets. When the atlas fills, glyphs are dropped
for that frame, and the atlas is cleared and repacked on the next.

Rasterizing is pluggable (`text.Rasterizer`):
- **FreeType** (`internal/text/freetype`, cgo, the default): it renders
  with the desktop's own fontconfig settings (antialiasing, hinting and
  hint style, subpixel order, LCD filter), loading the same font files
  go-text chose, so text matches other applications. `ZEROPOINT_TEXT=gray` or
  `lcd` forces a mode.
- **Built-in** (`x/image/vector`, pure Go, unhinted grayscale): used with
  `ZEROPOINT_TEXT=vector`, when FreeType can't start, and for any glyph
  FreeType can't draw.

Subpixel (LCD) glyphs carry red, green and blue coverage. GLES 3 has no
dual-source blending, so the renderer draws subpixel glyph batches four
times, with writes masked to one channel each (R, G, B, then alpha).
Subpixel text needs an opaque background and an unscaled surface; zeropoint
renders at the native buffer size, so the second holds.

Two small corrections apply to every rasterizer:
- **Light text:** blending happens in sRGB space, which thins light text
  on dark backgrounds. Coverage is raised to a power below 1 (0.6 for
  white), scaled by the text's luminance.
- **Monospace:** faces whose `iMW. 0` share an advance get whole-pixel
  advances, so every glyph renders at the same subpixel phase.

**Rich text.** `ShapeRich` shapes a text in runs of styles (weight,
italic, family, size): each run is segmented and shaped in its own fonts,
and go-text's line wrapper wraps all the runs' outputs as one paragraph.
Glyphs carry their run's size, and `Block.Starts` maps lines back to the
text. Plain text is the same code with one run. `RichText` builds on it:
spans' colours come from a per-cluster colour function when drawing, and
code grounds, strike lines and link underlines from `Line.Spans`.
`El.LineHeight` spreads lines (half the extra above, half below).

**Markdown** is its own package (`markdown`), so apps that don't show
documents don't link goldmark. `markdown.View` walks goldmark's tree
(CommonMark and GFM) into ordinary elements: RichText paragraphs and
headings (headings are `Anchor`s, GitHub's slugs), code blocks coloured
by a `Syntax` (`highlight.For`) as RichText in a sideways Scroll, lists,
quotes, tables as a Grid, and images through the app's loader. Links
send `LinkClicked` for the app; `#anchor` links scroll in place.

### Windows (Wayland)

- **Scaling:** fractional-scale-v1 + viewporter (buffer = round(surface ×
  scale)), with `preferred_buffer_scale` integer scaling as the fallback.
- **Frame pacing:** `wl_surface.frame` callbacks with swap interval 0, so
  hidden windows don't block the loop and nothing renders faster than the
  compositor shows.
- **Smooth resize:** a configure renders immediately at the new size,
  ignoring frame pacing, and acks in the same commit.
- **zeropoint-drawn borders:** a 24px transparent margin holds the shadow. The
  input region covers the frame plus an 8px resize band, and
  `set_window_geometry` excludes the margin. Margin, radius and shadow
  drop away when the window is maximized, tiled or fullscreen. The title
  bar uses `xdg_toplevel.move`, double-click maximizes, and right-click
  opens the compositor's window menu.
- **Cursors:** cursor-shape-v1.
- **Keyboard:** xkbcommon keymaps; key repeat is synthesized from
  `repeat_info`.

## Milestone 1: done

- [x] Wayland toplevel with EGL/GLES3, fractional scaling, frame pacing,
      transparent surface
- [x] zeropoint-drawn borders: rounded frame, shadow, title bar, min/max/close,
      move, edge/corner resize, window menu, inactive styling
- [x] SDF quads with per-corner radii and borders, soft shadows, rounded
      clips
- [x] Shaped text with system font fallback, subpixel glyph atlas
- [x] Flex and grid layout from puddle in physical pixels
- [x] Declarative `El` API, reconciliation with keys, hover/active styles,
      color/opacity transitions
- [x] Click / KeyPress / Resize / Focus / CloseRequest events on a channel
- [x] `cmd/zeropoint-demo`: a mock-up of a terminal multiplexer layout

Verified by running on KDE Plasma (Wayland, scale 1): rendering, text,
click → state → re-render, hover styles, a near-idle loop. Not yet
verified: fractional scales other than 1, window move/resize/maximize
by hand, key events, GNOME and wlroots compositors.

## Roadmap

**Milestone 2: interaction and widgets (done)**

Done:
- [x] Pointer capture and drags: `Draggable()` elements report `Drag`
      events (start/move/end past a 4px threshold) instead of clicks
- [x] `Split`: a draggable divider between two panes. The toolkit keeps
      the ratio across re-renders, reports `SplitChanged` after a drag, and
      adopts a new ratio when the app passes one
- [x] `Scroll`: wheel and touchpad scrolling (wheel steps animated over
      90ms, touchpad deltas followed directly), an overlay scrollbar that
      fades in on hover, thumb dragging, and nested scrolling that falls
      through to outer containers at the ends
- [x] `Stack` (a single-cell grid, so layers overlap without absolute
      positioning), `Enter` styles, `Translate`, `Inert` and
      `BlockClicks`, and on top of these `Modal`, which fades and slides
      in and out and closes on a backdrop click
- [x] Focus: `Focusable()`, `Focused` styles, Tab/Shift+Tab in tree
      order, Enter/Space click the focused element, `TrapFocus` (a
      modal's dialog traps focus and focuses its first control on open)
- [x] `TextInput`: single line, caret and selection by mouse (click,
      drag, double-click for a word, triple-click for everything) and
      keyboard (arrows, Ctrl word jumps, Home/End, Shift to extend,
      Ctrl+A), Ctrl+Backspace/Delete, a blinking caret,
      `Placeholder`, and `TextChanged`/`Submit` events. A late echo from
      the app never clobbers newer typing
- [x] Clipboard: copy, cut and paste via wl_data_device
- [x] Text quality: FreeType rendering with the desktop's fontconfig
      settings (including subpixel LCD), a light-text coverage
      correction, whole-pixel monospace advances, and `Theme.Font`
- [x] `El.Titlebar`: app content in the title bar; its empty parts still
      move the window
- [x] The chrome in pieces (chrome.go): `WindowControls(t, side)` places
      the window's buttons anywhere (a sidebar's header, a row of tabs),
      `El.DragsWindow` makes any element move the window like a title bar,
      and `El.OwnTitlebar` on the root drops the window's own title bar.
      Which buttons go on which side is `Window.SetButtonLayout`: the
      desktop's (`desktop.Appearance.Buttons`, from GNOME's button-layout,
      which Plasma mirrors) or the app's
- [x] Navigation and the Shell (nav.go, shell.go): a `Nav` (items,
      sections, the selected one) drawn by `Sidebar` (rows under section
      headings, dragged to reorder) or `NavTabs`, read back with
      `Nav.Event`; `SidebarToggle`, `SidebarShortcut`, `ContentToolbar`;
      `SidebarState` (open, width, the edge's drag with snap-to-close, a
      drawer on narrow windows); and `Shell`, which lays them out full
      height (macOS's) or inset under the toolbar, the Nav as tabs when
      the sidebar's closed, crossfading between arrangements
- [x] The Shell's smaller pieces (shellparts.go): `Rail` (the sidebar
      as icons with badges, which a Shell shows between
      `SidebarState.RailBreakpoint` and `Breakpoint`, or closed with
      `RailWhenClosed`); an inspector (`ShellOpts.Inspector`, a trailing
      `SidebarState`, with `InspectorToggle`); `OverflowToolbar` (items
      move into a "more" menu by priority as it narrows, measured with
      `ReportSize`); `MasterDetail` (side by side, or list then detail
      with a back button; the settings' narrow layout uses it); `InfoBar`
      and `EmptyState`; and the Shell's places for a `Toaster` (over the
      content, below the bars) and a `Palette` (over the window)
- [x] Settings as data (settingsview.go): `Setting` (page, section,
      label, description, keywords, value and default, its control from
      the value's type or the app's own) and `SettingsPage`, shown by
      `SettingsView`: the pages beside the page shown, a search across
      every page (`SettingsMatches`; results by page, the match marked),
      reset per setting and per page (the controls' own events with the
      defaults), Ctrl+F (`SettingsFind`), and on a narrow window the pages
      as a list you go into, with a back button. `SettingsState.Event`
      keeps the page and search
- [x] Smaller widgets: `FilterField` (an icon that slides open into a
      field, with `FilterState` and `FilterNav`); `Segmented` (equal
      choices, its highlight gliding; `Setting.Segmented` in settings);
      `Spinner` and `Skeleton`/`SkeletonText` (busy and loading; they
      breathe in place with reduced motion, and skeletons' light lines up
      across the window); `El.ContextMenu` (a menu the toolkit opens at
      a right click on the element or anything in it, or below it on
      Shift+F10 or the Menu key, and closes on a choice, Escape or a
      press elsewhere; `ContextMenuOpened` tells the app); `TreeView`
      (a `Tree` of `TreeItem`s drawn as an indented ListView with
      guides: chevrons and ← → open, close and move in and out, typing
      jumps, children can load when opened; `Tree.Event` and `Apply`);
      `Combobox` (a field with the app's suggestions below it while
      typing: ↓↑ pick, Enter or a click chooses, Tab takes the first,
      strict or free text); `Chip` (a filter that toggles, or a tag to
      remove) and `TokenInput` (typed words become chips: space, comma
      or Enter; Backspace and the ×s take them off; `TokensChanged`);
      `Disclosure` and `Accordion` (folding sections, one open at a
      time in an accordion, the rest gliding); `Details` (a section
      that folds by itself, as HTML's `<details>`: it keeps whether it's
      open, so the app needn't); `Breadcrumb` (links up a
      path, the middle under a "…" menu past a limit; `CrumbOf`), and
      `El.DropdownMenu` (a ContextMenu a click opens, below the
      element; `PullDown` is a button with one); menus the toolkit
      opens (a Select's, a dropdown, a context menu) open on the press,
      so dragging to an item and letting go chooses it, and in the
      macOS looks the chosen item blinks before its Click; `SubMenu`
      (an item whose menu opens beside it as the pointer rests on it,
      Right/Left from the keyboard); `El.HoverCard` (a card of elements after the pointer
      rests, kept while it's on the element or the card, a grace period
      to cross the gap; Escape closes it till the pointer leaves);
      `ShortcutSheet` (the app's shortcuts by group, searchable, for a
      Modal; `HelpFor` builds its list from []Shortcut, `ShortcutLabel`
      and `Kbd` write chords), and `Coachmark` (a ring on an element and
      a callout beside it, steps with Back/Skip/Next/Got it).
      `DataTable` (a `Table` the app keeps: a header that stays while
      the rows scroll, sorting by a header's click, columns sized by
      dragging their edges, rows picked singly or with Ctrl/Shift from
      the pointer or keys; only the rows in view, and a dozen either
      side, are built, so 100k rows cost what 50 do; `Table.Event` and
      `Apply`, the sort itself the app's).
      `CalendarView` and `DatePicker` (a `Calendar` the app keeps: a
      month, today ringed, Min/Max, the week's start from the locale
      by CLDR's table (`LocaleWeekStart`) or the app; arrows, Page
      Up/Down and Home/End move a day, week, month, the week's ends;
      the picker's popover takes the keyboard and closes on a pick;
      `Calendar.Event` and `Apply`), and `TimeInput` (24-hour parts
      that step with ↑↓ and the wheel, by a minute step, and take
      typed digits; `TimeChanged`).
      `$ZEROPOINT_POPUPS=off` keeps popovers in the window.
      The demo's Widgets page shows them
- [x] Headless tests: `window_test.go` drives the real
      reconcile/layout/paint/input path with a fake display (splits,
      scrolling, text input, focus and modals, drags, title bar content,
      transitions, popovers, tooltips, kinetic scrolling, IME)
- [x] Text editing: caret movement and deletion by grapheme cluster
      (go-text's segmenter), undo/redo (Ctrl+Z, Ctrl+Shift+Z, Ctrl+Y) that
      groups runs of typing and deleting, and `TextArea` for multi-line
      text (Up/Down keep the caret's column, Home/End work per line,
      Enter adds a line, Ctrl+Enter submits; it scrolls to follow the
      caret and with the wheel)
- [x] Overlays: `El.Popover(open, content)` floats content beside an
      element. It is placed below (or `PopoverSide`), flips when there's
      no room, stays inside the window, ignores the anchor's clip, and is
      hit-tested first. A press outside it or Escape sends `Dismiss`, and
      Up/Down move through its items. `Menu`, `MenuItem` and
      `MenuSeparator` are built on it. `El.Tooltip` shows a label after
      the pointer rests for 600ms, and at once if another tooltip was just
      shown
- [x] Scrolling: kinetic scrolling after a touchpad flick (wl_pointer
      axis_source/axis_stop, batched per pointer frame; the velocity
      decays exponentially with τ = 325ms), horizontal scrollbars with
      draggable thumbs, and Shift+wheel for sideways scrolling
- [x] Primary selection (zwp_primary_selection_v1): selecting text in an
      input publishes it, and middle-click pastes it at the pointer
- [x] IME (text-input-v3): the focused input tells the input method its
      surrounding text and caret rectangle. Compositions show inline and
      underlined, and commits and surrounding-text deletions are applied
      as edits. Tested headless, because no input method was running
      during development

- [x] Popups (xdg_popup): an open popover gets its own surface, which
      the compositor places beside the anchor (flipping and sliding it to
      stay on screen) and which may extend past the window. It holds a
      grab, so a click in another application dismisses it. The toolkit
      keeps a single coordinate space: the popup's tree is laid out and
      hit-tested where the compositor put it, in window coordinates, and
      painted into its own draw list shifted by a whole number of pixels
      to the popup's origin. Pointer events from the popup are shifted
      back. Moving the keyboard between the window and its popup isn't
      reported as a focus change. Popovers stay in the window where popups
      aren't available. Tooltips always stay in the window

Milestone 2 is complete. Known gaps: the input method serves only the
window's own surface, not text fields inside popups, and a popover's
fade-in can be partly over by the time the compositor places its popup.

**Milestone 3: polish (done)**
- [x] Text wrapping: paragraphs break at UAX #14 opportunities (go-text's
  `LineWrapper`) to the width layout gives them. Text measures as its
  longest word at min-content and its longest line at max-content, so it
  wraps inside rows and columns the way CSS text does. `NoWrap` keeps
  lines whole (terminal output, labels).
- [x] Ellipsis: `Ellipsis()` cuts a one-line label with "…" and lets it
  shrink to nothing in a row; `MaxLines(n)` clamps wrapped text.
- [x] Bidi display order: runs on a line are placed in visual order, so
  mixed Latin/Hebrew/Arabic text reads correctly. Caret movement and
  selection in RTL text are still logical-order (known gap).
- [x] `Scroll` scrolls vertically by default and its content is exactly the
  view's width (so text wraps to it); `ScrollAxes(true, true)` brings back
  sideways scrolling for wide content such as terminal output.
- [x] Layout transitions: `LayoutTransition(d)` animates W/H, min/max
  sizes, Gap and Grow. The style values animate (between values of one
  unit), not the resolved boxes, so window resizes never lag; each
  animated frame lays out again, with transitions stepped before layout.
  The demo's ◧ button slides the sidebar out this way.
- [x] `Scale(k)`: an element and its subtree drawn scaled about the centre
  (primitives added while painting it are scaled afterwards: rects, radii,
  borders, blurs, clips). Paint-only: hit testing keeps the unscaled
  boxes. Modals now fade and grow in (0.96 → 1) and shrink out. Glyphs
  are sampled bilinearly, which at whole-pixel placement is the texel
  exactly, so scaled text stays smooth mid-transition.
- [x] Group opacity: an element with children and Opacity < 1 is drawn
  into an offscreen layer at full opacity and composited at its opacity
  (CSS semantics), so a fading dialog's parts don't show through each
  other. The draw list carries layer begin/end batches; members stay in
  the shared instance arrays, and the backend switches targets (pooled
  FBO textures in 128px size buckets, a uOrigin uniform so members draw
  in window coordinates). A layer's extent is what its subtree drew
  (shadows grown by 3σ). Opaque and fully transparent elements, and
  leaves, take no layer, so layers exist only mid-fade.
- [x] Backdrop blur: `BackdropBlur(px)` blits the region behind the element
  (plus the blur's reach) from the current target, blurs it with a
  two-pass Gaussian (downsampled for wide blurs), and draws it back masked
  to the element's rounded box, before the element's background. It's
  emitted before the element's own layer, so a fading frosted surface
  still sees the window; inside a group it sees only the group, as in
  CSS. Modal backdrops blur lightly (4px).
  Known gaps: LCD text in a layer composites with a single alpha (fine
  over the layer's own opaque background, slightly off over transparent
  areas); the blur is redone whenever the window repaints.
- [x] Colour emoji: bitmap colour glyphs (CBDT/sbix PNG strikes, as
  Noto Color Emoji ships) are read through go-text, scaled to size
  (Catmull-Rom, minifying) into premultiplied RGBA, and flagged so the
  glyph shader draws their own colours (each LCD channel pass writes the
  same value). Font fallback is emoji-aware: runes with emoji
  presentation, or followed by VS16, prefer the `emoji` family; others
  stay with the text font (so ♥, ©, digits don't turn into emoji). Skin
  tones, flags and ZWJ sequences shape to single glyphs. Spaces are moved
  out of emoji-font runs (its space is far wider than text's).
  Known gaps: COLR/SVG vector colour fonts aren't drawn in colour (they
  fall back to their monochrome outlines); VS16 is tracked per paragraph
  and code point, not per occurrence.
- [x] Bidi editing: each rune knows its direction; the caret before a
  rune sits at its cluster's leading edge (right edge in right-to-left
  text), and the end of a line at the last rune's trailing edge. Clicks
  pick the nearest caret. Selections paint one piece per visual span
  (`Line.Spans`), so a range crossing a direction change is two or more
  highlights. Left/Right move visually: to the nearest boundary that way
  on the line, falling back to logical order to change lines. Runs are
  ordered by the bidi algorithm's L2 over levels that also nest numbers
  after right-to-left text ("مرحبا 123" shows as "123 مرحبا"), which
  go-text's own ordering misses.
  Known gaps: the paragraph direction is always left to right (no
  right-to-left base direction or right alignment yet); Ctrl+arrows move
  by words in logical order; embeddings deeper than numbers aren't
  modelled.
- [x] Icons: `Icon(img, size)` draws a monochrome vector icon in the
  foreground colour. `internal/icon` parses SVG path data (all commands,
  arcs included) and simple SVG documents (path, circle, ellipse, rect,
  line, polyline, polygon; fill, stroke, stroke-width, linecap, fill-rule),
  so line-icon-set SVGs paste in as they are. Its own scanline rasterizer
  (exact horizontal coverage, 16 sub-rows, nonzero and even-odd) fills
  paths; strokes become consistently wound quads plus round joins/caps,
  one nonzero fill, so overlaps union exactly. Masks are rasterized at the
  physical size, cached in the glyph atlas per (icon, size), and drawn as
  glyphs on whole pixels. A small built-in set (close, menu, plus, minus,
  check, chevrons, search, sidebar, columns, rows) and the window controls
  use it; `IconButton` takes an icon, `SymbolButton` a text symbol.
  Known gap: no stroke hinting, so thin strokes scaled off the pixel grid
  (24-unit icons at 16px) are slightly soft.
- [x] Style sheets: `ParseStyleSheet` reads CSS (type, `#id`, `.class`,
  `*`, `:hover`/`:active`/`:focus`, descendant and `>` combinators;
  `var()` with `:root` variables and the theme's as `--accent` etc.) and
  `Window.SetStyleSheet` applies it. Widgets carry classes (`button`,
  `primary`, `icon-button`, `input`, `textarea`, `modal`, `menu`,
  `menu-item`, `scroll`, `split`, `divider`, `tooltip`, `titlebar`, ...)
  and apps add their own with `Class`. The cascade: a widget's own style
  (snapshotted when its constructor returns), sheet rules by specificity
  and order, what the app set on the element afterwards (found by
  comparing with the snapshot, so it acts like an inline style), then
  state styles: the widget's, the sheet's, the app's. A sheet is compiled
  once per window and theme, and elements no rule matches take the old
  path. Unsupported selectors, properties and values are skipped and
  listed by `Check`; the demo's panes are styled by a sheet, and `-css`
  restyles the demo. Known gaps: no `:not`, attribute or sibling
  selectors, no `@media`, inherited properties come only from builder
  calls, and the app's settings are told apart by value, so an app
  setting a property to the widget's own default doesn't beat the sheet.

**Milestone 4: custom rendering and terminal panes (done)**
- [x] `Canvas(paint)`: an element drawn by a callback each paint, through
  a `Painter` in logical pixels from its content box, clipped to its
  padding box: `Rect`, `Box` (fill, border, radii), `Shadow`, `Line` and
  `Polyline` (antialiased, round caps: a segment mode of the quad shader,
  so lines batch with boxes), `Text` and `MeasureText` (shaped blocks are
  cached by the text system), `Icon`, `Clip`. `Animate()` asks for another
  frame, with `Now()` to animate by. `Click` now carries the position
  in the element, so canvases can hit-test what they draw. The demo's
  graph pane is a canvas.
- [x] Custom GL: `Painter.Custom(x, y, w, h, draw)` adds a
  `render.Custom` batch; the GLES backend sets the viewport and a scissor
  (the area within the clip, in the current target, so it works inside
  layers), calls draw with the framebuffer and both rects, then restores
  the state it relies on. Known gaps: rounded clips clip custom drawing to
  their bounding rectangle; polyline joins overlap (visible with
  translucent lines).
- [x] Terminal panes: `Terminal(theme, id, engine)` draws a `TermEngine`'s
  screen as a grid of monospace cells sized from its font, tells the engine
  its size, and sends it every key while focused (presses and releases,
  with the evdev scancode and unshifted keysym the platform now reports,
  for the kitty keyboard protocol); Ctrl+Shift+V pastes, Shift+PageUp/Down
  and the wheel scroll back. Engines copy changed rows into a plain Go
  `TermScreen`, so painting needs no locks or cgo; rows are cached as
  render primitives and rebuilt only when dirty (or when the glyph atlas
  is reset). Backgrounds, then shapes and decorations, then text are
  drawn across all rows, so overhanging glyphs aren't covered.
  Glyphs are fitted to the grid: the primary font's are drawn as
  designed, on the baseline; a fallback font's glyph whose ink overflows
  its cells (one, or two for wide characters) is shaped again smaller and
  its ink centred (ink, not metrics: symbol fonts have huge line gaps).
  Box drawing (U+2500–257F: light, heavy, double with proper joins,
  dashes, rounded corners, diagonals), block elements (U+2580–259F) and
  Powerline separators (U+E0B0–E0B3) are drawn as geometry, so they join
  from cell to cell in any font. Cursor: block (hollow when unfocused),
  bar or underline. `TerminalTitle` and `TerminalExited` events.
- [x] Terminal mouse: a press on a terminal captures the pointer until
  the release, and every press, drag, release and hover goes to the
  engine's `Mouse` with the cell and pixel position. The engine reports
  it to a program that asked (unless Shift is held), or selects text:
  the selection becomes the primary selection on release, the middle
  button pastes it, Ctrl+Shift+C copies it to the clipboard. Dragging
  past the top or bottom autoscrolls: the window sends ticks every 50ms
  while the engine asks. Selected cells are tinted toward the
  foreground over their own background.
- [x] `zeropoint/ghostty`: a `TermEngine` on libghostty-vt (Ghostty's VT
  library, as atlantis uses) with a PTY (creack/pty): output parsed on a
  reader goroutine, replies queued to a writer goroutine so parsing never
  blocks on the program, keys encoded by Ghostty's encoder (cursor-key
  modes, kitty protocol) from physical keys, bracketed paste, focus
  reports, wheel as arrow keys on the alternate screen. libghostty-vt is
  linked statically from the pinned Ghostty revision built with Zig, so
  the package is behind the `ghostty` build tag; `scripts/build.sh`
  (adapted from atlantis's) builds it once and prints the environment
  (`GHOSTTY_PREFIX` can point at another project's build of the same
  revision). With the tag, the demo's top pane is a real shell.
  Mouse: reports through Ghostty's encoder (X10, normal, button and
  any-motion tracking, SGR and other formats; the wheel as buttons 4/5),
  and selection through its gesture state machine (click and drag, a
  double click for words, a triple click for lines, Alt for a rectangle,
  autoscroll); copied text has soft wraps joined and trailing blanks
  trimmed.
  Known gaps: no italic faces, no cursor blink, no scrollbar; underline
  styles (double, curly) draw as single; the pointer stays an I-beam
  when a program has the mouse; no Shift+click to extend a selection;
  a full redraw of a large grid makes ~3 cgo calls per non-blank cell.
- [x] Batch merging: before drawing, `List.Merge` moves each quad,
  shadow and glyph into the nearest earlier batch of its kind when it
  overlaps nothing drawn in between (bounds within its clip, with blur
  and antialiasing margins), so the picture is unchanged; layers,
  backdrops and custom GL are barriers. Batches keep up to 8 rectangles
  for exact overlap tests, then their union; a primitive looks back at
  most 32 batches, and the reorder reuses scratch slices (no allocations
  a frame). The demo's window drew 49 batches a frame and now draws 9,
  with identical pixels; with subpixel text each glyph batch is four
  draws, so the saving is larger there.

Milestone 4 is complete.

**Later: other platforms**
- X11 (via Gio's code as reference), then Win32 + D3D11/GL, Cocoa + Metal
- The puddle bridge: the same `El` vocabulary rendered by puddle in a
  terminal or by zeropoint on the GPU

## Open questions

- **Element model sharing with puddle.** puddle's Go SDK builds similar
  trees (`Col`, `Button`, chained methods). Converging the two would let
  apps target TUI and GPU from one view function, at the cost of keeping
  the vocabularies in lockstep.
- **Event routing granularity.** One channel per window is simple. Per-
  element channels (`OnClick(ch)`) read nicely but risk leaks and
  ordering surprises. Revisit once there are more event types.
- **wgpu vs native backends** for Windows/macOS: one dependency and API,
  or per-platform backends sharing the shaders.

## Layout of the repository

```
app.go, window.go       App, event loop, Window, chrome, input handling
el.go, style.go         the element builder and style
canvas.go               Canvas and Painter
terminal.go             Terminal: grid painting, glyph fitting, box drawing
ghostty/                a TermEngine on libghostty-vt (build tag ghostty)
scripts/build.sh        builds libghostty-vt and the demo with terminals
node.go                 retained tree: reconcile, restyle, animate, layout, paint
events.go, theme.go, widgets.go
cmd/zeropoint-demo/          milestone 1 demo
stylesheet.go           style sheets: parsing, selectors, cascade
internal/css/           CSS syntax helpers and colours (from puddle)
internal/layout/        flex + grid (from puddle; extended for CSS: auto margins, reversed
                        directions, fit-content, minmax, implicit tracks, end placements)
markdown/               Markdown documents as elements (goldmark)
webview.go              WebView: a web engine's page as an element (WebContent); a page's
                        own controls over it (WebControls) and its context menu (WebMenu)
web/                    web engines behind one interface: Engine, Fetcher, History;
                        Zero, zeropoint's own engine; Basic, its first stand-in.
                        NetFetcher: redirects, gzip/deflate/brotli, a cookie jar
                        (CookieJar, public suffixes, saved under XDG), an HTTP cache
                        (HTTPCache: max-age, Expires, ETag/Last-Modified revalidation,
                        LRU), a limit per host; NewBrowserFetcher keeps both between
                        runs. Zero loads progressively (what's come shows after 300ms;
                        style sheets fetched at once, holding first paint 2.5s at most,
                        late ones applied when they come), restores scroll positions on
                        Back and Forward, follows <base> and meta refresh, and has a
                        reader view (Readability-style article finding). Scripts
                        (ZeroOptions.Scripts) run on zeropoint's own engine
                        (web/internal/js, pure Go; -tags sobek builds them on sobek,
                        the engine before it, for now): a DOM over the engine's own tree, events (capture,
                        bubble, on<type>, default actions a page can prevent), timers
                        and requestAnimationFrame on the frame clock, fetch and XHR
                        through the Fetcher (CORS, no files), localStorage per origin,
                        document.cookie; tasks run on the UI thread with 8ms a frame and
                        3s a task at most (5s for a script's or module's top level);
                        geometry read while only out-of-flow boxes changed lays out just
                        those (a chart's text measured off-screen), not the page.
                        Modules: graphs fetched whole off the UI thread (CORS, JS MIME
                        types) and linked there, import maps, dynamic import(),
                        import.meta, defer/async/nomodule. Custom elements: define,
                        upgrades (in document order, on insertion, on construction),
                        connected/disconnected/attributeChanged callbacks, :defined.
                        Shadow DOM: attachShadow and declarative <template
                        shadowrootmode>; style, layout, hit-testing and painting go by
                        the flat tree (a host's children are its shadow root's, a slot's
                        what's assigned to it, or its fallback). Each shadow tree's
                        sheets (and adoptedStyleSheets) apply in it only; :host(),
                        :host-context(), ::slotted() (flattened) and ::part() with
                        exportparts cross over, in the cascade's context order (inner
                        trees' normal rules lose to outer ones, their !important win).
                        Events are retargeted per listener, composed or not
                        (composedPath() hides closed trees); slotchange fires.
                        Inline <svg> draws through the SVG renderer as an image (its
                        attributes and own <style>, currentColor from its color). DOM errors are DOMExceptions; unhandled rejections
                        are logged. Intl is JS over locale data
                        that web/cmd/intlgen reads out of Chrome's Intl (ICU's CLDR:
                        symbols, patterns, names; 47 locales, 460KB gzipped, a
                        section parsed when first used), Go's zone database,
                        x/text collation and UAX #29 segmenting; the default locale
                        is the user's ($LANG, or NetFetcher.Languages), as are
                        navigator.languages and Accept-Language. TestIntlChrome
                        compares 9,000 cases with Chrome's results.
                        sobek (with -tags sobek) is carried in-tree (web/internal/sobek;
                        PATCHES.md lists the changes): async generators, regexp d and v flags,
                        WeakRef and FinalizationRegistry on Go weak pointers (callbacks
                        come as tasks), structuredClone (also history.state) in Go,
                        and "." under the i flag compiled as a class (regexp2 takes
                        ~13ms otherwise). The prelude adds Array.fromAsync. Missing:
                        Atomics and SharedArrayBuffer (no threads to share with).
                        Light scripting: apps built by script are Backend B's
                        (ScriptHeavy says which). Web fonts: @font-face (TTF, OTF,
                        WOFF, WOFF2) fetched for the families and unicode-ranges a page
                        uses, font-display's block, swap, fallback and optional; added
                        to text.System per range (AddFont, FontFace.Ranges limiting the
                        cmap). Motion: transitions and @keyframes animations run on the
                        frame clock (Styler.OnStyle reports style changes; animated
                        styles are swapped in per frame, paint-only changes restyled in
                        place), with transitionend and animation events; reduced motion
                        makes them instant. Speed: style sharing, an ancestor Bloom
                        filter; invalidation from the rules' selectors (the Styler is
                        the document's dom.Invalidator): a change restyles the element
                        and, by which attributes, classes and ids selectors read where,
                        its subtree or later siblings; children coming or going restyle
                        their parent, the siblings whose positions or + and ~ matches
                        change (only the nearest for :first-child, :last-child, +,
                        :nth-child(n)), and :has() anchors only when what came or went
                        could match the argument (a <body> attribute on GitHub: 21ms to
                        0.03ms; an append: 0.9ms to 0.1ms); memoized custom properties, width-only measuring and a
                        two-generation shaping cache (a 2MB Wikipedia page lays out in
                        ~140ms). Limits: elements 512 deep (deeper tags dropped), CSS
                        blocks and selector functions 32 deep, tables laid out once
                        each past 16 nested; TestWebNeverPanics, TestWebLimits and
                        fuzz targets (FuzzZeroPage, css and dom FuzzParse) keep it so
web/internal/dom/       the engine's mutable document, with style and layout dirty marks
                        (what else a change marks: an Invalidator's say), shadow trees
web/internal/css/       CSS tokens, sheets (nesting, layers, @media, @supports), selectors
web/internal/style/     the cascade and computed values in px; UA, quirks and SVG sheets
web/internal/woff/      WOFF and WOFF2 (brotli, glyf/loca transform) to sfnt
web/internal/layout/    box tree, block and inline layout (line boxes), floats, positioning,
                        flex and grid (on internal/layout), tables (auto and fixed,
                        spans, collapsed borders, captions), and painting by stacking
                        context (backgrounds, gradients, every border style, shadows,
                        opacity, filters, transforms, clip-path, masks, text decoration
                        and shadows; the app's theme for what pages leave unset);
                        paint-only restyles (Restyle), text places for selection and
                        find, and where form controls are painted (Placed)
web/internal/svg/       an SVG renderer for images: shapes, paths, gradients, clips,
                        use, styles (on internal/icon's canvas)
web/cmd/webstyle/       our computed styles and boxes beside Chrome's
internal/canvasx/       a Painter's list and text system, for the web engine
web/testdata/corpus/    self-written test pages, one per feature area
cmd/webshot/            renders a page with an engine to a PNG
scripts/webcorpus.sh    the corpus beside Chrome: snapshots, references, report, styles
highlight/              code colouring for editors and Markdown (chroma)
internal/text/          shaping, rasterization, atlas
internal/text/freetype/ FreeType + fontconfig rasterizer
internal/icon/          vector icons: SVG parsing, scanline rasterizer, strokes
internal/render/        primitives and draw list
internal/gpu/gles/      OpenGL ES 3 renderer
internal/platform/      backend-neutral types
internal/platform/wayland/   gp.c/gp.h shim, generated protocol glue,
                             protocols/*.xml + generate.sh
```

Building needs `libwayland-client`, `wayland-egl`, `EGL`, `GLESv2` and
`xkbcommon` development files (on Arch: `wayland`, `mesa`, `libxkbcommon`).
The protocol glue is committed; `go generate ./internal/platform/wayland`
regenerates it with `wayland-scanner`.
