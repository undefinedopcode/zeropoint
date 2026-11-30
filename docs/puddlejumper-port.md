# Porting PuddleJumper's terminal to zeropoint

An audit of `~/projects/puddlejumper` (the Qt Widgets app in `src-widgets/`;
VNC, RDP and web tabs left out), and what zeropoint needs to host a port of
its terminal functionality: in the toolkit, in the terminal widget and its
Ghostty engine, and in the app's session layer.

The short version:

- **The terminal engine gets simpler.** PuddleJumper runs on a patched
  qtermwidget (16+ patches), plus 2,300 lines that decode Ghostty snapshots
  and replay them as escape codes. zeropoint already runs on libghostty-vt.
  It already handles most of those patches, and it decodes snapshots
  straight into a terminal. Kitty graphics, OSC 8 links, OSC 52, the bell,
  notifications, cwd and progress all come from libghostty. The remaining
  work is drawing, and a few hooks.
- **The toolkit needs about a dozen more widgets.** Most can be composites
  of what exists. Three need new rendering:
  - textured images, for kitty graphics and icons;
  - live previews of other elements, for sidebar thumbnails;
  - edge fades, for the scrolling tab strip.
- **The session layer is mostly in atlantis already, in Go.** But it is all
  under `internal/`, so the first decision is how to share it (§5).

## 1. Toolkit: widgets

What the PuddleJumper UI uses, against what zeropoint has. "Composite" means
built from existing elements as a styled widget in zeropoint, with keyboard
and focus behaviour. "Core" means it needs new code below the element tree.

| Need | Used for | zeropoint today | Plan |
| --- | --- | --- | --- |
| Checkbox, switch | every settings page | **done**: `Checkbox`, `Switch` (`controls.go`) | `Toggled` event; Space toggles |
| Radio group | menus (group by, layout) | **done**: `RadioGroup`, `MenuCheck` | `Selected`; arrows choose |
| Select / combo box | font, cursor shape, contrast, scrollbar, kind | **done**: `Select` | the toolkit opens and closes the menu; the chosen option is ticked and focused; ↑↓ Enter Esc; typeahead |
| Number input (spin box) | font size 8–32 by 0.5, margins, scrollback, silence s | **done**: `NumberInput` with `.Suffix`, `.Special` | `ValueChanged`; steps by buttons, ↑↓/PgUp/PgDn and the wheel (while focused); typed values taken on Enter or blur, clamped and rounded; nonsense reverts |
| Slider | background opacity 30–100 % | **done**: `Slider` | drag or click the track, arrows/PgUp/PgDn/Home/End; `ValueChanged` with `Final` on release |
| Progress bar | program status (working) on cards | **done**: `ProgressBar` | — |
| Badge, pill, dot | host badges, status pills, unread dots, count pills | **done**: `Badge`, `Dot` | — |
| List with selection and keyboard navigation | settings sections, profiles, servers, palette results | **done**: `ListView` (`list.go`) | rows with a Key are items, others (headers) are passed over; ↑↓/PgUp/PgDn/Home/End send `Selected` and scroll the row into view; Enter and double click send `Activated`; one tab stop. `reveal` also keeps Tab focus in view |
| Drag-to-reorder | sidebar cards, tab strip | **done**: `Reorderable` (`reorder.go`) | a press becomes a drag after 4px: the item follows the pointer, the others make room; `Reordered{ID,Key,From,To}`; items settle from where they were dropped in the app's new order, or slide back |
| Collapsible group header | sidebar groups | **done**: `ListHeader` | `Toggled`; the app hides the group's rows |
| Tab strip | tabs along the top | **done**: `TabStrip` (`tabs.go`) | tabs share the width down to a minimum, then scroll with `EdgeFade`s (a new quad `Fade` in the renderer); `Selected`, `Closed` (× or middle click), right click `Click{ID: key}`, reorder; a ⌄ menu of all tabs; + button; the active tab is scrolled into view |
| Toolbar with split buttons | new tab ▾, screenshot ▾ | **done**: `SplitButton`, `MenuCheck` | the ▾ sends `Click{id.menu}` and carries the popover |
| Context menu at the pointer | tab, card and terminal menus | **done**: `PopoverAt` | a popup anchored at a point of the element (from `Click{ButtonRight}`); a press anywhere else dismisses. Terminals report right presses the program doesn't take as `Click` |
| Command palette / prompt | Ctrl+Shift+A, Rex prompts (input, pick, multi-pick) | **done**: `Palette` (`palette.go`) | the field keeps focus while ↑↓ move the list; query words in bold; Enter/click `Activated`, Ctrl+Enter `Submit`; tick circles for checkable items; hint footer; Esc and the backdrop send `Click` |
| Message box | confirmations (quit with programs running), errors | **done**: `MessageBox` (`dialogs.go`), `DangerButton` | Esc now cancels any `Modal` (as a backdrop click); `AutoFocus` picks the default button |
| Scheme gallery card | Colours page | **done**: `SchemeCard`, `ColorScheme` (`scheme.go`) | a composite: sample prompt and listing in the scheme's colors, its 16 swatches, a selection ring |
| Colour picker | scheme editor's 18 swatches | **done**: `ColorPicker`, `ColorWell` (`picker.go`) | saturation/value square and hue bar from linear fades (`FadeToward`), a hex field, swatches; `ColorChanged` (Final on release); keeps the hue through greys. `ParseHex`, `Color.Hex`, `HSV` |
| Status bar with links | screenshot "Save…", project file notice | **done**: `Link` | a new `Underline` text style |
| Image | kitty graphics, scheme previews, about logo | **done**: `Image`, `ImageData` (`image.go`); `render.Image` (`KindImage`) | GL textures cached per source and re-uploaded on `Set`, mipmapped, dropped after 120 unused frames; source sub-rectangles (for kitty); `FitContain`/`FitCover`/`FitFill`; keeps the aspect ratio given one side; `Radius` rounds it |
| Live preview of another element | sidebar thumbnails of every tab, hidden ones too | `TerminalPreview` | **done** (§2) |
| Frameless rounded popups with shadows | palette, prompts | done (popovers, `Modal`, box shadows) | — |
| Tooltips | everywhere | done (`Tooltip`) | rich text not needed beyond two lines |
| Text area (YAML editor) | Save Workspace As | `TextArea` | done (monospace via `Mono`) |

