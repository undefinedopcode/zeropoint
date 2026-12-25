# Layout and rendering: a review

2026-12-24, at d16ab78. What the web engine's styling, layout and painting
look like after growing feature by feature, what that costs, and what to
change, in what order.

## In short

The overall shape is right and worth keeping: separate style and layout
packages, a page thread that hands the window a finished display list, and
one renderer for the toolkit and the web. No rewrite is needed.

The trouble is that the stages work on the **whole page or nothing**. Style
is the exception: it's already incremental. Everything after it isn't.

| Change to a 6,300-element page | Ours | Chrome |
|---|---|---|
| Text of one element | 57 ms | 0.3 ms |
| Width of one box | 54 ms | 0.4 ms |
| Append one element | 54 ms | 0.6 ms |
| Colour of one element | 5.6 ms | 0.01 ms |
| `transform` of one element | 3.8 ms | 0.07 ms |

(Mean of 20 changes, each followed by reading a style and a rectangle, so
the layout is forced. The page is generated: 900 results-like blocks.)

A page that changes something in every frame can't reach 60 fps at that
size, and a script that alternates changing and measuring stalls the page.

Recommended order: (1) keep the comparison rig, (2) one source of geometry,
(3) one place for invalidation, (4) incremental layout, (5) retained
painting. 4 has the biggest payoff; 2 and 3 make it safe.

## What there is

    DOM  ->  style  ->  build boxes  ->  layout  ->  record  ->  merge, GPU
    dirty    only       all of it       all of it   all in      whole
    bits     what's                                 view        window
             dirty

- **Style** (`web/internal/style`, 25k lines): invalidation sets, shared
  styles, `Styler.Compute` visits only what's marked. Good.
- **Boxes** (`layout.BuildWith`): the box tree is made afresh for every
  layout.
- **Layout** (`Layout.Run`): from the root each time. `Memo` keeps measured
  widths, and flex and grid items' heights, by a hash of each subtree, which
  stops the worst repeated measuring but not the walk.
- **Shortcut**: `Page.Restyle` swaps styles into the laid-out boxes when only
  painting changes. It either works for all the changes or the page is laid
  out.
- **Painting** (`painter`, `effects`, `decor`): walks the boxes in stacking
  order into a `render.List` of what's in view, on the page's thread.
- **Window**: puts the last list in its own, and draws it all.

## What's wrong

### 1. Any change to the tree lays out everything

`scriptDirty` sets `laidW = -1`, and `layoutDoc` then builds and lays out
the page. In a profile of the table above, layout itself is about 80% of the
time in `layoutDoc` and building boxes 16%; the garbage collector adds
another 27% of all CPU, much of it for the boxes thrown away.

The DOM already keeps `LayoutDirty` and `ChildLayoutDirty` marks up to date.
Nothing reads them.

The main obstacle is `place`: it turns positions relative to the parent into
document ones, in place. So a box that hasn't changed still can't be reused
if anything above it moved.

### 2. Any visible change records everything in view

There's one flag, `th.dirty`, for the page. A 20 px spinner has the whole
view recorded and the whole window drawn again. d16ab78 made that cheaper
(54% to 20% of a core on the test page) and free when the animation can't be
seen, but it's still the wrong unit.

### 3. Where a box is on screen is worked out in several places

Getting from a box to the view takes its transforms, scrolling, clips,
sticking and containing blocks. Each of these does that itself:

- `painter.frame` with `effects` (painting)
- `hitTurned` (hit testing)
- `rectWalk` (`getBoundingClientRect`)
- `Page.Moved` (scrolled and stuck offsets for scripts)
- `scriptEnv.seen` and `innerRect` (intersection observers)
- `painter.inReach` (new, culling)

They don't agree. Comparing pictures with and without the new culling found
three bugs within the hour: outlines escaping `overflow: clip`, contents
escaping `contain: paint`, and boxes under a rotated ancestor vanishing. All
three were in how one of these handled clips or transforms.

### 4. Invalidation is spread over the engine

What needs doing is said by many flags: `laidW = -1` (8 places), `imgGen`,
`paintGen`, `lateSheets`, `moving`, `animating`, `stepDue`, `domDirty`,
`sheetsDirty`, `th.dirty`, `rafReq`, `rects = nil`. `restyled()`, which only
means "wake up", is called in 87 places. Knowing whether a change is safe to
skip means knowing all of them.

This is where the recent CPU problems came from: animation frames running on
every wake, tasks counted as changes, and today's unseen animations and
multiplying ticks.

`Zero` carries it: about 200 lines of fields, from the scroll position to
the gamepads. `zero.go` appears in 99 commits this month, more than twice
any other file in these packages.

