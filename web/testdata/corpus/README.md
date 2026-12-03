# Web corpus

Self-written test pages for zeropoint's web engines, one per feature area,
in the order the engine is built: text, blocks, inline formatting, floats,
positioning, flexbox, grid, tables, forms, painting, values (custom
properties, `calc()`, units, `@media`, the cascade), a typical article,
flow's edge cases (margins collapsing, white space, breaking words,
lists), and more flexbox, grid and tables, written as a conformance suite:
small cases whose boxes we expect to match Chrome's (flex-basis, wrapping,
align-content, order, auto margins; grid areas, named lines, auto-fill,
minmax, auto placement; table widths, fixed layout, collapsed borders,
vertical-align, captions, spans, anonymous and inline tables), and more
painting (background layers, repeats and clips, gradients of each kind,
rounded and styled borders, shadows, filters, transforms, clip-path, text
decoration styles and shadows, object-fit), and shadow DOM (declarative
shadow roots: named, default and nested slots, fallback, `:host()`,
`:host-context()`, `::slotted()`, `::part()` and `exportparts`). The
layout package's Go tests check many of the same cases without Chrome.

`scripts/webcorpus.sh` renders them, and snapshots of a few real sites,
with Chrome (with and without scripts) and with an engine, side by side:

```sh
scripts/webcorpus.sh all /tmp/webcorpus zero    # then open /tmp/webcorpus/index.html
```

`scripts/webcorpus.sh styles DIR` compares the engine's computed styles
with Chrome's `getComputedStyle`, element by element, and its layout:
each element's border box with `getBoundingClientRect` (`web/cmd/webstyle`;
`-tol` sets how far off a box is listed).

The real sites' snapshots are saved locally only, never committed here.
