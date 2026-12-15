#!/bin/sh
# netrate.sh: bytes in and out per connection of processes over an
# interval, from nettop in delta mode. Read-only, safe on the installed app.
#
#   tools/measure/netrate.sh SECONDS PID...
#
# Prints the connections that moved bytes in the interval (loopback ones
# twice, once per end). Short connections opened and closed inside the
# interval show only in the process line.
set -e
secs=${1:?usage: netrate.sh SECONDS PID...}
shift
[ $# -gt 0 ] || { echo "usage: netrate.sh SECONDS PID..." >&2; exit 1; }
args=""
for p in "$@"; do args="$args -p $p"; done
# shellcheck disable=SC2086
nettop -d $args -L 2 -s "$secs" -x -J bytes_in,bytes_out 2>/dev/null |
	awk -F, -v s="$secs" 'BEGIN { n = 0 } /^,bytes_in/ { n++; if (n == 2) printf "%-60s %12s %12s   (over %ss)\n", "connection", "bytes_in", "bytes_out", s; next }
		n == 2 && ($2 + 0 > 0 || $3 + 0 > 0) { printf "%-60s %12d %12d\n", substr($1, 1, 60), $2, $3 }'
