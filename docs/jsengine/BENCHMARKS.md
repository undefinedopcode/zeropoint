# JS engine benchmarks: the fork's baseline

The numbers a new engine is judged against. They were measured on
2026-12-12 on zeropoint's main (a289283), on one Linux desktop machine.
The fork is `web/internal/sobek` with zeropoint's patches (its
PATCHES.md), including the fused number and field loops and unboxed
typed-array elements.

## Go benchmarks: web/internal/js/bench

Eight kernels in `web/internal/js/bench/kernels`, run through any engine
behind the package's `Engine` interface (the fork is `bench.Fork`). Each
iteration is one call of the kernel's `run(n)`. `TestKernels` checks every
engine's result against the fork's (the results also agree with node).

```sh
go test -run '^$' -bench . -benchtime 50x -count 5 ./web/internal/js/bench
```

Medians of 5 × 50 iterations on the fork; times varied by under 5%
(scheduler 9%):

| Kernel | What it does | ms/op | B/op | allocs/op |
| --- | --- | ---: | ---: | ---: |
| numeric | integer, float and bit arithmetic in a loop | 10.75 | 131 | 6 |
| objects | small objects made, read and written; two shapes at one site | 12.61 | 9,271,344 | 188,847 |
| arrays | push, then map, filter and reduce | 6.47 | 4,841,183 | 91,989 |
| strings | concatenation, templates, join, charCodeAt | 5.84 | 3,043,554 | 145,141 |
| closures | closures made in a loop, called through helpers | 19.09 | 22,867,000 | 178,357 |
| json | JSON round trip of a small object graph | 8.00 | 7,033,777 | 187,914 |
| scheduler | Richards-style task scheduler: classes, virtual calls, linked packets | 1.41 | 14,315 | 219 |
| dom | walk a host object tree, read and write attributes (bound as zeropoint binds DOM nodes) | 8.88 | 2,245,536 | 140,045 |

## test262

`docs/jsengine/test262/dirs.txt` holds the fork's pass, fail and skip
counts for each test262 directory, and `failures.txt` its failing files,
written by the fork's runner:

```sh
cd web/internal/sobek   # with test262 checked out in testdata/test262
ZP_TC39_BASELINE=../../../docs/jsengine/test262 go test -run TestTC39 .
```

