#!/usr/bin/env python3
"""Compare two api-surface JSONs (index.html's output): a browser's and
ours. Prints markdown: what's missing, what's extra, members that differ
on the interfaces both have, and values side by side.

    compare.py chrome.json zeropoint.json > report.md
"""
import json
import re
import sys

ref_path, ours_path = sys.argv[1], sys.argv[2]
ref, ours = json.load(open(ref_path)), json.load(open(ours_path))

# Rough groups for the globals, so the list reads by area.
GROUPS = [
    ("DOM elements", r"^HTML\w*Element$|^Image$|^Option$|^Audio$"),
    ("SVG and MathML", r"^SVG|^MathML"),
    ("CSS and CSSOM", r"^CSS|^StyleSheet|^MediaList|^FontFace"),
    ("Events", r"Event$|^EventTarget$|^EventSource$"),
    ("Canvas, WebGL, WebGPU, images", r"^Canvas|^OffscreenCanvas|^WebGL|^GPU|^ImageData|^ImageBitmap|^Path2D|^TextMetrics|^DOMMatrix|^DOMPoint|^DOMQuad|^VideoFrame|^ImageDecoder|^ImageCapture"),
    ("Media, audio, WebRTC", r"^Media|^Audio|^RTC|^Video|^Text(Track|Cue)|^VTT|^Speech|^Encoded|^(Audio|Video)(Encoder|Decoder)|^webkitSpeech|^webkitRTC|Oscillator|Gain|Biquad|Convolver|Delay|Dynamics|IIR|Panner|StereoPanner|WaveShaper|Analyser|ChannelMerger|ChannelSplitter|ConstantSource|PeriodicWave|BaseAudio|OfflineAudio|ScriptProcessor|^Remote|^PictureInPicture"),
    ("Workers, storage, offline", r"Worker|^Cache|^IDB|^Storage|^ServiceWorker|^BroadcastChannel|^Lock|^FileSystem|^File|^Blob|^Navigation|^indexedDB|^caches|^Origin|^SharedStorage"),
    ("Network and streams", r"^Request$|^Response$|^Headers$|^XMLHttp|^WebSocket|^WebTransport|Stream|^Compression|^Decompression|^FormData|^URL|^fetch|^TextEncoder|^TextDecoder"),
    ("Observers and performance", r"Observer|^Performance|^LargestContentful|^LayoutShift|^Task|^Scheduler|^scheduler|^requestIdle|^cancelIdle|^IdleDeadline|^ReportingObserver|^Report"),
    ("Hardware and device", r"^Bluetooth|^USB|^HID|^Serial|^XR|^Gamepad|^Sensor|^Accelerometer|^Gyroscope|^Magnetometer|^AbsoluteOrientation|^RelativeOrientation|^OrientationSensor|^LinearAcceleration|^GravitySensor|^Ambient|^Keyboard|^NDEF|^Presentation|^Battery|^NetworkInformation|^DeviceMotion|^DeviceOrientation|^Geolocation|^MIDI|^WakeLock|^VirtualKeyboard|^Hand|^Window(Controls|Management)|^ScreenDetail|^Screen"),
    ("Security, payments, credentials", r"^Credential|^PublicKey|^Password|^Federated|^Identity|^OTP|^Payment|^Crypto|^Subtle|^Trusted|^Permission|^AuthenticatorResponse|^Authenticator|^Sanitizer|^ContentSecurity|^crypto|^isSecureContext|^crossOriginIsolated"),
    ("Navigator and window objects", r"^Navigator|^Screen|^Location|^History|^Window|^BarProp|^Visual|^External|^Plugin|^MimeType|^UserActivation|^Clipboard|^Notification|^Share|^Badge|^Launch|^DocumentPictureInPicture"),
    ("DOM core", r"^Node|^Element|^Document|^Attr|^Text|^Comment|^CharacterData|^Range|^StaticRange|^AbstractRange|^Selection|^Shadow|^Custom|^DOM|^NamedNodeMap|^HTMLCollection|^HTMLAllCollection|^NodeList|^TreeWalker|^NodeIterator|^NodeFilter|^XPath|^XML|^XSLT|^Processing|^CDATA|^Mutation|^Highlight|^ElementInternals|^ValidityState|^RadioNodeList|^HTMLFormControls|^HTMLOptionsCollection|^Validity|^FragmentDirective"),
    ("Animation and layout", r"^Animation|^KeyframeEffect|^Document?Timeline|^ScrollTimeline|^ViewTimeline|^View(Transition)?|^Caret|^Layout|^Scroll|^Snap|^Animation"),
    ("Internationalisation and JS", r"^Intl|^WebAssembly|^Atomics|^SharedArrayBuffer|^Finalization|^WeakRef|^Iterator|^AsyncIterator|^Temporal|^AggregateError|^Reflect|^Proxy|^Math|^JSON|^Symbol|^BigInt"),
]

