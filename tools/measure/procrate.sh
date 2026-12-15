#!/bin/sh
# procrate.sh: CPU %, idle wakeups/s, context switches/s and memory of
# processes over an interval. Read-only: it uses ps and top, sends no
# signals and attaches nothing, so it is safe on the installed app.
#
#   tools/measure/procrate.sh [-t] SECONDS PID...
#
# -t adds every descendant of each PID (agent programs, mcp-bus, node).
# CPU % is the CPU time used in the interval over its wall time (100 = one
# core). Wakeups are top's IDLEW (wakeups from idle) per second; csw is
# context switches per second. RSS is ps's; FOOT is top's MEM (physical
# footprint, what Activity Monitor shows).
set -e
tree=0
if [ "$1" = "-t" ]; then tree=1; shift; fi
secs=${1:?usage: procrate.sh [-t] SECONDS PID...}
shift
[ $# -gt 0 ] || { echo "usage: procrate.sh [-t] SECONDS PID..." >&2; exit 1; }

descend() { # pid: the pid and all its descendants
	echo "$1"
	for c in $(pgrep -P "$1" 2>/dev/null); do descend "$c"; done
}
pids=""
for p in "$@"; do
	if [ $tree = 1 ]; then pids="$pids $(descend "$p")"; else pids="$pids $p"; fi
done
pids=$(echo $pids | tr ' ' '\n' | sort -un | tr '\n' ' ')

cputime() { # pid: CPU seconds so far (ps TIME is [d-]h:m:s.cs or m:s.cs)
	ps -o time= -p "$1" 2>/dev/null | awk '{
		t=$1; d=0; if (index(t,"-")) { split(t,a,"-"); d=a[1]; t=a[2] }
		n=split(t,p,":"); s=0; for (i=1;i<=n;i++) s=s*60+p[i]; print s+d*86400 }'
}
counters() { # pid: idlew csw mem
	top -l 1 -pid "$1" -stats pid,idlew,csw,mem 2>/dev/null | awk -v p="$1" '$1==p {print $2, $3, $4}'
}
tmp=$(mktemp -d)
for p in $pids; do
	echo "$(cputime "$p") $(counters "$p")" >"$tmp/$p.a"
done
start=$(date +%s)
sleep "$secs"
el=$(( $(date +%s) - start ))
printf '%-7s %-28s %7s %8s %8s %8s %8s\n' PID NAME CPU% WAKE/s CSW/s RSS_MB FOOT
for p in $pids; do
	[ -f "$tmp/$p.a" ] || continue
	b="$(cputime "$p") $(counters "$p")"
	name=$(ps -o comm= -p "$p" 2>/dev/null | awk -F/ '{print $NF}' | cut -c1-28)
	[ -n "$name" ] || continue
	rss=$(ps -o rss= -p "$p" | awk '{printf "%.1f", $1/1024}')
	echo "$(cat "$tmp/$p.a") $b" | awk -v el="$el" -v p="$p" -v n="$name" -v r="$rss" '{
		gsub(/[+-]$/,"",$4); gsub(/[+-]$/,"",$8)
		printf "%-7s %-28s %7.2f %8.1f %8.1f %8s %8s\n", p, n, ($5-$1)/el*100, ($6-$2)/el, ($7-$3)/el, r, $8 }'
done
rm -rf "$tmp"
