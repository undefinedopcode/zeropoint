# Blocking ads and trackers

Status: built (2026-12-26): the matcher and the lists' keeper in
`web/block`, the engine's part in `web/zblock.go`, hiding in
`web/internal/style/hider.go`. What follows is the design; "As built", at
the end, says where it came out differently. The numbers under "What it
would gain" are from a throwaway hostname blocker, before any of it.

## Recommendation

Build it into the engine, in Go, matching the standard filter lists.
The app chooses the lists and has the switch.

- Three settings: off, trackers (EasyPrivacy), trackers and ads (EasyList
  as well), plus an off switch per site in the toolbar.
- Off by default while it's tried out. Then decide on "trackers" as the
  default.
- No attempt to defeat sites that detect blocking. The per-site switch is
  the answer to those.

## What it would gain

Four live pages, hostname rules only from EasyList and EasyPrivacy
(100,509 hosts), third-party requests only. Medians of 3 runs each way (2
for nytimes), a few minutes apart, on a machine with a load average of
about 10, so small differences mean nothing.

| Page | | Requests | MB | Script KB | UI thread busy | CPU | First paint | Load event |
|---|---|---|---|---|---|---|---|---|
| theguardian.com | off | 197 | 10.1 | 7606 | 5.1 s | 9.5 s | 1.00 s | 3.1 s |
| | on | 140 | 5.7 | 3144 | 4.0 s | 6.6 s | 0.99 s | 3.1 s |
| nytimes.com | off | 310 | 20.2 | 8686 | 6.8 s | 9.6 s | 0.99 s | not in 12 s |
| | on | 301 | 17.0 | 4871 | 6.8 s | 9.1 s | 0.91 s | 5.5 s |
| cnn.com | off | 72 | 19.0 | 3762 | 7.5 s | 11.8 s | 1.14 s | not in 12 s |
| | on | 89 | 25.2 | 9638 | 11.7 s | 19.3 s | 1.28 s | 10.9 s |
| eldersweather.com.au | off | 159 | 11.3 | 8361 | 4.4 s | 7.9 s | 1.14 s | 2.0 s (2 of 3) |
| | on | 158 | 12.9 | 8537 | 4.9 s | 8.0 s | 1.07 s | 1.7 s |

What this says:

- **It's about work and data, not first paint.** First paint didn't move
  anywhere: ads come after it. The Guardian took 44% less data and 30%
  less CPU.
- **Pages finish.** CNN and nytimes never reached their load event in 12 s
  without blocking (5 runs of 5), and always did with it. That makes
  CNN's rows unlike each other: with blocking on it got further through
  its scripts, so it did more in the same window.
