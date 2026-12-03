#!/usr/bin/env bash
# The web engines' test corpus: pages, Chrome's renderings of them, and
# ours, side by side.
#
#   scripts/webcorpus.sh snapshot DIR   save the real sites' pages into DIR/snap
#   scripts/webcorpus.sh refs DIR       Chrome's screenshots: DIR/chrome-js, DIR/chrome-nojs
#   scripts/webcorpus.sh shots DIR [ENGINE]   ours (webshot): DIR/ENGINE (basic)
#     (WEBSHOT=path uses a webshot already built: scripts/cef.sh builds one
#     for -engine cef)
#   scripts/webcorpus.sh report DIR [ENGINE]  DIR/index.html, side by side
#   scripts/webcorpus.sh styles DIR     the engine's computed styles against
#                                       Chrome's, per page: DIR/styles/*.txt
#   scripts/webcorpus.sh all DIR [ENGINE]
#
# The self-written pages (web/testdata/corpus) are in the repository. The
# real sites' are saved locally only, never committed: they are other
# people's work. A snapshot is the page's HTML as served, with a <base> so
# its stylesheets and pictures still load from the site; the engines and
# Chrome all render the same saved file. DIR defaults to
# ${XDG_CACHE_HOME:-~/.cache}/zeropoint-webcorpus.
#
# Chrome runs headless with its own profiles in DIR/chrome-profile-* (never
# the user's), at the view size webshot uses: 1024x768.
set -euo pipefail

cmd=${1:-all}
DIR=${2:-${XDG_CACHE_HOME:-$HOME/.cache}/zeropoint-webcorpus}
ENGINE=${3:-basic}
ROOT=$(cd "$(dirname "$0")/.." && pwd)
CORPUS=$ROOT/web/testdata/corpus
W=1024
H=768
UA="Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"

# The real sites: name and address.
SITES=(
	"hn https://news.ycombinator.com/"
	"wikipedia https://en.wikipedia.org/wiki/Browser_engine"
	"wikipedia-infobox https://en.wikipedia.org/wiki/Gecko_(software)"
	"mdn https://developer.mozilla.org/en-US/docs/Web/CSS/display"
	"github-readme https://github.com/yuin/goldmark"
	"news-ars https://arstechnica.com/"
	"news-bbc https://www.bbc.com/news"
)

chrome() {
	for c in google-chrome-stable google-chrome chromium chromium-browser; do
		command -v "$c" >/dev/null && { echo "$c"; return; }
	done
	echo "no Chrome or Chromium found" >&2
	exit 1
}

