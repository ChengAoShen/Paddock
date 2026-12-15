#!/bin/sh
# claude-modes.sh: run the same short Claude Code task in Save mode (省额度,
# its interactive mode) and in Compatible mode (兼容, -p), and show how far
# each moved the account's 5-hour window.
#
# It runs a development Paddock (release/scripts/dev.sh) with its own data
# folder and ports, never the installed app. It spends the allowance of the
# account Claude Code is signed in to (~/.claude, or CLAUDE_CONFIG_DIR), so
# run it on purpose, on the account you want to measure.
#
# Usage, from the repository root:
#   tools/measure/claude-modes.sh [-n RUNS] [-m MODEL] [-d DIR] [-p PROMPT]
#
#   -n  how many times the task runs in each mode (default 3); the window
#       is read in whole percents, so a short task may need several runs
#   -m  the model (default haiku)
#   -d  the project folder the task runs in (default a new empty folder)
#   -p  the task (default: a short question that reads one file)
#
# The windows are read with `paddock quotas --refresh --json` before and
# after each mode, with the dev services stopped so the read is fresh.
# Leave a few minutes between the two modes' runs and other use of the
# account, or the numbers mix.
set -e
RUNS=3
MODEL=haiku
DIR=
PROMPT="Read README.md in this folder and answer in one sentence: what is it about?"
while getopts n:m:d:p: o; do
	case $o in
	n) RUNS=$OPTARG ;;
	m) MODEL=$OPTARG ;;
	d) DIR=$OPTARG ;;
	p) PROMPT=$OPTARG ;;
	*) sed -n '2,25p' "$0"; exit 2 ;;
	esac
done
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
DEV=${PADDOCK_DEV_SCRIPT:-$ROOT/release/scripts/dev.sh}
[ -x "$DEV" ] || { echo "no $DEV (set PADDOCK_DEV_SCRIPT)" >&2; exit 1; }
command -v jq >/dev/null || { echo "jq is needed" >&2; exit 1; }
export PADDOCK_DEV_HOME=${PADDOCK_DEV_HOME:-$HOME/.config/paddock-dev-measure}
export PADDOCK_DEV_PORT=${PADDOCK_DEV_PORT:-14535}
export PADDOCK_DEV_ROOT=$ROOT
OUT=${OUT:-$PADDOCK_DEV_HOME/measure-$(date +%Y%m%d-%H%M%S)}
mkdir -p "$OUT"
if [ -z "$DIR" ]; then
	DIR=$OUT/project
	mkdir -p "$DIR"
	printf '# Sample\n\nA small sample project for measuring Claude Code.\n' >"$DIR/README.md"
fi

# five: each account's 5-hour window, used percent.
five() {
	"$DEV" down >/dev/null 2>&1 || true
	"$DEV" cli quotas --refresh --json >"$1" 2>/dev/null || true
	jq -r '[.. | objects | select(has("windows") and (.windows | type == "object") and (.windows.five_hour != null))
		| "\(.label // .id): \(.windows.five_hour.used_percent)%"] | unique | .[]' "$1" 2>/dev/null
}

for mode in save compat; do
	echo "== $mode"
	five "$OUT/$mode-before.json" | sed 's/^/before  /'
	PADDOCK_CLAUDE_RUN_MODE=$mode "$DEV" up >/dev/null
	start=$(date +%s)
	i=1
	while [ "$i" -le "$RUNS" ]; do
		"$DEV" cli run --agent claude --direct --model "$MODEL" --mode plan --dir "$DIR" "$PROMPT" >"$OUT/$mode-run$i.txt" 2>&1 || true
		i=$((i + 1))
	done
	echo "ran $RUNS in $(($(date +%s) - start))s; replies in $OUT/$mode-run*.txt"
	# which mode the runs really took (a failed Save mode falls back)
	jq -r '.last | to_entries[] | "mode taken: \(.value.mode) \(.value.why // "")"' "$PADDOCK_DEV_HOME/claude-run-modes.json" 2>/dev/null || true
	five "$OUT/$mode-after.json" | sed 's/^/after   /'
done
"$DEV" down >/dev/null 2>&1 || true
echo "raw readings in $OUT"