- **Some sites fight back.** With blocking on, eldersweather fetched at
  least 97, 23 and 158 things (by run) from `html-load.com`, reported to be
  [Ad-Shield's][adshield], which loads ads another way when the usual ones
  fail. It wiped out the gain. Without blocking, that wasn't among the
  hosts the page asked most.
- Matching cost about 10 µs a request. Reading the lists took 0.11 s, and
  would be kept compiled.

Published studies vary as much: one of the top 5,000 sites found [12.5%
off page load time with first paint 6.5% worse][pam19]; another, of
100,000 sites, found [a negligible effect on loading time][arxiv]. So it
should be judged on heavy pages, by CPU and data.

## The lists

Fetched 2026-12-26:

| List | Block rules | Exceptions | Plain hosts, of both | Hiding rules | Scriptlets |
|---|---|---|---|---|---|
| EasyList | 59,592 | 754 | 56,452 (94%) | 24,978 | 0 |
| EasyPrivacy | 56,296 | 866 | 47,933 (84%) | 7 | 46 |
| uBlock filters | 971 | 743 | 596 (35%) | 1,812 | 2,358 |
| uBlock unbreak | 669 | 1,283 | 490 (25%) | 307 | 317 |

A hash of hostnames does most of the work. 13,075 of EasyList's 13,632
generic hiding rules are a single class or id.

**Licences.** EasyList and EasyPrivacy are [GPLv3 or CC BY-SA 3.0][lic], as
you choose, with attribution. uBlock's are GPLv3. DuckDuckGo's Tracker
Radar and Disconnect's list are non-commercial (CC BY-NC-SA 4.0): not
usable if these projects are ever sold. Download lists on first use rather
than shipping them, and credit them in the settings. (This is a reading of
the licences, not legal advice.)

## Which matcher

| | For | Against |
|---|---|---|
| **Our own in Go** (recommended) | one binary, no crossing into wasm per request, only the rules we want | we keep up with the syntax |
| [adblock-rust][abr] as wasm | MPL-2.0, complete, used by Brave; [Ladybird moved to it][lb] and [Firefox ships it switched off][ff] | a Rust build we haven't got, its own memory, calls serialised per instance |
| AdGuard's urlfilter (Go) | nearest to ready | GPLv3, which would reach every app that links zeropoint |

The subset to support covers nearly all the rules above: `||host^`,
patterns with `*`, `^` and `|`, `@@` exceptions, and the options
`third-party`, `domain=`, the resource types, `document`, `generichide`,
`important` and `badfilter`. A rule with an option we don't know is
dropped whole; ignoring just the option would block too much. If keeping
up turns into real work, adblock-rust as wasm fits behind the same
interface, as libjxl did.

## Where it goes

```go
// Blocker decides what pages may ask for. Called on any goroutine.
type Blocker interface {
	Check(r *Request, page *url.URL) Verdict    // allow, block, or a stand-in
	Hide(page *url.URL) *HideSheet              // the site's hiding rules
}
// ZeroOptions.Blocker; nil blocks nothing.
```

- **Requests**: at the top of `frameFetcher.Fetch` (`web/zerofetch.go`),
  before preloads and service workers. Images, scripts, styles, fonts,
  frames, fetch, beacons, WebSockets and workers' requests all pass
  through it. The preload scanner does too, so nothing blocked is asked
  for early.
- **Redirects**: followed inside `NetFetcher`, so each hop needs a check
  there (`CheckRedirect`, beside `StopAt`). WebRTC isn't covered.
- **The page's view**: a blocked request is a network error, as in other
  browsers: `error` events, a rejected `fetch`. A blocked frame is left
  empty. Pages' own CSP reports say nothing of it.
- **Hiding**: a style sheet of the `User` origin, which
  `web/internal/style/cascade.go` has and nothing uses yet; its
  `!important` beats the page's. Rules are indexed
  by class and id already, so 13,000 cost memory more than time; parsed
  once and shared by all pages. Changed scripts' class names must not
  restyle more because of them: measure this first.
- **Stand-ins**: some pages break if a script is missing. uBlock's
  `redirect=` rules name small harmless ones; write our own few as needed.
- **Popups**: EasyList has 2,767 `popup` rules; check where a script's
  window opens (`web/zeropopup.go`).
- **Private data**: matching is all local. The only traffic is fetching
  lists, once every few days as they ask.

Top-level navigations are never blocked. Quick View and tests get no
Blocker.

## Left out on purpose

- **Scriptlets** (`##+js(…)`): they inject code to defeat a site's checks,
  need upkeep for each site, and are where blocker and site race each
  other.
- **Disguised hosts** (CNAME cloaking) need a DNS lookup before matching.
  Possible later, since we do our own lookups.

## Steps

1. The matcher with its tests, and the hook with redirects. Compare its
   verdicts with adblock-rust's or uBlock's on recorded requests.
2. List download and update, compiled cache, zeroweb's setting, per-site
   switch and blocked count. Useful from here.
3. Hiding rules through the user origin.
4. Popups and the few stand-ins. PJ's setting.
5. Repeat the table above on a quiet machine with trackers alone and with
   both lists, then choose the default.

[adshield]: https://forum.infinityfree.com/t/html-load-com/98635
[pam19]: https://aqualab.cs.northwestern.edu/publication/2019/jnewman-pam19/JNewman-PAM19.pdf
[arxiv]: https://arxiv.org/pdf/1705.03193
[lic]: https://easylist.to/pages/licence.html
[abr]: https://github.com/brave/adblock-rust
[lb]: https://ladybird.org/newsletter/2026-05-31/
[ff]: https://itsfoss.com/news/firefox-ships-brave-adblock-engine.md

## As built

- **Hiding isn't one style sheet.** Class and ID rules (most of them) are
  looked up in sets, and rules for links' addresses (`a[href*="…"]`, 250 or
  so, each of which would be tried on every link) by a word of what they
  look for. Only what's left is a `User` origin sheet. Offline, a full
  restyle of two saved pages cost about 1 ms more with everything as rules
  but the classes and IDs.
- **A change of class, ID or href** restyles the element only if it changes
  whether it's hidden.
- **Blocked images and frames** aren't shown at all (as if `display: none`).
- **Service workers** have their requests checked too, as from the page
  that registered them, but these aren't in the page's count.
- **No compiled cache**: both lists (142,000 rules) are read in 32 ms. A
  page that loads as the browser starts waits for that, never for the
  network.
- **A list that comes back wrong** (a hotel's sign-in page, one cut to
  less than half) is refused, and the one there was is kept.
- **Not done**: procedural rules (`:has-text()` and the like), scriptlets,
  `$csp`, `$removeparam`, WebRTC. PJ has no setting for it yet. Verdicts
  haven't been compared with another blocker's.

Live pages, medians of 2 runs each on a machine in use, so only large
differences mean anything (12 s at most; `-` never got there):

| Page | | MB | CPU | Load event |
|---|---|---|---|---|
| theguardian.com | off | 10.2 | 7.7 s | 1.7 s |
| | trackers | 8.1 | 10.5 s | 1.7 s |
| | both | 5.7 | 4.3 s | 2.1 s |
| nytimes.com | off | 20.7 | 8.1 s | 5.4 s |
| | trackers | 20.2 | 11.0 s | 4.1 s |
| | both | 18.9 | 11.3 s | 3.9 s |
| cnn.com | off | 20.7 | 9.7 s | - |
| | trackers | 26.4 | 13.3 s | - |
| | both | 26.5 | 13.1 s | 5.2 s (1 of 2) |

These were before links were looked up. First paint after it, 5 or 6 loads
each, from the response: the Guardian 641 ms off, 559 ms with both;
nytimes 443 ms and 485 ms. That's no difference either way.

So "trackers" alone has yet to show a gain, and nytimes and CNN did more
work, not less, in the time watched. Choosing a default still needs a
quiet machine and more runs.
