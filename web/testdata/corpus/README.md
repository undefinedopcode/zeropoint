# Web corpus

Self-written test pages for zeropoint's web engines, one per feature area,
in the order the engine is built: text, blocks, inline formatting, floats,
positioning, flexbox, grid, tables, forms, painting, values (custom
properties, `calc()`, units, `@media`, the cascade), a typical article,
and flow's edge cases (margins collapsing, white space, breaking words,
lists).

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
