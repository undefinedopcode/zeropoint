#!/usr/bin/env bash
# version.sh: stamps web.Version for a release: today's date (2026.12.28),
# or, if there's been one today, with the next number (2026.12.28.2).
# It prints the version; -n only prints what it would be.
set -euo pipefail
cd "$(dirname "$0")/.."
f=web/version.go
was=$(sed -n 's/^const Version = "\(.*\)"$/\1/p' "$f")
[ -n "$was" ] || { echo "version.sh: no Version in $f" >&2; exit 1; }
day=$(date +%Y.%-m.%-d)
case $was in
"$day") new=$day.2 ;;
"$day".*) new=$day.$((${was##*.} + 1)) ;;
*) new=$day ;;
esac
[ "${1:-}" = -n ] || sed -i.bak "s/^const Version = \".*\"\$/const Version = \"$new\"/" "$f"
rm -f "$f.bak"
echo "$new"
