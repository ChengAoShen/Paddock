#!/bin/sh
# check-large-files.sh: fail when git holds a file over 5 MB, or build
# output (app/app, dist/, *.app, site/demo/).
#
#   scripts/check-large-files.sh            every file in HEAD (CI runs this)
#   scripts/check-large-files.sh --staged   the files about to be committed
#
# As a pre-commit hook for every worktree of this clone:
#   git config core.hooksPath scripts/hooks
set -eu
MAX=5242880
cd "$(git rev-parse --show-toplevel)"

if [ "${1:-}" = --staged ]; then
	git diff --cached --name-only --diff-filter=AMT | while IFS= read -r p; do
		printf '%s\t%s\n' "$(git cat-file -s ":$p")" "$p"
	done
else
	git ls-tree -r -l HEAD | sed 's/^[^ ]* [^ ]* [^ ]* *//'
fi | awk -F '\t' -v max="$MAX" '
	$2 ~ /^app\/app(\/|$)|^site\/demo\/|(^|\/)dist\/|\.app(\/|$)/ { print "build output: " $2; bad = 1; next }
	$1 + 0 > max { printf "over 5 MB (%.1f MB): %s\n", $1 / 1048576, $2; bad = 1 }
	END { if (bad) { print "Keep these out of git (.gitignore); see docs/RELEASING.md."; exit 1 } }
' >&2