At test262 3af36bec: 38,289 files pass, none fail and 8,920 are skipped
(the fork's skip list and blacklisted features), across 1,437
directories. A file counts once, though most run both sloppy and
strict. A directory where the new engine passes fewer files blocks its
phase.

## jsbench page

jsbench is a 36-test page of JS and DOM benchmarks (not in this repo). It
runs in webshot with
`webshot -engine zero -js ... "file://.../jsbench.html?autorun=1&scale=0.1"`,
and each test prints a `BENCH` line to stderr. The figures are medians of
5 runs at scale 0.1, in ms. "Ref" is a mainstream browser's JIT engine on
the same machine and page, for scale only.

| Test | Fork (ms) | Ref (ms) | Fork / ref |
| --- | ---: | ---: | ---: |
| arith-int | 7.4 | 2.2 | 3.4 |
| arith-float | 15.6 | 13.8 | 1.1 |
| fib-recursive | 4.9 | 0.9 | 5.4 |
| closures | 58.9 | 5.2 | 11.3 |
| object-alloc | 48.1 | 7.6 | 6.3 |
| property-polymorphic | 17.5 | 1.6 | 10.9 |
| proto-dispatch | 21.9 | 9.0 | 2.4 |
| array-push-pop | 32.1 | 5.3 | 6.1 |
| array-sort-numeric | 36.4 | 16.7 | 2.2 |
| array-sort-string | 5.3 | 1.9 | 2.8 |
| array-hof | 20.9 | 8.0 | 2.6 |
| string-concat | 8.8 | 0.7 | 12.6 |
| string-ops | 9.3 | 1.1 | 8.5 |
| regex | 28.1 | 8.9 | 3.2 |
| json | 17.6 | 8.5 | 2.1 |
| number-string | 33.0 | 19.2 | 1.7 |
| sieve | 53.3 | 4.2 | 12.7 |
| nbody | 90.2 | 3.7 | 24.4 |
| fannkuch | 50.6 | 7.1 | 7.1 |
| hash-bitops | 26.8 | 1.3 | 20.6 |
| try-catch | 5.6 | 12.0 | 0.5 |
| dictionary | 12.4 | 8.4 | 1.5 |
| arguments-apply | 19.7 | 1.2 | 16.4 |
| es6-map-set | 18.5 | 16.2 | 1.1 |
| es6-typed-array | 8.8 | 1.0 | 8.8 |
| es6-class | 12.5 | 4.9 | 2.6 |
| es6-syntax | 50.5 | 3.1 | 16.3 |
| es6-generators | 7.8 | 3.7 | 2.1 |
| es6-promise-chain | 11.2 | 0.9 | 12.4 |
| es6-string-methods | 25.5 | 1.9 | 13.4 |
| dom-create-append | 19.8 | 9.3 | 2.1 |
| dom-innerHTML | 6.5 | 12.4 | 0.5 |
| dom-query | 32.2 | 11.4 | 2.8 |
| dom-mutate-attrs | 18.1 | 6.9 | 2.6 |
| dom-events | 8.1 | 2.9 | 2.8 |
| dom-layout-thrash | 16.8 | 2.7 | 6.2 |
| **geomean** | **18.18** | **4.26** | **4.3** |

The page geomean was 38.4 ms when work on the fork started (2026-12-11).
For example, nbody was 517.9 ms then, hash-bitops 323.6 and arguments-apply 90.3.
Single runs move by about 5%.

## Pure-JS kernels on the bare engine

The non-DOM test bodies are taken out of the page into one JS file and
run on the engine directly, with no page around them. This gets more
samples and allows allocation counts. The comparison below runs them on
the fork and on the Phase 0 spike (`web/internal/jsspike`, branch
`spike`, not merged):

```sh
ZZ_JS=path/to/kernels.js go test -v -run TestSpikeVsFork ./web/internal/jsspike
```

Best of 7 runs. Allocations and MB are per run.

| Kernel | Fork (ms) | Spike (ms) | Speed-up | Fork allocs | Spike allocs | Fork MB | Spike MB |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| closures | 70.54 | 34.17 | 2.06x | 1,268,550 | 400,003 | 117.4 | 48.0 |
| object-alloc | 49.28 | 14.26 | 3.45x | 985,792 | 100,003 | 40.0 | 17.6 |
| fib-recursive | 4.88 | 3.56 | 1.37x | 9 | 3 | 0.0 | 0.0 |
| proto-dispatch | 21.09 | 10.21 | 2.07x | 231,764 | 61 | 1.9 | 0.0 |
| property-polymorphic | 17.43 | 12.71 | 1.37x | 333,637 | 9 | 2.7 | 0.0 |
| try-catch | 4.99 | 1.75 | 2.85x | 68,341 | 17,495 | 2.5 | 1.1 |
| accessors | 88.62 | 29.36 | 3.02x | 1,706,940 | 21 | 20.1 | 0.0 |
| es6-class | 11.47 | 6.07 | 1.89x | 133,211 | 118 | 1.5 | 0.0 |
| arguments-apply | 18.85 | 9.56 | 1.97x | 169,605 | 10 | 1.8 | 0.0 |
| dictionary | 11.57 | 6.18 | 1.87x | 241,196 | 99,548 | 4.9 | 3.2 |
| arith-int | 7.73 | 13.18 | 0.59x | 8 | 1 | 0.0 | 0.0 |
| sieve | 52.23 | 8.84 | 5.91x | 1,141,150 | 3 | 41.0 | 3.2 |
| **geomean** | **19.37** | **9.42** | **2.06x** | | | | |

"accessors" is the test's own kernel; the rest are the page's. The spike
loses only on arith-int, where the fork's fused number loop beats a
bytecode interpreter. A new engine needs its tier 1 to match that.

## Cheap fixes tried in the fork first

Before the rewrite, three cheap fixes from the spec were tried in the
fork, measured on the bare engine against main (best of 2 × 7 runs):

| Fix | Result | Kept? |
| --- | --- | --- |
| Leaner `run()` loop: check interrupt and profiler every 128 instructions, fewer bounds checks per instruction | Geomean 19.80 → 19.78 ms; every kernel within ±5% | No, reverted |
| Stack-allocated `arguments` | Nothing left to win: arguments-apply no longer allocates on main (an earlier change reads `arguments` off the stack). Its time is call setup and dispatch | Already on main |
| Unboxed float fields in object slots | Boxing (`floatToValue` and its allocation) is about 13% of nbody. The rest is expression-closure evaluation and field lookup. Every slot reader would have to change, including 65 direct accesses | Not built |

On the code the fork already fuses, value boxing and dispatch are no
longer the main costs. The new engine's clearest gains are on code that
isn't fused: object allocation, closures, calls and the garbage that
they make.

## Real pages

Nine live public pages were profiled in webshot
(`-engine zero -js -timing -wait 40s -settle 8s`, with CPU and heap
profiles) on the same build. The profile samples were grouped by subsystem.

| Page kind | Total CPU (s) | JS share | Background GC share | Live heap at end, of which JS (MB) |
| --- | ---: | ---: | ---: | --- |
| Social feed | 21.3 | 33% | 35% | 620, 403 |
| News front page with heavy scripts | 24.8 | 53% | 30% | 555, 398 |
| Framework docs site | 12.2 | 30% | 23% | 285, 172 |
| News front page | 5.5 | 48% | 20% | 181, 76 |
| Code hosting repo page | 5.5 | 22% | 35% | 265, 108 |
| Encyclopedia article | 2.8 | 6% | 25% | 180, 16 |
| Developer reference page | 2.0 | 8% | 29% | 93, 10 |
| Q&A page | 1.5 | 8% | 7% | 69, 15 |
| Link aggregator front page | 0.3 | 6% | 6% | 47, 3 |

JS share counts the engine, JS allocation, parse and compile, and calls
into DOM bindings. Each row is one live run; repeat runs varied 10–20%.

On script-heavy pages, JS and the GC it causes are 50–80% of CPU, and
JS objects are up to two-thirds of the live heap. Text-first pages are
bound by layout and style instead.