### 5. Form controls were drawn over the picture (fixed)

A page's text fields and buttons are the toolkit's own, painted by the
window after the page's picture. They were placed from a different moment
than the picture, so they juddered as the page scrolled, and they were on
top of everything: a fixed header didn't cover a field scrolled under it.

Both are fixed. A window frame takes one frame of the page, and picture,
controls, places and scrolling all come from it; and the picture keeps a
slot (`render.Slot`) where each control goes, which the window draws it
into, so it's covered, clipped, faded and turned with its box.

## What to do

### Step 1: keep the comparison rig (small)

Random pages, drawn two ways, compared by pixels. It's what makes the rest
safe. Move it from a scratch directory to `scripts/`, with a page of known
harmless differences (edges of blurred groups). Every later step adds its
own pair: old geometry against new, full layout against incremental.
`ZP_VERIFY_FRAMES` and `ZEROPOINT_LAYOUT_CHECK` are the same idea already.

### Step 2: one source of geometry (medium)

After layout, compute four small trees for the page: transforms, clips,
scrolls and effects. Each box points at its node in each. Then "where is
this box, and what clips it" is one function, and painting, hit testing,
`getBoundingClientRect`, intersection observers and culling all ask it.
Scrolling changes one node, rather than being applied on every walk.

Browsers settled on this design for the same reason. It fixes the class of
bug in 3, and step 5 can't be done well without it.

**Done 2026-12-24, without the trees** (`web/internal/layout/geometry.go`).
Step 4 came first and left each box knowing its parent, so where a box is on
screen is worked out by going up from it: columns, scrolling, transforms,
sticky and fixed positions, in one function (`painter.where`). Scripts,
ranges, observers, scroll snapping and scroll timelines all ask that, for one
element at a time, where they used to have maps of the whole page made after
each layout: measuring 8 elements a frame on the page of 900 results went from
14 ms to 0.3. Painting, the off-screen check and hit testing still go down the
tree by themselves; `TestShownWhereDrawn` compares the answers with what's
painted, on random pages, and `ZEROPOINT_LAYOUT_CHECK=1` compares them with
the whole-page maps. Known gap: what's positioned from outside a vertical
block it's in is painted turned about elsewhere.

### Step 3: one place for invalidation (medium)

- A `pipeline` type, taken out of `Zero`, that owns the stages and what each
  has pending: style, boxes, layout, geometry, painting.
- One way in: "this node needs this stage". A stage marks the later ones.
- `wake` becomes separate from "something changed" everywhere.
- `layoutDoc` becomes a list of stages. Today it builds and lays out in
  three places.

There's no change in behaviour here, so it can go in pieces.

**Begun 2026-12-25** (`web/zdue.go`). What a document needs that no node's
mark can say (its tree, its sheets, late sheets, a layout) is one set on the
document, and `layoutDoc` is what takes from it; `laidW = -1`, `domDirty`,
`sheetsDirty`, `lateSheets` and `paintGen` are gone. A wake no longer costs a
painted window either: a frame that's recorded and is just the last one is
dropped (`threadFrame`), so a call too many of `restyled()` costs a recording
at most.

**Done 2026-12-25.** `Zero.due` answers what a page still needs, all of it:
what was said (now with the fonts' flag), and what's found by comparing with
what the page was laid out for (`laidFor`: the view, its text system, the
images come). The frame, a script's question about a place and the
measuring of boxes off-screen each had a condition of their own for that.
`layoutDoc` is a list of stages: `takeNeeds`, then `restyleDoc`, or `turnTo`
(a new document), `styleDoc`, `lay` and `laidOut`. It can still lay out more
than once, but only where the page asks for it: container queries
(`settleContainers`) and scroll timelines (`settleProgress`). `moving` stays:
it says that frames are wanted, not that something's out of date. `TestDueAll`
goes through every need.

It found one fault: a hover style that a script's questions (a style, then a
place) had brought into the page wasn't shown till something else changed.

### Step 4: incremental layout (large)

In the order that pays soonest:

1. **Positions relative to the parent, kept.** `place` stops rewriting them;
   the document position comes from step 2.
2. **Keep the box tree.** Rebuild boxes only under `LayoutDirty` nodes.
   Anonymous boxes and counters are the awkward cases: rebuild from the
   nearest block container, and everything if a counter changes.
3. **Skip clean subtrees.** A block with the same constraints and nothing
   dirty in it keeps its result. Start at formatting context roots, where
   floats and margins can't leak in or out, then go finer.

A check mode does the full layout as well and compares every box. It should
be on in the tests, and stay.

