# Web corpus

Self-written test pages for zeropoint's web engines, one per feature area,
in the order the engine is built: text, blocks, inline formatting, floats,
positioning, flexbox, grid, tables, forms, painting, values (custom
properties, `calc()`, units, `@media`, the cascade), and a typical article.

`scripts/webcorpus.sh` renders them, and snapshots of a few real sites,
with Chrome (with and without scripts) and with an engine, side by side:

```sh
scripts/webcorpus.sh all /tmp/webcorpus basic   # then open /tmp/webcorpus/index.html
```

`scripts/webcorpus.sh styles DIR` compares the engine's computed styles
with Chrome's `getComputedStyle`, element by element (`web/cmd/webstyle`).

The real sites' snapshots are saved locally only, never committed here.