def group(name):
    for g, rx in GROUPS:
        if re.search(rx, name):
            return g
    if name[:1].islower():
        return "Window members (lower case)"
    return "Other interfaces"

def listing(names):
    by = {}
    for n in sorted(names):
        by.setdefault(group(n), []).append(n)
    out = []
    for g, _ in GROUPS + [("Window members (lower case)", ""), ("Other interfaces", "")]:
        if g in by:
            out.append(f"**{g}** ({len(by[g])}): " + ", ".join(f"`{n}`" for n in by[g]))
    return "\n\n".join(out)

def p(*a):
    print(*a)

rg, og = ref["globals"], ours["globals"]
missing = set(rg) - set(og)
extra = set(og) - set(rg)
p(f"# API surface: {ref_path} vs {ours_path}\n")
p(f"Globals: {len(rg)} vs {len(og)}; interfaces: {len(ref['interfaces'])} vs {len(ours['interfaces'])}.\n")

p(f"## Globals we lack ({len(missing)})\n")
p(listing(missing) + "\n")

p(f"## Globals only we have ({len(extra)})\n")
p("Non-standard names a page can see (each is a tell, or a leak):\n")
p(", ".join(f"`{n}` ({og[n]})" for n in sorted(extra)) + "\n")

kinds = [n for n in set(rg) & set(og) if rg[n] != og[n]]
if kinds:
    p(f"## Globals of another kind ({len(kinds)})\n")
    p("| name | browser | ours |\n|---|---|---|")
    for n in sorted(kinds):
        p(f"| `{n}` | {rg[n]} | {og[n]} |")
    p()

def members(i):
    if i is None:
        return set()
    return set((i.get("proto") or i.get("namespace") or [])) | {"static " + s for s in (i.get("statics") or [])}

p("## Members missing on interfaces we have\n")
p("Interfaces both have, and the prototype members (and statics) only the browser's has. "
  "Members on the instance itself in ours are counted under Instances below.\n")
rows = []
for n in sorted(set(ref["interfaces"]) & set(ours["interfaces"])):
    ri, oi = ref["interfaces"][n], ours["interfaces"][n]
    m = members(ri) - members(oi) - {"constructor", "Symbol(Symbol.toStringTag)"}
    ex = members(oi) - members(ri)
    ext = ""
    if ri.get("extends", "") != oi.get("extends", ""):
        ext = f" — extends `{ri.get('extends')}` in the browser, `{oi.get('extends')}` in ours"
    if m or ex or ext:
        rows.append((n, m, ex, ext))
for n, m, ex, ext in rows:
    line = f"- **{n}**{ext}"
    if m:
        line += f": lacks {len(m)}: " + ", ".join(f"`{x}`" for x in sorted(m))
    if ex:
        line += f". Only ours: " + ", ".join(f"`{x}`" for x in sorted(ex))
    p(line)
p()

p("## Instances\n")
p("Names reachable on common objects (own and inherited), browser vs ours.\n")
for n in ref["instances"]:
    rv, ov = ref["instances"][n], ours["instances"].get(n, "absent")
    if isinstance(rv, list) and isinstance(ov, list):
        m, ex = set(rv) - set(ov), set(ov) - set(rv)
        if not m and not ex:
            continue
        line = f"- **{n}**: lacks {len(m)}"
        if m:
            line += ": " + ", ".join(f"`{x}`" for x in sorted(m))
        if ex:
            line += f". Only ours ({len(ex)}): " + ", ".join(f"`{x}`" for x in sorted(ex))
        p(line)
    elif rv != ov:
        p(f"- **{n}**: browser {json.dumps(rv) if not isinstance(rv, list) else f'{len(rv)} names'}; ours {json.dumps(ov) if not isinstance(ov, list) else f'{len(ov)} names'}")
p()

p("## Values\n")
p("| what | browser | ours |\n|---|---|---|")
for n in ref["values"]:
    rv, ov = ref["values"][n], ours["values"].get(n, "absent")
    mark = "" if rv == ov else " ≠"
    p(f"| {n}{mark} | `{json.dumps(rv)}` | `{json.dumps(ov)}` |")
p()

p("## How built-ins print\n")
p("| function | browser | ours |\n|---|---|---|")
for n in ref["natives"]:
    rv, ov = ref["natives"][n], ours["natives"].get(n, "absent")
    p(f"| {n} | `{rv}` | `{ov}` |")