None of the screens need animations, a font dialog or a key-sequence
editor. Fonts are a select of monospace families, which needs
fontconfig's list of fixed-pitch families from the text system: small.

## 2. Toolkit: rendering and platform

- **Textured images** (`render.KindImage`) — **done**. An image primitive is an RGBA
  texture (by id plus generation, uploaded once and cached), a source rect,
  a destination rect, opacity and clip. The GLES backend needs a texture
  cache with eviction. It serves kitty graphics, an `Image` element, and
  thumbnails if those are textures.
- **Live previews** — **done**. `TerminalPreview(theme, engine)` is a live
  thumbnail of the `Terminal` showing that engine in the same window, hidden
  or not. It reads the terminal's screen, so it does no engine work and
  resizes nothing. It draws a minimap: backgrounds as they are, text as bars
  in its colours, images scaled, and the margin in a full-screen program's
  background. At thumbnail size glyphs would be unreadable and fill the
  atlas. It rebuilds only when the screen changes. Every terminal in the
  tree now syncs each frame before painting, whether it's shown or not, so
  one in a hidden tab still reports its bell, notifications, title and exit.
  A general "mirror this subtree" through render-to-texture can wait.
- **Edge fade on scroll containers** — **done** (already there):
  `EdgeFade(px, color)` on a `Scroll`, which `TabStrip` uses.
- **Drag and drop from other apps** — **done** (receiving). The Wayland
  layer accepts `text/uri-list` or text, asks for a copy, and reads the
  drop like a clipboard paste. `Droppable(DropFiles|DropText)` makes an
  element a drop target: it's ringed in the accent colour while a drag is
  over it, and gets `Dropped{ID, Files, Text, X, Y}`. File URIs become
  paths. A `Terminal` takes drops itself, typing files as shell-quoted
  paths (or the text) and taking focus; `DropPaste(false)` leaves them to
  the app (Rex uploads). Dropping themes on the gallery is a `Droppable`
  in the app. Dragging out of the app isn't supported.
