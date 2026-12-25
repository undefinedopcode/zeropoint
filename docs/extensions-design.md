# Extensions and plugins

Status: proposed (2026-12-26). Nothing is built.

**Decided (2026-12-26):** user scripts and WebExtensions are shelved.
Blocking is in the engine (content-blocking.md), and what's wanted instead
is small applets on zeroweb's home page, weather first. The rest of this
is kept for reference.

## Recommendation

Keep the engine whole and add three small ways to extend it, in this
order:

1. **Data packs**: filter lists, search engines, colour schemes. No code.
2. **User scripts and styles**, per site, in a script world of their own.
3. **WebExtensions**, a subset, only once 2 works and there are particular
   extensions worth running.

WebAssembly plugins are for PJ (new file previews, commands), not for web
pages. Don't start them until there's a second real use.

## Should existing features move out?

A feature suits an extension if it can fail or be missing without harm, if
it needs few and narrow permissions, and if people would want different
ones. By that:

| Feature | Verdict | Why |
|---|---|---|
| Blocking | engine | runs on every request and in the cascade (`content-blocking.md`) |
| Filter lists | data pack | they change daily, the code doesn't |
| PDF, JPEG XL, AVIF, video | engine | pages expect them; they're already sandboxed wasm or Go |
| WebAuthn, passwords | app | too sensitive for others' code |
| Third-party password managers | WebExtension | they exist as those already |
| Speech, cameras, gamepads | Go interfaces, as now | the app supplies them in `ZeroOptions` |
| Reader view | app; its styles as user styles | small, and works |
| Dark mode for pages, site fixes, page tweaks | user styles and scripts | personal, per site |
| Search engines, schemes | data pack | already lists in the apps |
| PJ Quick View formats | wasm plugin, later | the clearest case for one: bytes in, picture or HTML out |
| PJ commands | external programs or wasm, later | |

**Size isn't a reason to split.** PDFium is 6 MB of zeroweb's 88 MB. If it
ever matters, have formats register themselves on import, as Go's `image`
package does, so an app leaves out what it doesn't import. That's a build
choice and needs no plugin system.

Go's own `plugin` package is out: it wants exactly matching builds, and
can't unload. So are native libraries, which could do anything.

## 1. Data packs

A folder or URL with a manifest saying what it is and where it updates
from. The app parses and checks it like any untrusted file. Blocking needs
this anyway, so it comes with that work.

## 2. User scripts and styles

The most use for the least work, and the base for the rest.

**Styles** go in at the cascade's `User` origin, which is there and unused.

**Scripts** use the common `// ==UserScript==` header: `@match`,
`@exclude`, `@run-at`, `@grant`. They live as files in the profile, so they
can be edited and kept in git. To start with, `@grant` allows only
`GM_addStyle`, `GM_getValue` and `GM_setValue`. Cross-origin requests come
later, limited to the hosts named by `@connect`.

**The hard part is the isolated world.** A script must see the page's DOM,
while the page can't see or alter the script. Browsers give it its own
globals and its own wrappers for the same nodes. We have half:

- `Runtime.NewRealm` gives separate globals and built-ins.
- But there is one wrapper per node per agent (`realms-design.md`), on
  purpose, so a second realm would get the page's own objects, with
  whatever the page put on them.

So a world should be a **second runtime** on the same document: its own
heap, `scriptEnv` and wrapper map. Nothing but strings and copied messages
crosses. What needs work is code that assumes a document has one
`scriptEnv`: events must reach listeners of both, mutation observers and
custom elements must know whose they are, and a node's wrapper must die
with its world. That is the piece to prototype before promising anything.
Pages with no scripts for them must pay nothing.

Running in the page's own world (`@grant none`) is simple by comparison and
could come first, clearly marked: the page can see and tamper with it.

## 3. WebExtensions

The only format with existing extensions, now with a [W3C working
group][wg]. Two data points:

- Ladybird's December alpha [runs both manifest versions][lbx], from a
  `.zip` or `.xpi` with no store. Its API is incomplete, extensions whose
  background is only a service worker don't run, and uBlock Origin
  installed and counted blocked ads [when tried][lbu].
- Chrome has dropped Manifest V2, which full uBlock Origin needs; [Firefox
  keeps it][ffx].

A useful first subset:

| Part | Rests on |
|---|---|
| Content scripts, `runtime` messages, `storage` | the isolated world; message ports |
| Background page | an engine with no window: exists for workers |
| `tabs`, `action` popup, `contextMenus` | zeroweb's tabs, a small `Zero` in a popover |
| `declarativeNetRequest` | the blocker's matcher |
| blocking `webRequest` | a wait on a script for every request |

`webRequest` is what full uBlock Origin wants and the one to refuse at
first: every request would wait on another script's turn. Built-in blocking
covers the need.

This is months of work and a lasting duty to keep up. Do it for named
extensions, such as a password manager, not for the sake of having it.

## WebAssembly plugins (PJ)

wazero is already in, and PDFium and libjxl show the pattern: a fresh
instance, a memory limit, a time limit, no files and no network. A plugin
would export, say, `preview(bytes, width) → PNG or HTML`, and get nothing
else unless its manifest asks and the person agrees. HTML it returns is
shown as Quick View shows a local file, without scripts.

[Extism's Go SDK][ext] runs on wazero and defines the calling convention,
so it's worth a look before writing our own. It would have to work with our
wazero fork.

## Rules for all of them

- Off until the person turns it on. What it may touch is shown in plain
  words, by site, before that.
- An update that asks for more waits for a yes.
- Never on by default in private or sign-in contexts: `file:` pages, the
  credential prompts, the browser's own pages.
- A time budget, and it's named when it slows a page: the timeline
  (`web/timeline.go`) should charge its time to it. These projects exist to
  be fast, and extensions are how browsers stop being so.
- Installed from a file or folder. No store.

## Order

1. Blocking, with lists as data packs.
2. User styles.
3. A prototype of the second runtime on one document. Decide the rest on
   what it costs.
4. User scripts.
5. WebExtensions or wasm previews, if something in particular calls for
   them.

[wg]: https://www.w3.org/2026/05/webextensions-wg-charter.html
[lbx]: https://fosspost.org/news/ladybird-browser-2026-51-0-alpha-adds-extension-support-dns-over-https-and-service-workers/
[lbu]: https://piunikaweb.com/2026/12/17/ladybird-browser-finally-gets-support-extensions-theres-a-catch/
[ffx]: https://pcworld.com/article/3212428/firefox-is-now-the-last-major-browser-that-still-supports-ublock-origin.html
[ext]: https://pkg.go.dev/github.com/extism/go-sdk