On the test page, the target is under 3 ms for the first three rows.

**Done 2026-12-24** (`web/internal/layout/keep.go`). An element nothing
marked has the box it had, with all that's in it; a box asked for the same
layout again returns at once; and what hasn't moved isn't placed again. A box
keeps its positions relative to its parent beside those in the document, so
this didn't have to wait for step 2. Changing one paragraph of a page of 900
results went from 70 ms to 2.4. Pages with vertical writing modes are still
made afresh. `ZEROPOINT_LAYOUT_CHECK=1` and `TestKeptBoxes` compare every box
with a layout from nothing. What's still as big as the page: `Run`'s walks
for how far the content reaches, and what painting and scripts look up by box
or element, made again for each layout.

### Step 5: retained painting (large)

1. Keep each stacking context's piece of the display list, and record only
   those that changed. `List.Append` can already put one list in another.
2. Give animated `transform` and `opacity` their own textures. The renderer
   has `Layer.Keep` for this. Then a spinner costs no recording.
3. Draw only the damaged part of the window.

Do 1 first and measure. 2 and 3 may not be needed after it.

**Measured 2026-12-25: 1 isn't worth it.** Since steps 2 to 4 a recording
costs little: 0.25 to 0.65 ms on GitHub, the BBC, Hacker News and
Wikipedia's front page, and about 2 ms at worst. Merging and the rest after
it are under 0.1 ms. The worst ones weren't slow for drawing much, but for
two walks that keeping pieces of the list wouldn't have saved:

- `Page.Restyle` went through every box if a step touched a `::before` or a
  colour: 55% of each frame of Wikipedia's pulsing dot. It now goes to the
  element's own boxes (`generatedIn`, `redecorate`).
- Each layer worked out for itself, each frame, whether what it's in shows
  it: 40% of the Guardian's. What a box shows of what's in it is now worked
  out once a painting (`viewIn`).

| to record | before | after |
|---|---|---|
| a long Wikipedia article, its dot pulsing | 2.1 ms | 0.48 ms |
| the Guardian's front page | 1.6 ms | 0.94 ms |

The article left alone takes 15% of a core, from 28% (at 80 frames a second).
What keeping pieces could still save is under a millisecond a frame, for the
risk of showing a stale one.

**Nor are 2 and 3, by the same day's measurements.** With
`ZEROPOINT_FRAMETIME=1` each frame waits for the GPU and says where its time
went. A 1500x1000 window, something on the page always moving, on a Radeon
780M that stays at or near its lowest clock for this:

| ms a frame | building (and recording) | giving it to GL | the GPU |
|---|---|---|---|
| a spinner alone | 0.11 | 0.04 | 1.5 |
| a spinner on a page of text | 0.86 | 0.31 | 1.95 |
| the same under a blurred, fixed bar | 0.85 | 0.31 | 2.0 |
| a blurred block and 20 shadowed cards | 0.66 | 0.25 | 2.6 |
| a long Wikipedia article | 1.2 | 0.18 | 2.5 |

A frame at 60 Hz has 16.7 ms. The window with next to nothing on it takes
the GPU 1.5 ms, so drawing only what's damaged could save about one. On a
slower GPU, or a much bigger window, it may be worth measuring again.

`TestRestyledPages` compares pages restyled in place with ones laid out
afresh. It found old faults, now fixed: the colours of list markers, of the
"…" of a line cut short, of slotted text and in vertical text stayed as they
were when hovered; an underline didn't reach what splits an inline box; and
what's turned in something turned was left out where it did show.

## What not to do

- **Don't rewrite layout.** The conformance work is in its details, and
  those carry over: the algorithms don't change, only when they run.
- **Don't lay out in parallel.** It would hide the cost, not remove it.
- **Don't start with painting.** It's the more visible part, but layout is
  ten times the cost per change, and painting needs step 2 anyway.

## To decide

1. **Is it worth pausing conformance work for steps 1 to 4?** Steps 1 to 3
   can be mixed with it. Step 4 is better done in one go. (Decided: the
   conformance work is finished first.)

The build on the sobek engine, which doubled the work of every change that
touched scripts, went on 2026-12-24.

## Not covered

- **Memory.** A Google results page held about 1 GB of live heap. Around 30%
  was compiled JavaScript and 25% was setting up script environments (there's
  one for each frame). Layout held about 15%. That needs its own look.
- **What Google's page spends while loading.** In that profile scripts and
  garbage collection cost more than layout. So steps 1 to 5 will help such
  pages, but aren't a full answer to stalls while they load.
- The Metal renderer and text shaping were not reviewed.