- **Clipboard images** — **done**. `App.SetClipboardData(mime, data)`
  offers one type (`image/png`). New public `App.SetClipboard(text)` and
  `App.Clipboard()`, which is safe from app goroutines. Selections now use
  the keyboard-enter serial too, so a focused window can set the clipboard
  before any press. Checked with `wl-paste -t image/png`.
- **Desktop notifications** — **done** (package `desktop`, godbus).
  `Notify(Notification{App, Icon, Title, Body, Replaces, Actions, Urgency,
  Timeout, DesktopEntry})` returns the ID, `CloseNotification(id)`, and
  `WatchNotifications(f)` reports `ActionInvoked` and `NotificationClosed`.
  Checked live against Plasma: show, replace, close.
- **Desktop colours** — **done** (`desktop`). `ReadAppearance()` and
  `WatchAppearance(f)` read the settings portal: `color-scheme`,
  `accent-color`, `contrast`. `Appearance.Theme(base)` puts the accent in a
  theme, and `schemes.System(theme)` makes the terminal scheme from it. Left:
  a light toolkit theme for `Light`.
- **File dialogs** — **done** (`desktop`). `OpenFiles(ctx, FileDialog)` and
  `SaveFile` go through the file chooser portal, with filters, folder, name,
  multiple and directory options. They block until the user chooses;
  `ErrCancelled` means the dialog was closed. Left: a parent window handle
  (xdg-foreign), so the dialog is modal to its window. Not yet checked with
  a real dialog.
- **Attention** — **done**. `Window.RequestAttention()` asks through
  `xdg_activation_v1` (a token made without an input serial, so the
  compositor marks the window rather than focusing it); it does nothing
  while the window is focused. A launcher's `$XDG_ACTIVATION_TOKEN` focuses
  the new window and isn't passed on to programs it starts.
- **Window state** — **done**. The `WindowState{Maximized, Fullscreen, W, H}`
  event (W, H: the size to restore) is for the app to save;
  `WindowOptions.Maximized` and `Width`/`Height` restore it. Minimum size
  was already there.
- **Offscreen capture** — **done**. `Window.Capture(id)` reads the
  element's box back after the next frame (`glReadPixels`, rows flipped,
  premultiplied RGBA) and sends `Captured{ID, Image, Scale}`. Cell-snapped
  regions are the app's to crop. Checked live: terminal → PNG → clipboard.

## 3. The terminal widget and Ghostty engine

zeropoint's `Terminal` + `ghostty` already have:
- the cell grid, glyph fallback fitting, and box/block/Powerline geometry;
- key encoding (including the kitty keyboard protocol), bracketed paste,
  focus reports, mouse reporting, selection (word, line, rectangle,
  autoscroll), copy, primary selection;
- wheel and Shift+PgUp scrollback, titles, exit.

Beyond that:

| Feature | PuddleJumper | Where it comes from in zeropoint |
| --- | --- | --- |
| **Kitty graphics** — **done** | ~1,050 lines in qtermwidget: all mediums and formats, placements, z layers, Unicode placeholders, animation | libghostty-vt implements the protocol and storage; `ghostty/kitty.go` copies the render state's placements into `TermScreen.Images` (`TermImage`: an `ImageData` per image, refreshed when its generation changes, source and destination rects, layer, z), and the terminal draws them in three layers (under backgrounds, under text, over text) with `KindImage`, clipped to the grid. PNGs decode through `image/png` (`SysSetDecodePng`); RGB, RGBA, grey and grey+alpha convert to premultiplied RGBA. Animation: `AdvanceAnimations` each update, with `TermScreen.Wake` scheduling the next frame. The file, temp-file and shared-memory mediums are on, with a 320 MB store. Unicode placeholders work (their cells draw no glyphs). The program now starts after the first `Resize`, so the PTY reports pixel sizes from the start (`kitten icat` checks at once). Checked with `kitten icat`: PNG, JPEG, an animated GIF, `--place`, `--unicode-placeholder`. Left: PuddleJumper's own file safety rules for the file medium, if stricter than libghostty's. |
| Hyperlinks — **done** | regex URL detection only (OSC 8 unsupported); Ctrl+click opens; menu Open/Copy Link | `termlink.go`: OSC 8 cells are marked `TermLink` and resolved with `TermEngine.LinkAt` (`GridRef.HyperlinkURI`); plain URLs (http, https, ftp, file, mailto) are found in the row text, trimming trailing punctuation and unbalanced brackets. Holding Ctrl over a link underlines it in the accent colour with a pointer cursor; Ctrl+click sends `TerminalLink` (the program doesn't get the click), and a right click over one sends `TerminalLink` before the context menu's `Click`, for Open/Copy Link. Links wrapped across rows are found only on their own row. |
| Search — **done** (no regex) | bar at the pane bottom: case, regex, highlight all, next/previous | `ghostty/search.go`: `Find(query, FindOptions{CaseSensitive, CurrentOnly})`, `FindNext`/`FindPrevious` on the engine (the app owns it). libghostty searches the history a little each `Update`, so it never stalls a frame; case-sensitive keeps the matches whose text matches exactly. Matches in view are marked `TermMatch`/`TermMatchCurrent` (a tint keeping the text colour; the selected one solid yellow); `TermScreen.Search` has the count and index, sent as `TerminalSearch`. `SearchBar` (`termsearch.go`): field (focused when it appears), "3 of 12"/"No matches", case toggle, up/down, close; Enter/Shift+Enter step, Escape closes. Left: regex (libghostty matches literal text only; it would need our own pass over the history). |
| Scrollbar — **done** | hidden/left/right, only with history, never on alternate screen | `termbar.go`: `TermScreen.Scroll` from `Terminal.Scrollbar()`; an overlay thumb like the toolkit's scroll views, shown for a second after the view moves (not when output just follows the bottom), when the pointer is near the edge, or while held. Drag it, or press the track to jump there. `Scrollbar(TermBarRight/Left/Hidden)`. None on the alternate screen (no history). |
| Cursor — **done** | shape and blink settings; DECSCUSR | shape from the program; blink as the program asks (`TermCursor.Blink`), or `CursorBlink(TermBlinkOn/Off)`; 600 ms phases, only while focused, restarting solid when the cursor moves or a key is typed. |
| Bell — **done** | ignored (signal not connected) | `TerminalBell` event (mark the tab); `VisualBell(true)` flashes the terminal. |
| Activity / silence | dots on background tabs; silence after N s | app level: the engine's wake marks output; a timer for silence |
| Minimum contrast — **done** | lifts low-contrast colours, keeping hue (3:1, 4.5:1) | `MinContrast(ratio)`: each cell's text is moved toward white or black just enough to reach the WCAG ratio against its background, keeping its hue (`Color.Contrast`). Per cell, so true colour too. |
| Background opacity — **done** | cell background alpha (no real see-through) | `BgOpacity(a)`: the default background at alpha, real translucency over a translucent window; cells with their own colour stay solid. |
| Fonts — **done** | family, size 0.5 pt steps, line spacing, bold-as-bright, italic | `LineSpacing(f)` (taller cells, text centred); `BoldBright(true)` (the engine maps bold palette 0–7 to 8–15, from the cell's palette index); italic and bold italic from the family's own faces (`text.Style.Italic`; a family without one stays upright). |
| Colour schemes — **done** (no editor) | Konsole `.colorscheme` (20 roles), 20+ bundled, editor, Ghostty/Konsole import, System scheme from the desktop | `TermColors` (defaults, cursor, 16 colours, bold-as-bright) via `SetColors`; `Scheme(cs)` on the Terminal, with the scheme's selection colour. Package `schemes`: `Parse` (Konsole or Ghostty, told apart), `ParseKonsole`, `ParseGhostty` (cursor and selection kept), `WriteKonsole`, `Builtin`/`Named` (21 bundled, the MIT and Apache ones, files verbatim with their headers), `System(theme)` (PuddleJumper's OKLCH derivation, from the toolkit theme). Left: the editor UI (app level, from the widgets). |
| Margin follows the app — **done** | the margin takes a full-screen program's background | when 80% of the edge cells share a background of their own, the padding takes it (`MarginFollows(false)` to stop). |
| Copy/paste — **done** | multi-line paste confirmation, trim trailing newlines, CR conversion | `PasteTrim`, `PasteConfirm` (multi-line pastes become `TerminalPaste` for the app to confirm and paste); newline conversion and bracketed paste are libghostty's `PasteEncode`. |
| OSC 52 / 5522 clipboard — **done** | writes allowed (status bar notice), reads refused | plain-text writes set the clipboard (or primary) and send `TerminalClipboard` for the notice; `ClipboardWrite(false)` leaves it to the app (`Set` false). Reads are refused. |
| Desktop notifications from programs — **done** (event) | OSC 9 / 777 | `TerminalNotify{Title, Body}`; showing it is the platform work (§5). |
| cwd (OSC 7) — **done** | new splits start there; saving | `TerminalCwd{Dir}` (the path from the `file://` URL, unescaped); `Terminal.Cwd()` reads `/proc/<pid>/cwd` of the foreground job (or the shell) for shells that don't send OSC 7. |
| Program status (OSC 7501) and ConEmu progress (OSC 9;4) — **done** (events) | card colours, notifications, inbox, "next tab needing you" | libghostty parses both: `TerminalStatus{Record, State, Kind, Progress, App, Title, Message}` and `TerminalProgress{State, Percent}`. Keeping the records (the protocol's rules) is app work. |
| Program resume (OSC 7577) — **done** (protocol; trust is the app's) | signed with a per-pane token; trust rules | `termresume.go`: `NewResumeToken`, `ParseResume` (PuddleJumper's checks: SHA-256 mac in constant time, 60 s window, keys and values, argv and cwd rules, `need`). The ghostty engine puts `OSC7577_TOKEN` in the environment (`Options.ResumeToken` to keep one across a restore, `NoResume` to turn it off) and sends authentic reports as `TerminalResume` (set, clear, reject). Trust rules: atlantis `pkg/resume`; the record per owner pid is the app's. Also `TerminalReset` (ESC c) and `TerminalOSC` for OSCs nothing handles. |
| Prompt marks (OSC 133) — **done** (events) | clear status at the prompt; time resume | `TerminalPrompt{Step, ExitCode, HasExit}`: prompt shown, input, command running, ended (primary prompts only). |
| Foreground process — **done** (engine) | quit warning, card titles, status owner | `Terminal.ForegroundPid()` (TIOCGPGRP) and `Pid()`; names from atlantis `pkg/proc`. |
| Feeding without a PTY — **done** (engine) | tmux and Rex panes: fixed size, queries off, redraw feed | `Options.Source`: an `io.Reader` (output) and `io.Writer` (input) with `Resize(cols, rows, w, h)` and `Close`; `io.EOF` is the program exiting (`SourceExit` for its code). `NoReplies` drops answers to queries for servers that answer them. A fixed size is the app's (size the element); the tmux and Rex clients that implement `Source` are app work. |
| Rex snapshots | 2,300 lines to decode and replay into qtermwidget | `gt.NewSnapshotDecoder` → a `*gt.Terminal` directly; the engine adopts it |
| Screenshots | region (cell-snapped, Shift for pixels) or whole pane, to clipboard; Save… | offscreen capture (§2) + an overlay composite |
| Save output — **done** (engine) | full scrollback as text | `Terminal.Text()`: the screen and history, wrapped lines joined. |
| Zoom | Ctrl+= / − / 0, global font size | app level |
| Drop files | typed as quoted paths | drag and drop (§2) |

## 4. App: panes, tabs, workspaces

These are app code, built on toolkit pieces:
- **Splits:** nested `Split`s. zeropoint's `Split` is two panes with a
  ratio, so a tree of them works. A configurable gap is needed, and for
  tmux and Rex, splits sized in whole cells.
- **Pane cards:** a rounded panel, a title strip (program · dir) and hover
  buttons.
- **Rex only:** floating panes, which are a `Stack` with draggable,
  resizable panels.
- **Workspaces:** sets of tabs, colours and unseen-output dots.
- **Workspace files** (smug YAML plus extensions, trust prompts) and
  session restore (JSON).
- **Profiles** with inheritance; settings storage.

A new app can store its settings as plain JSON or TOML. Reading
PuddleJumper's `QSettings` INI once, to migrate, is about 100 lines.

## 5. Sessions: what exists in Go

From atlantis (`github.com/undefinedopcode/atlantis`, every package under
`internal/`):

| Component | atlantis | Work |
| --- | --- | --- |
| Rex control channel (WebSocket JSON) | `internal/client` (hello at revision 18) | raise to revision 27; add `reconnect_token`, `idempotency_key` resends keyed by `instance_id`, and the `rex.as.ACCOUNT` subprotocol (~150 lines) |
| Addresses (`http(s)`, `unix:`, `npipe:`), local dialing | `internal/client` | done; certificate pinning (~100) |
| SSH-key, certificate and proxy-command sign-in | `internal/client/sshlogin.go`, `sshcert.go`, `authcmd.go`, `internal/sshauth` | reuse |
| OIDC (PKCE, loopback redirect, refresh token in a keychain) | server side only | port (~300 + a keychain library) |
| Data channel (`rex.data.terminal.v1`: tickets, resume tokens, grace) | server side only | port (~250) |
| Output stream markers (`ESC _ rex1;nonce;json`) | none | port (~120) |
| Snapshot decode + replay | — | **drop**: libghostty decodes snapshots |
| Session model (view, layout, events, offline and reconnect backoff) | `internal/model` (types) | port the logic (~1,000) |
| Keymap lookup (sequences, modes) | `internal/config/keys.go` (spelling) | port the lookup (~200) |
| File copy (PAX tar over `rex.data.bytes.v1`) | server side only | port (~400, `archive/tar`) |
| Local PTY, ConPTY, foreground process, proc info | `internal/term`, `internal/proc` | reuse |
| tmux control mode | `internal/tmuximport` (layout parser) | port the client (~400) and the window/pane mapping (~500) |
| Workspace files | none | port (~600, `yaml.v3`) |
| Via (OSC 6522 native views) | none | optional; and interesting here: a Via frame is a widget tree, which zeropoint can draw natively |

**Decision needed: how the port gets atlantis's packages.** Go won't import
`internal/` from another module. The options:
- move the shared ones to `pkg/` in atlantis (client, sshauth, proc, term,
  model, tmuximport, resume, config/keys);
- build the app inside the atlantis module (it is a Rex client, so this is
  plausible);
- vendor copies.

The first keeps one implementation of the protocol, so the server and
clients can't drift.

## 6. A suggested order

1. **Toolkit widgets**: checkbox and switch, select, number input, slider,
   list view, palette/prompt, message box, context menu at a point,
   progress, pills. Then the demo's settings page as their test bed.
2. **Images**: `KindImage` and the texture cache, an `Image` element,
   then kitty graphics in the terminal (the engine's placements, three
   layers, animation, the PNG callback).
3. **Terminal gaps**:
   - Scrollbar, search, hyperlinks, cursor blink, bell.
   - Clipboard writes, notifications, cwd, OSC 7501/7577/133 hooks.
   - Colour schemes and minimum contrast.
   - Line spacing, translucency.
   - Paste safety, screenshots.
   - The PTY-less engine for tmux and Rex.
4. **App skeleton** (a new `cmd/` or repo):
   - Tabs, splits and pane cards; the thumbnail sidebar with
     `TerminalPreview`, groups and reorder.
   - The tab strip, the toolbar, the status bar.
   - The command palette, settings, profiles, workspaces, restore.
5. **Sessions**: local first; then Rex via atlantis's client (after the
   `pkg/` move); then tmux control mode.
6. **Platform**:
   - Drag and drop.
   - D-Bus notifications and portals (settings, file chooser).
   - Attention.
   - Clipboard images.