# pages lists the pages to render: name and file.
pages() {
	for f in "$CORPUS"/*.html; do
		echo "$(basename "$f" .html) $f"
	done
	if [ -d "$DIR/snap" ]; then
		for f in "$DIR"/snap/*.html; do
			[ -e "$f" ] && echo "site-$(basename "$f" .html) $f"
		done
	fi
}

snapshot() {
	mkdir -p "$DIR/snap"
	for s in "${SITES[@]}"; do
		set -- $s
		name=$1 url=$2
		tmp=$(mktemp)
		final=$(curl -sSL --compressed -A "$UA" -m 30 -o "$tmp" -w '%{url_effective}' "$url") || { echo "$name: failed"; rm -f "$tmp"; continue; }
		python3 - "$tmp" "$final" "$DIR/snap/$name.html" <<'EOF'
import re, sys
src = open(sys.argv[1], 'rb').read().decode('utf-8', 'replace')
base = '<base href="%s">' % sys.argv[2].replace('"', '%22')
m = re.search(r'<head\b[^>]*>', src, re.I)
src = src[:m.end()] + base + src[m.end():] if m else base + src
open(sys.argv[3], 'w').write(src)
EOF
		rm -f "$tmp"
		echo "$name: $(wc -c <"$DIR/snap/$name.html") bytes from $final"
	done
}

refs() {
	local c
	c=$(chrome)
	mkdir -p "$DIR/chrome-js" "$DIR/chrome-nojs" "$DIR/chrome-profile-js" "$DIR/chrome-profile-nojs/Default"
	# Scripts off by the profile's settings: --blink-settings=scriptEnabled=false
	# stops headless Chrome's --screenshot from writing anything.
	echo '{"profile":{"default_content_setting_values":{"javascript":2}}}' >"$DIR/chrome-profile-nojs/Default/Preferences"
	pages | while read -r name file; do
		for mode in js nojs; do
			timeout 60 "$c" --headless=new --disable-gpu --no-first-run --no-default-browser-check \
				--user-data-dir="$DIR/chrome-profile-$mode" --hide-scrollbars --force-device-scale-factor=1 \
				--window-size=$W,$H --screenshot="$DIR/chrome-$mode/$name.png" \
				"file://$file" >/dev/null 2>&1 || echo "$name ($mode): Chrome failed"
		done
		echo "$name"
	done
}

shots() {
	mkdir -p "$DIR/$ENGINE"
	WEBSHOT=${WEBSHOT:-}
	if [ -z "$WEBSHOT" ]; then
		(cd "$ROOT" && eval "$(bash scripts/build.sh env)" && go build -o "$DIR/webshot" ./cmd/webshot)
		WEBSHOT=$DIR/webshot
	fi
	pages | while read -r name file; do
		ok=no
		for try in 1 2 3; do
			if timeout 40 "$WEBSHOT" -engine "$ENGINE" -w $W -h $H -o "$DIR/$ENGINE/$name.png" "$file" 2>"$DIR/$ENGINE/$name.log"; then
				ok=yes
				break
			fi
		done
		echo "$name: $ok"
	done
}

report() {
	python3 - "$DIR" "$ENGINE" <<'EOF'
import html, os, sys
d, engine = sys.argv[1], sys.argv[2]
cols = [("chrome-nojs", "Chrome, no scripts"), ("chrome-js", "Chrome"), (engine, "zeropoint: " + engine)]
names = sorted({os.path.splitext(f)[0] for c, _ in cols if os.path.isdir(os.path.join(d, c)) for f in os.listdir(os.path.join(d, c)) if f.endswith(".png")})
rows = []
for n in names:
    cells = []
    for c, _ in cols:
        p = os.path.join(c, n + ".png")
        cells.append('<td><a href="%s"><img src="%s"></a></td>' % (p, p) if os.path.exists(os.path.join(d, p)) else "<td class=none>none</td>")
    rows.append("<tr><th colspan=3>%s</th></tr><tr>%s</tr>" % (html.escape(n), "".join(cells)))
head = "".join("<th>%s</th>" % html.escape(t) for _, t in cols)
open(os.path.join(d, "index.html"), "w").write("""<!doctype html><meta charset=utf-8><title>Web corpus</title>
<style>body{font:14px sans-serif;margin:16px;background:#eee}table{border-spacing:8px}td{vertical-align:top;background:#fff;box-shadow:0 1px 3px #0003}
img{width:100%%;display:block}th{text-align:left;padding-top:14px}.none{color:#999;padding:20px}td{width:33%%}</style>
<h1>Web corpus: %s</h1><table><tr>%s</tr>%s</table>""" % (html.escape(engine), head, "".join(rows)))
print(os.path.join(d, "index.html"))
EOF
}

styles() {
	local c
	c=$(chrome)
	mkdir -p "$DIR/styles" "$DIR/chrome-profile-js"
	(cd "$ROOT" && eval "$(bash scripts/build.sh env)" && go build -o "$DIR/webstyle" ./web/cmd/webstyle)
	pages | while read -r name file; do
		# The probe page sits beside the original so relative URLs (and
		# the snapshots' <base>) still resolve.
		probe="$(dirname "$file")/.webstyle-$name.html"
		if [ ! -w "$(dirname "$file")" ] || [[ "$file" == "$CORPUS"/* ]]; then
			probe="$DIR/styles/$name.probe.html"
		fi
		"$DIR/webstyle" -inject "$file" >"$probe"
		timeout 60 "$c" --headless=new --disable-gpu --no-first-run --no-default-browser-check \
			--user-data-dir="$DIR/chrome-profile-js" --hide-scrollbars --force-device-scale-factor=1 \
			--window-size=$W,$H --dump-dom "file://$probe" >"$DIR/styles/$name.chrome.html" 2>/dev/null ||
			echo "$name: Chrome failed"
		[ "$probe" = "$DIR/styles/$name.probe.html" ] || rm -f "$probe"
		"$DIR/webstyle" -w $W -h $H -against "$DIR/styles/$name.chrome.html" "$file" >"$DIR/styles/$name.txt" 2>&1 || true
		tail -2 "$DIR/styles/$name.txt"
	done
}

case $cmd in
snapshot) snapshot ;;
refs) refs ;;
shots) shots ;;
report) report ;;
styles) styles ;;
all) snapshot; refs; shots; report ;;
*) echo "usage: $0 snapshot|refs|shots|report|styles|all [DIR] [ENGINE]" >&2; exit 2 ;;
esac
