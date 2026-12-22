#!/usr/bin/env bash
# blind.sh: run the blind feature test (web/testdata/blind/blind.html: 646
# behavioural checks of what current Chrome supports, written without
# looking at our code) in zeropoint and compare with Chrome's results.
#
#   scripts/blind.sh            run ours, diff against chrome.json
#   scripts/blind.sh -chrome    also rerun Chrome and refresh chrome.json
#
# known.txt lists the checks that differ from Chrome; the run reports
# checks newly differing (regressions) and those that now match (update
# known.txt with -update). The full diff goes to $OUT/diff.txt.
set -euo pipefail
cd "$(dirname "$0")/.."
D=web/testdata/blind
OUT=${OUT:-${TMPDIR:-/tmp}/zp-blind}
PORT=${PORT:-8791}
mkdir -p "$OUT"
chrome=0 update=0
for a in "$@"; do
	case $a in
	-chrome) chrome=1 ;;
	-update) update=1 ;;
	*) echo "usage: $0 [-chrome] [-update]" >&2; exit 2 ;;
	esac
done
GOTMPDIR=${GOTMPDIR:-$HOME/.cache/zp-gotmp} go build -o "$OUT/webshot" ./cmd/webshot
python3 -m http.server "$PORT" --bind 127.0.0.1 --directory "$D" >/dev/null 2>&1 &
srv=$!
trap 'kill $srv 2>/dev/null' EXIT
sleep 1
url=http://127.0.0.1:$PORT/blind.html
if [ $chrome = 1 ]; then
	timeout 120 google-chrome-stable --headless=new --disable-gpu --user-data-dir="$OUT/chrome-prof" \
		--virtual-time-budget=20000 --dump-dom "$url" 2>/dev/null >"$OUT/chrome.html"
	python3 -I - "$OUT/chrome.html" "$D/chrome.json" <<'PY'
import sys,html,re,json
s=open(sys.argv[1]).read()
m=re.search(r'<pre id="out">(.*?)</pre>',s,re.S)
if not m: sys.exit("chrome: no results")
json.dump(json.loads(html.unescape(m.group(1))),open(sys.argv[2],'w'),indent=1,sort_keys=True,ensure_ascii=False)
PY
fi
scripts/hidden.sh timeout 150 "$OUT/webshot" -engine zero -js -wait 40s -settle 20s \
	-eval 'document.title + "\n" + document.getElementById("out").textContent' \
	-o /dev/null "$url" >"$OUT/zero.raw" 2>"$OUT/zero.err" || true
python3 -I - "$OUT" "$D" "$update" <<'PY'
import sys,json,collections,os
out,d,update=sys.argv[1],sys.argv[2],sys.argv[3]=="1"
s=open(out+"/zero.raw").read()
i=s.find("eval: ")
if i<0: sys.exit("zeropoint: no result (see %s/zero.err)"%out)
title,_,body=s[i+6:].partition("\n")
if title!="done": sys.exit("zeropoint: the page didn't finish (title %r)"%title)
z=json.loads(body); c=json.load(open(d+"/chrome.json"))
json.dump(z,open(out+"/zero.json","w"),indent=1,sort_keys=True,ensure_ascii=False)
differ=sorted(k for k in c if json.dumps(c[k])!=json.dumps(z.get(k)))
with open(out+"/diff.txt","w") as f:
    for k in differ: f.write("%s\n  C: %s\n  Z: %s\n"%(k,json.dumps(c[k],ensure_ascii=False)[:300],json.dumps(z.get(k),ensure_ascii=False)[:300]))
kp=d+"/known.txt"
known=set(l.strip() for l in open(kp) if l.strip() and not l.startswith("#")) if os.path.exists(kp) else set()
new=[k for k in differ if k not in known]; fixed=sorted(known-set(differ))
print("%d/%d match Chrome (%d differ); diff: %s/diff.txt"%(len(c)-len(differ),len(c),len(differ),out))
if new: print("newly differing (%d):"%len(new)); [print("  "+k) for k in new]
if fixed: print("now matching (%d):"%len(fixed)); [print("  "+k) for k in fixed]
if update:
    open(kp,"w").write("# blind.sh: checks that differ from Chrome (scripts/blind.sh -update)\n"+"".join(k+"\n" for k in differ))
    print("known.txt updated")
elif new: sys.exit(1)
PY
